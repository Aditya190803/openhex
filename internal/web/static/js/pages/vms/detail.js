// /vms/<id>: one virtual machine: power, screen, size, installer disc,
// hardware (disks, network, USB, graphics card) and the danger zone.
import { h, mount, get, post, put, del, link, toast, action, confirmDialog, modal, field, formData, go, bytes, loading, errorBox, followJob, empty, icon, pill } from '../../ui.js';
import { statePill, powerButtons, memText, pickISO, enc, osLook, deviceLook, chip, tile, cardHead } from './common.js';

export async function renderDetail(el, ctx, id) {
  let data; let screen;
  try {
    [data, screen] = await Promise.all([
      get(`/api/vms/${enc(id)}`),
      get(`/api/vms/${enc(id)}/display`).catch(() => ({ uri: null, error: null })),
    ]);
  } catch (err) {
    if (err.status !== 404) throw err;
    mount(el, backLink(), h('h1', 'Not found'),
      empty({ icon: 'monitor', title: 'This virtual machine does not exist' }, 'It may have been deleted.', link('/vms', h('span.button', icon('arrow-left'), 'Back to Virtual machines'))));
    return;
  }
  const v = data.vm;
  const refresh = () => renderDetail(el, ctx, id);
  const run = (fn) => action(async () => { await fn(); refresh(); });
  const look = osLook(v);
  const state = v.running ? 'is-running' : v.paused ? 'is-paused' : 'is-off';

  const head = h('section.vm-hero.' + state,
    h('span.vm-hero-os.' + look.tone, icon(look.icon)),
    h('div.vm-hero-text',
      h('div.vm-hero-title', h('h1', v.name), statePill(v)),
      v.description ? h('p.vm-hero-desc', v.description) : null,
      h('div.vm-chips',
        chip('cpu', `${v.cpus} ${v.cpus === 1 ? 'core' : 'cores'}`),
        chip('memory-stick', memText(v.memory_mib)),
        chip('shield-check', v.firmware + (v.secure_boot ? ' · Secure Boot' : '')),
        v.autostart ? chip('zap', 'Starts with the NAS') : null)),
    h('div.actions.vm-power', powerButtons(v, run, confirmDialog)));

  const notices = [];
  if (!data.virtualization.supported) notices.push(h('div.notice.warn', data.virtualization.message));
  if (v.iso && !v.running) {
    notices.push(h('div.notice.vm-install-tip', icon('lightbulb'), h('span.grow', 'To install: press Start, then Open screen and follow the installer. When it is done, eject the installer disc below.')));
  }

  // Screen
  let screenBody;
  if (screen.uri && v.running) {
    screenBody = [
      h('div.vm-screen.on',
        h('span.vm-screen-ico', icon('monitor-play')),
        h('strong', 'The screen is ready'),
        h('a.button.primary', { href: screen.uri, target: '_blank', rel: 'noopener noreferrer' }, 'Open screen')),
      h('p.hint', 'The screen opens in a new tab, served by your TrueNAS box itself. The first time, your browser may warn about the NAS\'s certificate; that is expected on a home network.'),
    ];
  } else if (screen.uri) {
    screenBody = h('div.vm-screen', h('span.vm-screen-ico', icon('power')), h('span.muted', 'Start the virtual machine to see its screen here.'));
  } else {
    screenBody = h('div.vm-screen', h('span.vm-screen-ico', icon('monitor')),
      h('span.muted', screen.error || 'This virtual machine has no screen in the browser.'),
      !v.has_display ? h('button.small', { type: 'button', onclick: run(async () => { await post(`/api/vms/${v.id}/devices`, { kind: 'display' }); toast('Screen added.'); }) }, icon('plus'), 'Add a screen') : null);
  }
  const screenCard = h('section.card.vm-section', cardHead('monitor-play', 'violet', 'Screen'), screenBody);

  // Size and start-up
  const yesNo = (b) => h('span.vm-yn' + (b ? '.yes' : ''), icon(b ? 'check' : 'x'), b ? 'Yes' : 'No');
  const sizeCard = h('section.card.vm-section',
    cardHead('sliders-horizontal', 'accent', 'Size and start-up',
      h('button.small', { type: 'button', onclick: () => editDialog(v, data.host, refresh) }, icon('pencil'), 'Change')),
    h('dl.kv.vm-kv',
      h('dt', icon('cpu'), 'Processor'), h('dd', `${v.cpus} ${v.cpus === 1 ? 'core' : 'cores'}`),
      h('dt', icon('memory-stick'), 'Memory'), h('dd', memText(v.memory_mib)),
      h('dt', icon('zap'), 'Starts with the NAS'), h('dd', yesNo(v.autostart)),
      h('dt', icon('shield-check'), 'Firmware'), h('dd', v.firmware + (v.secure_boot ? ' with Secure Boot' : '')),
      h('dt', icon('key-round'), 'Security chip (TPM)'), h('dd', yesNo(v.tpm))),
    v.running || v.paused ? h('p.hint.vm-foot-hint', icon('info'), 'Changes to processor and memory take effect the next time it starts.') : null);

  // Installer disc
  const cd = data.devices.find((d) => d.kind === 'cdrom');
  const insert = (label, msg) => h('button' + (cd ? '.small' : '.small.primary'), { type: 'button', onclick: run(async () => {
    const p = await pickISO();
    if (!p) return;
    await post(`/api/vms/${v.id}/devices`, { kind: 'cdrom', iso: p });
    toast(msg);
  }) }, icon(cd ? 'refresh-cw' : 'disc-3'), label);
  const discCard = h('section.card.vm-section',
    cardHead('disc-3', 'violet', 'Installer disc', cd ? pill('Inserted', 'info') : null),
    cd ? h('div.vm-disc',
      h('span.vm-disc-ico', icon('disc-3')),
      h('div.vm-row-text.grow', h('span.vm-disc-label', 'Inserted: '), h('code', cd.path)),
      h('div.vm-row-actions',
        h('button.small', { type: 'button', onclick: run(async () => {
          const ok = await confirmDialog({ title: 'Eject the installer disc?', text: 'Do this once the system is installed, so the virtual machine starts from its own disk. The installer file stays in its shared folder.', confirm: 'Eject' });
          if (!ok) return;
          await del(`/api/vms/${v.id}/devices/${cd.id}`);
          toast('Installer disc ejected.');
        }) }, icon('arrow-up-from-line'), 'Eject'),
        insert('Change disc', 'Installer disc changed.')))
      : h('div.vm-disc.empty-disc',
        h('span.vm-disc-ico', icon('disc-3')),
        h('span.grow.muted', 'No disc inserted. The virtual machine starts from its own disk.'),
        insert('Insert installer disc', 'Installer disc inserted. It is used the next time the virtual machine starts.')));

  // Hardware
  const others = data.devices.filter((d) => d.kind !== 'cdrom');
  const addTile = (kind, name, label) => h('button.vm-add-tile', { type: 'button', onclick: () => addDialog(v, kind, refresh) }, icon(name), label);
  const hwCard = h('section.card.vm-section',
    cardHead('microchip', 'teal', 'Hardware', h('span.count-badge', String(others.length))),
    others.length ? h('ul.list.vm-rows.vm-devices', others.map((d) => {
      const [name, tone] = deviceLook(d.kind);
      return h('li',
        tile(name, tone),
        h('span.grow.vm-row-text', h('strong', d.title), h('span.hint', d.detail, d.size ? ` · ${bytes(d.size)}` : '')),
        h('button.small.ghost.vm-remove', { type: 'button', onclick: () => removeDevice(v, d, refresh) }, icon('trash-2'), 'Remove'));
    }))
      : h('div.vm-none', icon('microchip'), h('span', 'No hardware yet.')),
    h('h3.vm-sub', 'Add hardware'),
    h('div.vm-add',
      addTile('disk', 'hard-drive', 'Add a disk'),
      addTile('nic', 'network', 'Add a network connection'),
      addTile('usb', 'usb', 'Add a USB device'),
      addTile('gpu', 'monitor-cog', 'Add a graphics card'),
      addTile('pci', 'microchip', 'Add another PCI device')),
    v.running ? h('p.hint.vm-foot-hint', icon('info'), 'Hardware changes take effect the next time the virtual machine starts.') : null);

  const danger = h('section.card.danger-zone.vm-danger',
    cardHead('triangle-alert', 'bad', 'Danger zone'),
    h('div.vm-danger-row',
      h('div', h('strong', 'Delete this virtual machine'),
        h('p.muted', 'Removes the virtual machine. You choose whether its disks, with everything installed on them, are erased too.')),
      h('button.danger', { type: 'button', onclick: action(() => deleteFlow(v)) }, icon('trash-2'), 'Delete')));

  mount(el, backLink(), head, notices, h('div.vm-cols', screenCard, sizeCard), discCard, hwCard, danger);
}

