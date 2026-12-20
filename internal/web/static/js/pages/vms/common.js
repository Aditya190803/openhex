// Small helpers shared by the virtual machine pages.
import { h, get, post, badge, bytes, toast, followJob, modal, mount, loading, errorBox, icon, openMenu, list, listRow, notice } from '../../ui.js';

export const enc = encodeURIComponent;

// A kit list row that is not a link: listRow's parts on the <li> itself, so
// the row fills the list (listRow nests a <div> that does not stretch).
export function staticRow(opts) {
  const li = listRow(opts);
  const inner = li.firstElementChild;
  if (!inner || inner.tagName !== 'DIV') return li;
  li.className = inner.className;
  li.replaceChildren(...inner.childNodes);
  return li;
}

// The state as a badge: a dot and a word.
export function statePill(v) {
  return badge(v.tone || 'neutral', v.state_text || 'Unknown');
}

// 4096 MiB -> "4 GB"
export function memText(mib) {
  if (!mib) return '–';
  if (mib >= 1024) {
    const g = mib / 1024;
    return `${Number.isInteger(g) ? g : g.toFixed(1)} GB`;
  }
  return `${mib} MB`;
}

export const coresText = (n) => `${n} ${n === 1 ? 'core' : 'cores'}`;

// "2 cores and 4 GB of memory"
export function sizeText(v) {
  return `${coresText(v.cpus)} and ${memText(v.memory_mib)} of memory`;
}

// What a VM runs, guessed from its name and description, since TrueNAS does
// not record the operating system. Empty when there is no good guess.
export function osLabel(v) {
  const s = `${v.name || ''} ${v.description || ''}`.toLowerCase();
  if (/windows|win1\d|win2\d/.test(s)) return 'Windows';
  if (/home ?assistant|haos/.test(s)) return 'Home Assistant OS';
  if (/linux|ubuntu|debian|fedora|arch|mint|centos|rocky|alma|suse|kali|pop/.test(s)) return 'Linux';
  if (/bsd|pfsense|opnsense/.test(s)) return 'BSD';
  return '';
}

// A line icon for what a VM runs (drawn in --muted, like every list icon).
export function osIcon(v) {
  const os = typeof v === 'string' ? v : osLabel(v);
  return { Windows: 'laptop-minimal', Linux: 'square-terminal', 'Home Assistant OS': 'house', BSD: 'shield' }[os] || 'monitor';
}

// A plain one-colour icon for a piece of VM hardware (content, not decoration).
export function deviceIcon(kind) {
  return icon({ disk: 'hard-drive', raw: 'hard-drive', cdrom: 'disc-3', nic: 'network', display: 'monitor',
    usb: 'usb', pci: 'microchip', gpu: 'monitor-cog' }[kind] || 'puzzle');
}

// A button that opens the kit's menu under it.
//   menu('Add hardware', [['Add a disk', () => ...], ...], { icon: 'plus' })
// An item may carry a third value, { danger: true } or { icon: 'name' }.
export function menu(label, items, { small = false, icon: ic = null } = {}) {
  const btn = h('button' + (small ? '.sm' : ''), { type: 'button', 'aria-haspopup': 'menu', 'aria-expanded': 'false' },
    ic ? icon(ic) : null, h('span', label), icon('chevron-down'));
  btn.addEventListener('click', () => openMenu(btn, items.filter(Boolean).map((it) =>
    (it === 'sep' ? it : { label: it[0], onclick: it[1], ...(it[2] || {}) }))));
  return btn;
}

const words = {
  start: ['Starting…', 'is starting.'],
  stop: ['Shutting down…', 'is shutting down.'],
  restart: ['Restarting…', 'restarted.'],
  poweroff: ['Turning off…', 'was turned off.'],
  suspend: ['Pausing…', 'is paused.'],
  resume: ['Resuming…', 'is running again.'],
};

// Run a power action on a VM and tell the person what happened.
export async function power(v, act) {
  const reply = await post(`/api/vms/${v.id}/power`, { action: act });
  await followJob(reply, `${v.name}: ${words[act][0]}`);
  toast(`${v.name} ${words[act][1]}`);
}

async function forceOff(v, confirmDialog) {
  const ok = await confirmDialog({ title: `Force off ${v.name}?`, text: 'This is like pulling the power plug. Anything not saved inside the virtual machine is lost. Use Shut down first if you can.', confirm: 'Force off', danger: true });
  if (ok) await power(v, 'poweroff');
}

