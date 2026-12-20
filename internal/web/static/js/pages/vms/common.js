// Small helpers shared by the virtual machine pages.
import { h, get, post, pill, bytes, toast, followJob, modal, mount, loading, errorBox, icon } from '../../ui.js';

export const enc = encodeURIComponent;

// The state pill. A running machine gets a gently pulsing dot.
export function statePill(v) {
  const p = pill(v.state_text || 'Unknown', v.tone || 'muted');
  if (v.running) p.classList.add('vm-live');
  return p;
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

export function resources(v) {
  return `${v.cpus} ${v.cpus === 1 ? 'processor core' : 'processor cores'} · ${memText(v.memory_mib)} memory`;
}

// Which picture fits a VM: guessed from its name and description, since
// TrueNAS does not record the operating system.
export function osLook(v) {
  const s = `${v.name || ''} ${v.description || ''}`.toLowerCase();
  if (/windows|win1\d|win2\d/.test(s)) return { icon: 'monitor', tone: 'accent', label: 'Windows' };
  if (/home ?assistant|haos/.test(s)) return { icon: 'house', tone: 'teal', label: 'Home Assistant' };
  if (/linux|ubuntu|debian|fedora|arch|mint|centos|rocky|alma|suse|kali|pop/.test(s)) return { icon: 'square-terminal', tone: 'violet', label: 'Linux' };
  if (/bsd|pfsense|opnsense/.test(s)) return { icon: 'shield', tone: 'warn', label: 'BSD' };
  return { icon: 'server', tone: 'accent', label: '' };
}

// The picture for a preset in the wizard.
export function presetLook(kind) {
  return { windows: { icon: 'monitor', tone: 'accent' }, linux: { icon: 'square-terminal', tone: 'violet' } }[kind]
    || { icon: 'box', tone: 'teal' };
}

// The icon for a piece of VM hardware.
export function deviceLook(kind) {
  return {
    disk: ['hard-drive', 'accent'], raw: ['hard-drive', 'accent'], cdrom: ['disc-3', 'violet'],
    nic: ['network', 'teal'], display: ['monitor', 'violet'], usb: ['usb', 'warn'], pci: ['microchip', 'bad'],
  }[kind] || ['puzzle', ''];
}

// A small chip: icon and a short fact, like "2 cores".
export function chip(name, text, title) {
  return h('span.vm-chip', title ? { title } : null, icon(name), h('span', text));
}

// A tone tile holding an icon.
export function tile(name, tone, big) {
  return h('span.tone-tile' + (tone ? '.' + tone : '') + (big ? '.big' : ''), icon(name));
}

// A card heading with an icon tile, title and optional things on the right.
export function cardHead(name, tone, title, ...right) {
  return h('div.card-head', h('div.card-title', tile(name, tone), h('h2', title)), right.length ? h('div.vm-head-right', right) : null);
}

const words = {
  start: ['Starting…', 'is starting.'],
  stop: ['Shutting down…', 'is turned off.'],
  restart: ['Restarting…', 'restarted.'],
  poweroff: ['Turning off…', 'was turned off.'],
  suspend: ['Pausing…', 'is paused.'],
  resume: ['Resuming…', 'is running again.'],
};

const powerIcon = { start: 'play', stop: 'power', restart: 'rotate-cw', poweroff: 'plug', suspend: 'pause', resume: 'play' };

// Run a power action on a VM and tell the person what happened.
export async function power(v, act) {
  const reply = await post(`/api/vms/${v.id}/power`, { action: act });
  await followJob(reply, `${v.name}: ${words[act][0]}`);
  toast(`${v.name} ${words[act][1]}`);
}

// The buttons that fit a VM's state. confirmDialog is passed in by the caller
// so this file stays free of page state. small: true gives compact buttons.
export function powerButtons(v, run, confirmDialog, small = false) {
  const sz = small ? '.small' : '';
  const b = (label, act, cls = '') => h('button' + sz + cls, { type: 'button', onclick: run(async () => {
    if (act === 'poweroff') {
      const ok = await confirmDialog({ title: `Force off ${v.name}?`, text: 'This is like pulling the power plug. Anything not saved inside the virtual machine is lost. Use "Shut down" first if you can.', confirm: 'Force off', danger: true });
      if (!ok) return;
    }
    await power(v, act);
  }) }, icon(powerIcon[act]), label);
  if (v.running) {
    return [h('div.vm-seg', b('Shut down', 'stop'), b('Restart', 'restart'), b('Pause', 'suspend')),
      b('Force off', 'poweroff', '.vm-force')];
  }
  if (v.paused) return [b('Resume', 'resume', '.primary'), b('Force off', 'poweroff', '.vm-force')];
  return [b('Start', 'start', '.primary')];
}

// A dialog to pick an installer (.iso) file from the shared folders.
// Resolves with the chosen path, or null.
export function pickISO() {
  return new Promise((resolve) => {
    let chosen = null;
    const body = h('div.vm-picker');
    const typed = h('input', { type: 'text', placeholder: '/mnt/tank/isos/ubuntu.iso', autocomplete: 'off', 'aria-label': 'Path of the installer file' });
    const dlg = modal({
      title: 'Pick the installer file', wide: true,
      body: [body,
        h('details.vm-manual', h('summary', 'Type the path instead'),
          h('div.vm-manual-body',
            h('p.hint', 'If you know where the file is, type its full path. It starts with /mnt/ and the pool name.'), typed))],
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
      if (!data.available) {
        parts.push(h('p.notice.warn', 'OpenHex cannot look inside folders on this NAS. Type the path below instead.'));
      }
      parts.push(h('div.vm-where',
        h('span.vm-where-path', icon(path ? 'folder-open' : 'layers'),
          path ? h('span', 'In ', h('code', path)) : h('strong', 'Your shared folders')),
        data.parent || path ? h('button.small.ghost', { type: 'button', onclick: () => show(data.parent || '') },
          icon(data.parent ? 'arrow-up' : 'arrow-left'), data.parent ? 'Up one folder' : 'Back to all folders') : null));
      if (data.files.length) {
        parts.push(h('h3.vm-sub', 'Installer files'));
        parts.push(h('ul.list.vm-rows.vm-files', data.files.map((f) => h('li',
          tile('disc-3', 'violet'),
          h('span.grow.vm-row-text', h('strong', f.name), h('span.hint', f.path)),
          h('span.vm-size', bytes(f.size)),
          h('button.small.primary', { type: 'button', onclick: () => choose(f.path) }, 'Use this')))));
      } else if (data.available) {
        parts.push(h('div.vm-picker-empty', icon('disc-3'),
          h('span', path ? 'No .iso files in this folder.' : 'No .iso files at the top of your shared folders. Open a folder to look inside.')));
      }
      if (data.folders.length) {
        parts.push(h('h3.vm-sub', path ? 'Folders' : 'Shared folders'));
        parts.push(h('ul.list.vm-rows.vm-folders', data.folders.map((f) => h('li',
          tile('folder', 'accent'),
          h('span.grow.vm-row-text', h('strong', f.name)),
          h('button.small', { type: 'button', onclick: () => show(f.path) }, 'Open', icon('chevron-right'))))));
      } else if (!path && data.available) {
        parts.push(h('p.muted', 'There are no shared folders yet. Make one on the Shared folders page and copy the installer into it.'));
      }
      mount(body, parts);
    };
    show('');
  });
}

// Why there is no download button, said once in plain words.
export function isoHelp() {
  const step = (n, name, text) => h('li', h('span.vm-howto-num', String(n)), tile(name, 'accent'), h('span', text));
  return h('div.vm-iso-help',
    h('p.muted', 'A virtual machine installs from an installer file (an .iso), just like a USB stick for a real computer.'),
    h('ol.vm-howto',
      step(1, 'download', 'Download the installer on your computer, for example Windows 11 from microsoft.com or Ubuntu from ubuntu.com.'),
      step(2, 'folder-input', 'Copy it into a shared folder on the NAS, for example one called "isos".'),
      step(3, 'disc-3', 'Pick it here.')),
    h('p.hint', 'TrueNAS cannot download installer files for virtual machines by itself, so this step happens on your computer.'));
}