function backLink() {
  const a = link('/vms', icon('arrow-left'), 'Virtual machines');
  a.className = 'back-link';
  return a;
}

// A radio choice drawn as a card with an icon tile.
function option(name, value, checked, onchange, ico, tone, title, help) {
  return h('label.choice.vm-opt', h('input', { type: 'radio', name, value, checked, onchange }),
    tile(ico, tone), h('span.vm-opt-text', h('strong', title), h('span.hint', help)));
}

function editDialog(v, host, refresh) {
  const form = h('form.vm-edit',
    h('div.vm-fields',
      field('Processor cores', h('input', { name: 'cores', type: 'number', min: 1, max: host.max_cpus, value: v.cores }), `Up to ${host.max_cpus}.`),
      field('Memory (GB)', h('input', { name: 'memory', type: 'number', min: 0.5, step: 0.5, value: v.memory_mib / 1024 }),
        host.memory_mib ? `Your NAS has ${memText(host.memory_mib)} in total.` : null)),
    field('Description', h('input', { name: 'description', value: v.description || '', maxlength: 250 })),
    h('label.check', h('input', { name: 'autostart', type: 'checkbox', checked: v.autostart }), h('span', 'Start whenever the NAS starts')));
  const dlg = modal({ title: `Change ${v.name}`, body: form, actions: [{ label: 'Save', primary: true, onclick: async () => {
    const f = formData(form);
    await put(`/api/vms/${v.id}`, { cores: f.cores, memory_mib: Math.round(f.memory * 1024), autostart: f.autostart, description: f.description });
    toast('Saved.');
    refresh();
  } }] });
  dlg.el.classList.add('vm-dialog');
}