// The power buttons for a VM's page head, secondary first and the main one last.
// confirmDialog is passed in so this file stays free of page state.
export function powerButtons(v, run, confirmDialog) {
  const b = (label, act, cls = '') => h('button' + cls, { type: 'button', onclick: run(() => power(v, act)) }, label);
  if (v.running) {
    return [
      menu('More', [['Pause', run(() => power(v, 'suspend')), { icon: 'pause' }], ['Force off', run(() => forceOff(v, confirmDialog)), { icon: 'power', danger: true }]]),
      b('Restart', 'restart'),
      b('Shut down', 'stop'),
    ];
  }
  if (v.paused) return [h('button', { type: 'button', onclick: run(() => forceOff(v, confirmDialog)) }, 'Force off'), b('Resume', 'resume', '.primary')];
  return [b('Start', 'start', '.primary')];
}

// The one action a VM row in the list offers.
export function rowAction(v, run) {
  const [label, act] = v.running ? ['Shut down', 'stop'] : v.paused ? ['Resume', 'resume'] : ['Start', 'start'];
  return h('button.sm', { type: 'button', onclick: run(() => power(v, act)) }, label);
}

// A dialog to pick an installer (.iso) file from the shared folders.
// Resolves with the chosen path, or null.
export function pickISO() {
  return new Promise((resolve) => {
    let chosen = null;
    const body = h('div.vm-picker');
    const typed = h('input', { type: 'text', placeholder: '/mnt/tank/isos/ubuntu.iso', autocomplete: 'off', spellcheck: 'false', 'aria-label': 'Path of the installer file' });
    const dlg = modal({
      title: 'Pick the installer file', wide: true,
      body: [body,
        h('details.vm-manual', h('summary', 'Type the path instead'),
          h('div.vm-manual-body', typed,
            h('p.hint', 'If you know where the file is, type its full path. It starts with /mnt/ and the pool name.')))],
      actions: [{ label: 'Use typed path', onclick: () => {
        const p = typed.value.trim();
        if (!p.startsWith('/mnt/') || !/\.(iso|img)$/i.test(p)) { toast('Type a path that starts with /mnt/ and ends in .iso or .img.', 'error'); return false; }
        chosen = p; resolve(p); return true;
      } }],
    });
    dlg.el.classList.add('vm-dialog');
    dlg.el.addEventListener('close', () => { if (!chosen) resolve(null); });
    const choose = (p) => { chosen = p; resolve(p); dlg.close(); };
    const show = async (path) => {
      mount(body, loading('Looking for installer files…'));
      let data;
      try { data = await get('/api/vms/isos' + (path ? `?path=${enc(path)}` : '')); } catch (e) { mount(body, errorBox(e, () => show(path))); return; }
      const parts = [];
      if (!data.available) parts.push(notice('warn', 'OpenHex cannot look inside folders on this NAS. Type the path below instead.'));
      parts.push(h('div.vm-where',
        h('div.vm-where-text', h('span.meta', 'Looking in'), path ? h('code.vm-path', path) : h('strong', 'Shared folders')),
        data.parent || path ? h('button.sm', { type: 'button', onclick: () => show(data.parent || '') },
          icon('arrow-up'), data.parent ? 'Up one folder' : 'All shared folders') : null));
      const rows = [];
      for (const f of data.files) {
        rows.push(staticRow({ media: 'disc-3', title: f.name, sub: bytes(f.size),
          side: h('button.sm.primary', { type: 'button', onclick: () => choose(f.path) }, 'Use this') }));
      }
      for (const f of data.folders) {
        rows.push(listRow({ media: 'folder', title: f.name, sub: path ? 'Folder' : 'Shared folder', onclick: () => show(f.path) }));
      }
      if (rows.length) parts.push(h('div.vm-picker-list', list(rows)));
      if (!data.files.length && data.available) {
        parts.push(h('p.vm-picker-empty', path ? 'There are no .iso files in this folder.'
          : data.folders.length ? 'There are no .iso files at the top of your shared folders. Open a folder to look inside.'
            : 'There are no shared folders yet. Make one on the Shared folders page and copy the installer into it.'));
      }
      mount(body, parts);
    };
    show('');
  });
}

// Why there is no download button, said once in plain words.
export function isoHelp() {
  return h('div.vm-iso-help',
    h('p.vm-step-lead', 'A virtual machine installs from an installer file (an .iso), like a USB stick for a real computer. TrueNAS cannot download one by itself, so:'),
    h('ol.vm-howto',
      h('li', 'Download the installer on your computer, for example Windows 11 from microsoft.com or Ubuntu from ubuntu.com.'),
      h('li', 'Copy it into a shared folder on the NAS, for example one called isos.'),
      h('li', 'Pick it here.')));
}
