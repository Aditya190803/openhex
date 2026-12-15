// /vms/<id>: one virtual machine: power, screen, size, installer disc,
// hardware (disks, network, USB, graphics card) and the danger zone.
import { h, mount, get, post, put, del, link, toast, action, confirmDialog, modal, field, formData, go, bytes, loading, errorBox, followJob, empty } from '../../ui.js';
import { statePill, powerButtons, memText, pickISO, enc } from './common.js';

export async function renderDetail(el, ctx, id) {
  let data; let screen;
  try {
    [data, screen] = await Promise.all([
      get(`/api/vms/${enc(id)}`),
      get(`/api/vms/${enc(id)}/display`).catch(() => ({ uri: null, error: null })),
    ]);
  } catch (err) {
    if (err.status !== 404) throw err;
    mount(el, link('/vms', '← Virtual machines'), h('h1', 'Not found'),
      empty('This virtual machine does not exist', 'It may have been deleted.', link('/vms', h('span.button', 'Back to Virtual machines'))));
    return;
  }
  const v = data.vm;
  const refresh = () => renderDetail(el, ctx, id);
  const run = (fn) => action(async () => { await fn(); refresh(); });

  const head = h('div.page-head',
    h('div', link('/vms', '← Virtual machines'),
      h('div.row', h('h1', v.name), statePill(v)),
      v.description ? h('p.muted', v.description) : null),
    h('div.actions.vm-power', powerButtons(v, run, confirmDialog)));

  const notices = [];
  if (!data.virtualization.supported) notices.push(h('div.notice.warn', data.virtualization.message));
  if (v.iso && !v.running) {
    notices.push(h('div.notice', h('span.grow', 'To install: press Start, then Open screen and follow the installer. When it is done, eject the installer disc below.')));
  }

  // Screen
  let screenBody;
  if (screen.uri && v.running) {
    screenBody = [
      h('a.button.primary', { href: screen.uri, target: '_blank', rel: 'noopener noreferrer' }, 'Open screen'),
      h('p.hint', 'The screen opens in a new tab, served by your TrueNAS box itself. The first time, your browser may warn about the NAS\'s certificate; that is expected on a home network.'),
    ];
  } else if (screen.uri) {
    screenBody = h('p.muted', 'Start the virtual machine to see its screen here.');
  } else {
    screenBody = [h('p.muted', screen.error || 'This virtual machine has no screen in the browser.'),
      !v.has_display ? h('button', { type: 'button', onclick: run(async () => { await post(`/api/vms/${v.id}/devices`, { kind: 'display' }); toast('Screen added.'); }) }, 'Add a screen') : null];
  }
  const screenCard = h('section.card.vm-section', h('h2', 'Screen'), screenBody);

  // Size and start-up
  const sizeCard = h('section.card.vm-section',
    h('div.row.spread', h('h2', 'Size and start-up'),
      h('button', { type: 'button', onclick: () => editDialog(v, data.host, refresh) }, 'Change')),
    h('table.table.vm-facts', h('tbody',
      h('tr', h('th', 'Processor'), h('td', `${v.cpus} ${v.cpus === 1 ? 'core' : 'cores'}`)),
      h('tr', h('th', 'Memory'), h('td', memText(v.memory_mib))),
      h('tr', h('th', 'Starts with the NAS'), h('td', v.autostart ? 'Yes' : 'No')),
      h('tr', h('th', 'Firmware'), h('td', v.firmware + (v.secure_boot ? ' with Secure Boot' : ''))),
      h('tr', h('th', 'Security chip (TPM)'), h('td', v.tpm ? 'Yes' : 'No')))),
    v.running || v.paused ? h('p.hint', 'Changes to processor and memory take effect the next time it starts.') : null);

  // Installer disc
  const cd = data.devices.find((d) => d.kind === 'cdrom');
  const discCard = h('section.card.vm-section',
    h('h2', 'Installer disc'),
    cd ? [h('p', 'Inserted: ', h('code', cd.path)),
      h('div.row',
        h('button', { type: 'button', onclick: run(async () => {
          const ok = await confirmDialog({ title: 'Eject the installer disc?', text: 'Do this once the system is installed, so the virtual machine starts from its own disk. The installer file stays in its shared folder.', confirm: 'Eject' });
          if (!ok) return;
          await del(`/api/vms/${v.id}/devices/${cd.id}`);
          toast('Installer disc ejected.');
        }) }, 'Eject'),
        h('button', { type: 'button', onclick: run(async () => {
          const p = await pickISO();
          if (!p) return;
          await post(`/api/vms/${v.id}/devices`, { kind: 'cdrom', iso: p });
          toast('Installer disc changed.');
        }) }, 'Change disc'))]
      : [h('p.muted', 'No disc inserted. The virtual machine starts from its own disk.'),
        h('button', { type: 'button', onclick: run(async () => {
          const p = await pickISO();
          if (!p) return;
          await post(`/api/vms/${v.id}/devices`, { kind: 'cdrom', iso: p });
          toast('Installer disc inserted. It is used the next time the virtual machine starts.');
        }) }, 'Insert installer disc')]);

  // Hardware
  const others = data.devices.filter((d) => d.kind !== 'cdrom');
  const hwCard = h('section.card.vm-section',
    h('h2', 'Hardware'),
    others.length ? h('ul.list.vm-devices', others.map((d) => h('li',
      h('span.vm-dev-icon', { 'aria-hidden': 'true' }, icon(d.kind)),
      h('span.grow', h('strong', d.title), h('div.hint', d.detail, d.size ? ` · ${bytes(d.size)}` : '')),
      h('button.small', { type: 'button', onclick: () => removeDevice(v, d, refresh) }, 'Remove'))))
      : h('p.muted', 'No hardware yet.'),
    h('div.row.vm-add',
      h('button', { type: 'button', onclick: () => addDialog(v, 'disk', refresh) }, 'Add a disk'),
      h('button', { type: 'button', onclick: () => addDialog(v, 'nic', refresh) }, 'Add a network connection'),
      h('button', { type: 'button', onclick: () => addDialog(v, 'usb', refresh) }, 'Add a USB device'),
      h('button', { type: 'button', onclick: () => addDialog(v, 'gpu', refresh) }, 'Add a graphics card'),
      h('button', { type: 'button', onclick: () => addDialog(v, 'pci', refresh) }, 'Add another PCI device')),
    v.running ? h('p.hint', 'Hardware changes take effect the next time the virtual machine starts.') : null);

  const danger = h('section.card.vm-danger',
    h('h2', 'Danger zone'),
    h('div.vm-danger-row',
      h('div', h('strong', 'Delete this virtual machine'),
        h('p.muted', 'Removes the virtual machine. You choose whether its disks, with everything installed on them, are erased too.')),
      h('button.danger', { type: 'button', onclick: action(() => deleteFlow(v)) }, 'Delete')));

  mount(el, head, notices, h('div.vm-cols', screenCard, sizeCard), discCard, hwCard, danger);
}