async function removeDevice(v, d, refresh) {
  try {
    if (d.kind === 'disk' && d.zvol) {
      let mode = 'keep';
      const pick = await new Promise((resolve) => {
        let done = false;
        const body = [
          h('p', 'What should happen to the data on ', h('code', d.zvol), '?'),
          option('mode', 'keep', true, () => { mode = 'keep'; }, 'unplug', 'accent', 'Keep the data', 'Only unplugs the disk. It stays in the pool and still takes up space.'),
          option('mode', 'erase', false, () => { mode = 'erase'; }, 'trash-2', 'bad', 'Erase the disk', 'Deletes everything on it for good and frees the space.'),
        ];
        const dlg = modal({ title: 'Remove this disk?', body, actions: [{ label: 'Next', primary: true, onclick: () => { done = true; resolve(mode); } }] });
        dlg.el.classList.add('vm-dialog');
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
  const body = h('div.vm-add-body', h('p.muted', ADD[kind].intro), loading());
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
  dlg.el.classList.add('vm-dialog');
  get(`/api/vms/${v.id}/passthrough`).then((pt) => {
    const parts = [h('p.muted', ADD[kind].intro)];
    if (kind === 'disk') {
      if (!pt.pools.length) parts.push(h('p.notice.warn', 'There is no pool to put the disk in.'));
      parts.push(h('div.vm-fields',
        field('Size (GB)', h('input', { name: 'size', type: 'number', min: 1, value: 32 })),
        field('Pool', h('select', { name: 'pool' }, pt.pools.map((p) => h('option', { value: p.name }, `${p.name} (${bytes(p.free)} free)`))))));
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
      if (!list.length) parts.push(h('div.vm-none', icon(kind === 'usb' ? 'usb' : 'microchip'), h('span', kind === 'usb' ? 'No USB devices are plugged into the NAS.' : 'No such devices were found.')));
      const [ico, tone] = deviceLook(kind === 'gpu' ? 'display' : kind);
      parts.push(h('ul.list.vm-pass', list.map((c) => h('li' + (c.available ? '' : '.vm-unavailable'),
        h('label.vm-pass-pick', h('input', { type: 'radio', name: 'dev', value: c.id, disabled: !c.available, onchange: () => { pickValue = c.id; } }),
          tile(c.available ? (kind === 'gpu' ? 'monitor-cog' : ico) : 'lock', c.available ? tone : ''),
          h('span.vm-pass-text', h('strong', c.name), h('span.hint.vm-mono', c.id, c.group ? ` · group ${c.group}` : ''),
            c.problem ? h('span.vm-problem', icon('shield-alert'), c.problem) : h('span.vm-warning', icon('info'), c.warning)))))));
      if (kind === 'gpu' && list.length) {
        parts.push(h('p.hint.vm-foot-hint', icon('lightbulb'), 'Tip: a graphics card often comes with a sound part in the same group. Add that too so HDMI sound works.'));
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
      option('disks', 'keep', true, () => { erase = false; }, 'hard-drive', 'accent', 'Keep the disks', 'They stay in the pool, so you can attach them to a new virtual machine later. They keep taking up space.'),
      option('disks', 'erase', false, () => { erase = true; }, 'trash-2', 'bad', 'Erase the disks too', 'Everything installed inside the virtual machine is deleted for good and the space is freed.'),
    ];
    const dlg = modal({ title: `Delete ${v.name}?`, body, actions: [{ label: 'Next', primary: true, onclick: () => { done = true; resolve(true); } }] });
    dlg.el.classList.add('vm-dialog');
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
