// /vms/<id>: one virtual machine: power, screen, size, installer disc,
// hardware (disks, network, USB, graphics card) and deleting it.
import { h, mount, get, post, put, del, toast, action, confirmDialog, modal, field, formData, go, bytes, loading, errorBox, followJob, pageHead, notFound, card, list, kvList, empty, notice, icon } from '../../ui.js';
import { statePill, powerButtons, memText, coresText, sizeText, pickISO, enc, osLabel, osIcon, deviceIcon, menu, staticRow } from './common.js';
import { sizeControls, diskText } from './size.js';

export async function renderDetail(el, ctx, id) {
  let data; let screen;
  try {
    [data, screen] = await Promise.all([
      get(`/api/vms/${enc(id)}`),
      get(`/api/vms/${enc(id)}/display`).catch(() => ({ uri: null, error: null })),
    ]);
  } catch (err) {
    if (err.status !== 404) throw err;
    notFound(el, { back: { href: '/vms', label: 'Virtual machines' }, icon: 'monitor', title: 'This virtual machine does not exist', text: 'It may have been deleted.' });
    return;
  }
  const v = data.vm;
  const refresh = () => renderDetail(el, ctx, id);
  const run = (fn) => action(async () => { await fn(); refresh(); });
  const runs = v.description || osLabel(v);

  const head = pageHead({
    title: v.name, back: { href: '/vms', label: 'Virtual machines' },
    media: h('span.vm-head-icon', icon(osIcon(v))),
    badges: [statePill(v)],
    text: runs ? `${runs}, with ${sizeText(v)}.` : `${sizeText(v)}.`,
    actions: [powerButtons(v, run, confirmDialog)],
  });

  const notices = [];
  if (!data.virtualization.supported) notices.push(notice('warn', data.virtualization.message));
  if (v.iso && !v.running) {
    notices.push(notice('info', 'To install: press Start, then Open screen and follow the installer. When it is done, eject the installer disc below.'));
  }

  // Screen: a dark panel the size of a small display, with the one way in.
  let screenLine; let screenAct = null; let screenSub;
  if (screen.uri && v.running) {
    screenLine = 'Running';
    screenSub = 'The screen opens in a new tab, served by TrueNAS itself. The first time, your browser may warn about the NAS\'s certificate; that is expected on a home network.';
    screenAct = h('a.button.primary', { href: screen.uri, target: '_blank', rel: 'noopener noreferrer' }, 'Open screen');
  } else if (screen.uri) {
    screenLine = v.paused ? 'Paused' : 'Turned off';
    screenSub = 'Start the virtual machine to see its screen. It opens in a new browser tab.';
  } else {
    screenLine = 'No screen';
    screenSub = screen.error || 'This virtual machine has no screen in the browser.';
    if (!v.has_display) screenAct = h('button.sm', { type: 'button', onclick: run(async () => { await post(`/api/vms/${v.id}/devices`, { kind: 'display' }); toast('Screen added.'); }) }, 'Add a screen');
  }
  const screenCard = card({ title: 'Screen', cls: 'vm-screen-card' },
    h('div.vm-screen' + (v.running ? '.on' : ''),
      h('span.vm-screen-ico', icon(v.running ? 'monitor-play' : 'monitor')),
      h('span.vm-screen-state', screenLine),
      screenAct),
    h('p.vm-card-note', screenSub));

  // Size and start-up
  const yesNo = (b) => (b ? 'Yes' : 'No');
  const sizeCard = card({
    title: 'Size and start-up',
    actions: [h('button.sm', { type: 'button', onclick: () => editDialog(v, data, refresh) }, icon('pencil'), 'Change')],
    foot: v.running || v.paused ? h('span.grow', 'Processor and memory changes take effect the next time it starts.') : null,
  }, kvList([
    ['Processor', coresText(v.cpus)],
    ['Memory', memText(v.memory_mib)],
    ['Starts with the NAS', yesNo(v.autostart)],
    ['Firmware', v.firmware + (v.secure_boot ? ' with Secure Boot' : '')],
    ['Security chip (TPM)', yesNo(v.tpm)],
  ]));

  // Installer disc
  const cd = data.devices.find((d) => d.kind === 'cdrom');
  const insert = (label, msg, cls = '') => h('button.sm' + cls, { type: 'button', onclick: run(async () => {
    const p = await pickISO();
    if (!p) return;
    await post(`/api/vms/${v.id}/devices`, { kind: 'cdrom', iso: p });
    toast(msg);
  }) }, label);
  const discCard = card({ title: 'Installer disc', sub: cd ? 'Inserted. Eject it once the system is installed, so the virtual machine starts from its own disk.' : 'Used to install a system, like a USB stick for a real computer.' },
    list([cd
      ? staticRow({ media: deviceIcon('cdrom'), title: h('code.vm-path', cd.path), sub: 'Inserted',
        side: [insert('Change disc', 'Installer disc changed.'),
          h('button.sm', { type: 'button', onclick: run(async () => {
            const ok = await confirmDialog({ title: 'Eject the installer disc?', text: 'Do this once the system is installed, so the virtual machine starts from its own disk. The installer file stays in its shared folder.', confirm: 'Eject' });
            if (!ok) return;
            await del(`/api/vms/${v.id}/devices/${cd.id}`);
            toast('Installer disc ejected.');
          }) }, 'Eject')] })
      : staticRow({ media: deviceIcon('cdrom'), title: 'No disc inserted', sub: 'The virtual machine starts from its own disk.',
        side: insert('Insert installer disc', 'Installer disc inserted. It is used the next time the virtual machine starts.') })]));

  // Hardware
  const others = data.devices.filter((d) => d.kind !== 'cdrom');
  const add = (kind, ic) => [ADD[kind].title, () => addDialog(v, kind, refresh), { icon: ic }];
  const hwCard = card({
    title: 'Hardware',
    sub: others.length ? `${others.length} ${others.length === 1 ? 'device' : 'devices'}${v.running ? '. Changes take effect the next time it starts.' : ''}` : null,
    actions: [menu('Add hardware', [add('disk', 'hard-drive'), add('nic', 'network'), add('usb', 'usb'), 'sep', add('gpu', 'monitor-cog'), add('pci', 'microchip')], { small: true, icon: 'plus' })],
  }, others.length
    ? list(others.map((d) => staticRow({ media: deviceIcon(d.kind), title: d.title, sub: d.detail,
      side: [d.size ? h('span.vm-meta', d.zvol ? diskSize(d.size) : bytes(d.size)) : null,
        d.kind === 'disk' && d.zvol && d.size ? h('button.sm', { type: 'button', onclick: () => growDialog(v, d, refresh) }, 'Make bigger') : null,
        h('button.sm', { type: 'button', onclick: () => removeDevice(v, d, refresh) }, 'Remove')] })))
    : empty({ icon: 'hard-drive', title: 'No hardware yet' }, 'Add a disk to install a system on.'));

  const dangerCard = card({ cls: 'danger-zone' }, h('div.vm-danger',
    h('div.vm-danger-text', h('h2', 'Delete this virtual machine'),
      h('p', 'Removes the virtual machine. You choose whether its disks, with everything installed on them, are erased too.')),
    h('button.danger.vm-delete', { type: 'button', onclick: action(() => deleteFlow(v)) }, 'Delete')));

  mount(el, head, notices, h('div.vm-detail-grid', screenCard, sizeCard, discCard, hwCard, dangerCard));
}