function icon(kind) {
  return { disk: '▤', raw: '▤', nic: '⇄', display: '▭', usb: '⏚', pci: '▦' }[kind] || '•';
}

function editDialog(v, host, refresh) {
  const form = h('form.vm-edit',
    field('Processor cores', h('input', { name: 'cores', type: 'number', min: 1, max: host.max_cpus, value: v.cores }), `Up to ${host.max_cpus}.`),
    field('Memory (GB)', h('input', { name: 'memory', type: 'number', min: 0.5, step: 0.5, value: v.memory_mib / 1024 }),
      host.memory_mib ? `Your NAS has ${memText(host.memory_mib)} in total.` : null),
    field('Description', h('input', { name: 'description', value: v.description || '', maxlength: 250 })),
    h('label.check', h('input', { name: 'autostart', type: 'checkbox', checked: v.autostart }), h('span', 'Start whenever the NAS starts')));
  modal({ title: `Change ${v.name}`, body: form, actions: [{ label: 'Save', primary: true, onclick: async () => {
    const f = formData(form);
    await put(`/api/vms/${v.id}`, { cores: f.cores, memory_mib: Math.round(f.memory * 1024), autostart: f.autostart, description: f.description });
    toast('Saved.');
    refresh();
  } }] });
}

async function removeDevice(v, d, refresh) {
  try {
    if (d.kind === 'disk' && d.zvol) {
      let mode = 'keep';
      const pick = await new Promise((resolve) => {
        let done = false;
        const body = [
          h('p', `What should happen to the data on ${d.zvol}?`),
          h('label.choice', h('input', { type: 'radio', name: 'mode', value: 'keep', checked: true, onchange: () => { mode = 'keep'; } }),
            h('strong', 'Keep the data'), h('div.hint', 'Only unplugs the disk. It stays in the pool and still takes up space.')),
          h('label.choice', h('input', { type: 'radio', name: 'mode', value: 'erase', onchange: () => { mode = 'erase'; } }),
            h('strong', 'Erase the disk'), h('div.hint', 'Deletes everything on it for good and frees the space.')),
        ];
        const dlg = modal({ title: 'Remove this disk?', body, actions: [{ label: 'Next', primary: true, onclick: () => { done = true; resolve(mode); } }] });
        dlg.el.addEventListener('close', () => { if (!done) resolve(null); });
      });
      if (!pick) return;
      if (pick === 'erase') {
        const ok = await confirmDialog({ title: `Erase ${d.zvol}?`, text: 'Everything installed on this disk is deleted for good.', confirm: 'Erase disk', danger: true, typeToConfirm: d.zvol });
        if (!ok) return;
        await del(`/api/vms/${v.id}/devices/${d.id}`, { delete_data: true, confirm: d.zvol });
        toast('Disk erased.');
      } else {
        await del(`/api/vms/${v.id}/devices/${d.id}`, {});
        toast(`Disk removed. ${d.zvol} is still in the pool.`);
      }
    } else {
      const ok = await confirmDialog({ title: `Remove ${d.title.toLowerCase()}?`, text: `${d.detail}. You can add it again later.`, confirm: 'Remove' });
      if (!ok) return;
      await del(`/api/vms/${v.id}/devices/${d.id}`, {});
      toast('Removed.');
    }
    refresh();
  } catch (err) { toast(err.message, 'error'); }
}

