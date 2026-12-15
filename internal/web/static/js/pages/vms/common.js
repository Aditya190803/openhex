// Small helpers shared by the virtual machine pages.
import { h, get, post, pill, bytes, toast, followJob, modal, mount, loading, errorBox } from '../../ui.js';

export const enc = encodeURIComponent;

export function statePill(v) {
  return pill(v.state_text || 'Unknown', v.tone || 'muted');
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

const words = {
  start: ['Starting…', 'is starting.'],
  stop: ['Shutting down…', 'is turned off.'],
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

// The buttons that fit a VM's state. confirmDialog is passed in by the caller
// so this file stays free of page state.
export function powerButtons(v, run, confirmDialog) {
  const b = (label, act, cls = '') => h('button' + cls, { type: 'button', onclick: run(async () => {
    if (act === 'poweroff') {
      const ok = await confirmDialog({ title: `Force off ${v.name}?`, text: 'This is like pulling the power plug. Anything not saved inside the virtual machine is lost. Use "Shut down" first if you can.', confirm: 'Force off', danger: true });
      if (!ok) return;
    }
    await power(v, act);
  }) }, label);
  if (v.running) return [b('Shut down', 'stop'), b('Restart', 'restart'), b('Pause', 'suspend'), b('Force off', 'poweroff', '.danger')];
  if (v.paused) return [b('Resume', 'resume', '.primary'), b('Force off', 'poweroff', '.danger')];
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
          h('p.hint', 'If you know where the file is, type its full path. It starts with /mnt/ and the pool name.'), typed)],
      actions: [{ label: 'Use typed path', onclick: () => {
        const p = typed.value.trim();
        if (!p.startsWith('/mnt/') || !/\.(iso|img)$/i.test(p)) { toast('Type a path that starts with /mnt/ and ends in .iso', 'error'); return false; }
        chosen = p; resolve(p); return true;
      } }],
    });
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
      parts.push(h('p.vm-where', path ? h('span', 'In ', h('code', path)) : 'Your shared folders',
        data.parent || path ? h('button.small', { type: 'button', onclick: () => show(data.parent || '') }, data.parent ? 'Up one folder' : 'Back to all folders') : null));
      if (data.files.length) {
        parts.push(h('ul.list.vm-files', data.files.map((f) => h('li',
          h('span.vm-file-icon', { 'aria-hidden': 'true' }, '◉'),
          h('span.grow', h('strong', f.name), h('div.hint', f.path)),
          h('span.muted', bytes(f.size)),
          h('button.small.primary', { type: 'button', onclick: () => choose(f.path) }, 'Use this')))));
      } else if (data.available) {
        parts.push(h('p.muted', path ? 'No .iso files in this folder.' : 'No .iso files at the top of your shared folders. Open a folder to look inside.'));
      }
      if (data.folders.length) {
        parts.push(h('h3', path ? 'Folders' : 'Shared folders'));
        parts.push(h('ul.list.vm-folders', data.folders.map((f) => h('li',
          h('span.vm-file-icon', { 'aria-hidden': 'true' }, '▸'),
          h('span.grow', f.name),
          h('button.small', { type: 'button', onclick: () => show(f.path) }, 'Open')))));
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
  return h('div.vm-iso-help',
    h('p', 'A virtual machine installs from an installer file (an .iso), just like a USB stick for a real computer.'),
    h('ol.vm-steps',
      h('li', 'Download the installer on your computer, for example Windows 11 from microsoft.com or Ubuntu from ubuntu.com.'),
      h('li', 'Copy it into a shared folder on the NAS, for example one called "isos".'),
      h('li', 'Pick it here.')),
    h('p.hint', 'TrueNAS cannot download installer files for virtual machines by itself, so this step happens on your computer.'));
}