// A radio choice with a title and a line of help.
function option(name, value, checked, onchange, title, help) {
  return h('label.choice.vm-opt', h('input', { type: 'radio', name, value, checked, onchange }),
    h('span.vm-opt-text', h('strong', title), h('span.hint', help)));
}

function editDialog(v, data, refresh) {
  const st = { cores: v.cpus || v.cores || 1, memory: v.memory_mib };
  const ctl = sizeControls({ host: data.host, use: data.memory_use, st, disk: false });
  const disks = data.devices.filter((d) => d.kind === 'disk' && d.size);
  const diskNote = h('p.vm-size-note',
    disks.length ? `${disks.length === 1 ? 'Its disk is' : 'Its disks are'} ${disks.map((d) => diskSize(d.size)).join(' and ')}. ` : '',
    'A disk cannot be made smaller. To make one bigger, turn the virtual machine off and choose Make bigger next to the disk under Hardware.');
  const form = h('form.vm-edit',
    h('fieldset.vm-group', h('legend', 'Processor and memory'),
      v.running || v.paused ? h('p.vm-size-note', 'Changes take effect the next time it starts.') : null,
      ctl.el, diskNote),
    h('fieldset.vm-group', h('legend', 'Details'),
      field('Description', h('input', { name: 'description', value: v.description || '', maxlength: 250 })),
      h('label.check', h('input', { name: 'autostart', type: 'checkbox', checked: v.autostart }), h('span', 'Start whenever the NAS starts'))));
  const dlg = modal({ title: `Change ${v.name}`, body: form, actions: [{ label: 'Save changes', primary: true, onclick: async () => {
    const problem = ctl.problem();
    if (problem) { toast(problem, 'error'); return false; }
    const f = formData(form);
    await put(`/api/vms/${v.id}`, { cores: st.cores, memory_mib: Math.round(st.memory), autostart: f.autostart, description: f.description });
    toast('Changes saved.');
    refresh();
  } }] });
  dlg.el.classList.add('vm-dialog', 'vm-size-dialog');
}