const ADD = {
  disk: { title: 'Add a disk', intro: 'Adds an extra empty disk. Inside the virtual machine you still need to format it.' },
  nic: { title: 'Add a network connection', intro: 'Adds another network card to the virtual machine.' },
  usb: { title: 'Add a USB device', intro: 'Hands a USB device plugged into the NAS, such as a Zigbee stick or a UPS cable, to the virtual machine.' },
  gpu: { title: 'Add a graphics card', intro: 'Hands a whole graphics card to the virtual machine, for gaming, video or AI work. This is an advanced step.' },
  pci: { title: 'Add another PCI device', intro: 'Hands a whole expansion card to the virtual machine. This is an advanced step; giving away the wrong device can stop the NAS from working.' },
};

function addDialog(v, kind, refresh) {
  const body = h('div', h('p.muted', ADD[kind].intro), loading());
  let pickValue = null;
  const dlg = modal({ title: ADD[kind].title, body, wide: kind !== 'disk' && kind !== 'nic', actions: [{ label: 'Add', primary: true, onclick: async () => {
    const payload = { kind };
    if (kind === 'disk') {
      const f = formData(body);
      Object.assign(payload, { pool: f.pool, size_gib: f.size });
    } else if (kind === 'nic') {
      payload.network = formData(body).network || '';
    } else {
      if (!pickValue) { toast('Pick a device first.', 'error'); return false; }
      if (kind === 'gpu' || kind === 'pci') {
        const ok = await confirmDialog({ title: 'Give this device to the virtual machine?', text: 'The NAS stops using it while the virtual machine has it. If the NAS needs it (for example for its own screen or disks), the NAS can stop working properly until you remove it again.', confirm: 'Give it away', danger: true });
        if (!ok) return false;
      }
      payload.id = pickValue;
    }
    await post(`/api/vms/${v.id}/devices`, payload);
    toast('Added. It is used the next time the virtual machine starts.');
    refresh();
  } }] });
  get(`/api/vms/${v.id}/passthrough`).then((pt) => {
    const parts = [h('p.muted', ADD[kind].intro)];
    if (kind === 'disk') {
      if (!pt.pools.length) parts.push(h('p.notice.warn', 'There is no pool to put the disk in.'));
      parts.push(field('Size (GB)', h('input', { name: 'size', type: 'number', min: 1, value: 32 })),
        field('Pool', h('select', { name: 'pool' }, pt.pools.map((p) => h('option', { value: p.name }, `${p.name} (${bytes(p.free)} free)`)))));
    } else if (kind === 'nic') {
      parts.push(field('Connect through', h('select', { name: 'network' },
        h('option', { value: '' }, 'Your home network (main connection)'),
        pt.bridges.map((b) => h('option', { value: b }, `Bridge ${b} (can also reach the NAS)`)),
        pt.interfaces.map((i) => h('option', { value: i }, `Network port ${i}`)))));
    } else {
      const list = kind === 'usb' ? pt.usb : kind === 'gpu' ? pt.gpus : pt.pci;
      if (kind !== 'usb' && !pt.iommu) {
        parts.push(h('p.notice.warn', 'Device pass-through is turned off on this NAS. Turn on IOMMU (called VT-d on Intel and AMD-Vi on AMD) in the computer\'s BIOS settings, then restart the NAS.'));
      }
      if (!list.length) parts.push(h('p.muted', kind === 'usb' ? 'No USB devices are plugged into the NAS.' : 'No such devices were found.'));
      parts.push(h('ul.list.vm-pass', list.map((c) => h('li' + (c.available ? '' : '.vm-unavailable'),
        h('label.vm-pass-pick', h('input', { type: 'radio', name: 'dev', value: c.id, disabled: !c.available, onchange: () => { pickValue = c.id; } }),
          h('span', h('strong', c.name), h('div.hint', c.id, c.group ? ` · group ${c.group}` : ''),
            c.problem ? h('div.vm-problem', c.problem) : h('div.hint', c.warning)))))));
      if (kind === 'gpu' && list.length) {
        parts.push(h('p.hint', 'Tip: a graphics card often comes with a sound part in the same group. Add that too so HDMI sound works.'));
      }
    }
    mount(body, parts);
  }).catch((err) => { mount(body, errorBox(err)); });
  return dlg;
}

async function deleteFlow(v) {
  let erase = false;
  const choice = await new Promise((resolve) => {
    let done = false;
    const body = [
      h('p', `What should happen to ${v.name}'s disks?`),
      h('label.choice', h('input', { type: 'radio', name: 'disks', value: 'keep', checked: true, onchange: () => { erase = false; } }),
        h('strong', 'Keep the disks'), h('div.hint', 'They stay in the pool, so you can attach them to a new virtual machine later. They keep taking up space.')),
      h('label.choice', h('input', { type: 'radio', name: 'disks', value: 'erase', onchange: () => { erase = true; } }),
        h('strong', 'Erase the disks too'), h('div.hint', 'Everything installed inside the virtual machine is deleted for good and the space is freed.')),
    ];
    const dlg = modal({ title: `Delete ${v.name}?`, body, actions: [{ label: 'Next', primary: true, onclick: () => { done = true; resolve(true); } }] });
    dlg.el.addEventListener('close', () => { if (!done) resolve(false); });
  });
  if (!choice) return;
  const ok = await confirmDialog({
    title: erase ? `Delete ${v.name} and erase its disks?` : `Delete ${v.name}?`,
    text: erase ? 'The virtual machine and everything installed in it will be gone for good.' : 'The virtual machine is removed. Its disks stay in the pool.',
    confirm: erase ? 'Delete and erase' : 'Delete', danger: true, typeToConfirm: v.name,
  });
  if (!ok) return;
  await followJob(await del(`/api/vms/${v.id}`, { confirm: v.name, delete_disks: erase }), `Deleting ${v.name}…`);
  toast(`${v.name} was deleted.`);
  go('/vms');
}