// Grow a virtual disk (a zvol) while the virtual machine is off. TrueNAS
// never shrinks one; the system inside extends its own partition afterwards.
const GB = 1024 ** 3;
// Virtual disks are sized in whole GB (GiB), as the wizard makes them.
const diskSize = (b) => (b % GB === 0 ? diskText(b / GB) : `${(b / GB).toFixed(1)} GB`);
function growDialog(v, d, refresh) {
  const cur = Math.round(d.size / GB);
  const max = Math.floor((d.grow_max || 0) / GB);
  const steps = [16, 32, 64, 128, 256].map((n) => cur + n).filter((n) => n <= max);
  const off = !v.running && !v.paused;
  let pick = steps.length ? steps[0] : null;
  const other = h('input', { type: 'number', name: 'size', min: cur + 1, max: max || undefined, step: 1, value: pick || cur + 1, 'aria-label': 'New size in GB' });
  const choices = steps.map((n, i) => option('grow', String(n), i === 0, () => { pick = n; other.value = n; }, diskText(n), `${n - cur} GB more`));
  const chooser = steps.length ? h('div.vm-pass', choices) : null;
  const body = [
    h('p', h('code', d.zvol), ` is ${diskSize(d.size)} now.`, max > cur ? ` It can grow to ${diskText(max)}; that keeps some of the pool free.` : ''),
    !off ? notice('warn', `Turn ${v.name} off first. A disk can only be made bigger while the virtual machine is off.`) : null,
    max <= cur ? notice('warn', 'There is not enough free space in the pool to make this disk bigger.') : null,
    chooser,
    max > cur ? field('New size (GB)', other, 'Or type any size up to the most it can grow to.') : null,
    h('p.vm-size-note', 'Afterwards, the system inside still has to stretch its own partition into the new space, for example with Disk Management on Windows or growpart on Linux. Some systems, like Home Assistant OS, do that by themselves when they start. A disk cannot be made smaller again.'),
  ];
  other.addEventListener('input', () => {
    pick = Number(other.value);
    for (const r of chooser ? chooser.querySelectorAll('input[type=radio]') : []) r.checked = Number(r.value) === pick;
  });
  const dlg = modal({ title: 'Make this disk bigger?', body, actions: [{ label: 'Make bigger', primary: true, onclick: async () => {
    if (!off) { toast(`Turn ${v.name} off first.`, 'error'); return false; }
    const n = Math.floor(Number(pick));
    if (!n || n <= cur) { toast(`Choose a size bigger than ${cur} GB.`, 'error'); return false; }
    if (max && n > max) { toast(`This disk can grow to ${max} GB at most.`, 'error'); return false; }
    await post(`/api/vms/${v.id}/devices/${d.id}/grow`, { size_gib: n });
    toast(`Disk is now ${n} GB. Extend the partition inside the virtual machine to use the space.`);
    refresh();
  } }] });
  dlg.el.classList.add('vm-dialog');
  if (!off || max <= cur) dlg.el.querySelector('.actions button.primary').disabled = true;
  return dlg;
}

async function removeDevice(v, d, refresh) {
  try {
    if (d.kind === 'disk' && d.zvol) {
      let mode = 'keep';
      const pick = await new Promise((resolve) => {
        let done = false;
        const body = [
          h('p', 'What should happen to the data on ', h('code', d.zvol), '?'),
          option('mode', 'keep', true, () => { mode = 'keep'; }, 'Keep the data', 'Only unplugs the disk. It stays in the pool and still takes up space.'),
          option('mode', 'erase', false, () => { mode = 'erase'; }, 'Erase the disk', 'Deletes everything on it for good and frees the space.'),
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
  const body = h('div.vm-add-body', h('p', ADD[kind].intro), loading());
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
    const parts = [h('p', ADD[kind].intro)];
    if (kind === 'disk') {
      if (!pt.pools.length) parts.push(notice('warn', 'There is no pool to put the disk in.'));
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
        parts.push(notice('warn', 'Device pass-through is turned off on this NAS. Turn on IOMMU (called VT-d on Intel and AMD-Vi on AMD) in the computer\'s BIOS settings, then restart the NAS.'));
      }
      if (!list.length) parts.push(h('p.vm-picker-empty', kind === 'usb' ? 'No USB devices are plugged into the NAS.' : 'No such devices were found.'));
      parts.push(h('div.vm-pass', list.map((c) =>
        h('label.choice.vm-opt' + (c.available ? '' : '.vm-unavailable'), h('input', { type: 'radio', name: 'dev', value: c.id, disabled: !c.available, onchange: () => { pickValue = c.id; } }),
          h('span.vm-opt-text', h('strong', c.name),
            h('span.vm-mono', c.group ? `${c.id}, group ${c.group}` : c.id),
            c.problem ? h('span.vm-problem', c.problem) : c.warning ? h('span.hint', c.warning) : null)))));
      if (kind === 'gpu' && list.length) {
        parts.push(h('p.hint', 'A graphics card often comes with a sound part in the same group. Add that too so HDMI sound works.'));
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
      option('disks', 'keep', true, () => { erase = false; }, 'Keep the disks', 'They stay in the pool, so you can attach them to a new virtual machine later. They keep taking up space.'),
      option('disks', 'erase', false, () => { erase = true; }, 'Erase the disks too', 'Everything installed inside the virtual machine is deleted for good and the space is freed.'),
    ];
    const dlg = modal({ title: `Delete ${v.name}?`, body, actions: [{ label: 'Next', primary: true, onclick: () => { done = true; resolve(true); } }] });
    dlg.el.classList.add('vm-dialog');
    dlg.el.addEventListener('close', () => { if (!done) resolve(false); });
  });
  if (!choice) return;
  const ok = await confirmDialog({
    title: erase ? `Delete ${v.name} and erase its disks?` : `Delete ${v.name}?`,
    text: erase ? 'The virtual machine and everything installed in it will be gone for good.' : 'The virtual machine is removed. Its disks stay in the pool.',
    confirm: erase ? 'Delete and erase' : 'Delete virtual machine', danger: true, typeToConfirm: v.name,
  });
  if (!ok) return;
  await followJob(await del(`/api/vms/${v.id}`, { confirm: v.name, delete_disks: erase }), `Deleting ${v.name}…`);
  toast(`${v.name} deleted.`);
  go('/vms');
}
