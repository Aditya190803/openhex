// Small helpers shared by the shared-folder pages.
import { h, pill, bytes, meter, toast, link, icon, percent, get } from '../../ui.js';

export const enc = encodeURIComponent;

// Address of a folder page, with an optional path inside it.
export function folderPath(name, rel = '') {
  const parts = rel ? rel.split('/').map(enc) : [];
  return ['/shares', enc(name), ...parts].join('/');
}

// "Everyone: read and change files" style text for an access setting.
export function accessText(a) {
  if (!a) return 'Unknown';
  if (a.mode === 'everyone') return `Everyone with an account on the NAS: ${a.write ? 'can read and change files' : 'can only read files'}`;
  if (a.mode === 'people') {
    return a.people.map((p) => `${p.name} (${p.write ? 'read and change' : 'read only'})`).join(', ');
  }
  return (a.summary || []).join('; ') || 'Set up in TrueNAS';
}

// Pills for the folder's special settings.
export function sharePills(s) {
  return [
    !s.enabled ? pill('Turned off', 'warn') : null,
    s.locked ? pill('Locked', 'bad') : null,
    s.readonly ? pill('Read-only', 'info') : null,
    s.time_machine ? pill('Time Machine', 'info') : null,
    s.nfs && s.nfs.enabled ? pill('Linux (NFS)', 'info') : null,
    s.access && s.access.mode === 'people' ? pill('Private', 'muted') : null,
  ];
}

// Initials for a person's avatar.
export function initials(name) {
  const parts = String(name || '?').split(/[\s._-]+/).filter(Boolean);
  const s = parts.length > 1 ? parts[0][0] + parts[1][0] : String(name || '?').slice(0, 2);
  return s.toUpperCase();
}

// A small round avatar; the colour follows the name so it stays the same everywhere.
export function avatar(name, cls = '') {
  let n = 0;
  for (const c of String(name)) n = (n * 31 + c.charCodeAt(0)) >>> 0;
  return h(`span.avatar.sh-avatar.sh-hue-${n % 6}${cls ? '.' + cls : ''}`, { 'aria-hidden': 'true', title: name }, initials(name));
}

// Who can use a folder: avatars or an icon, then the plain words.
export function whoLine(a) {
  let lead;
  if (a && a.mode === 'people' && a.people.length) {
    const shown = a.people.slice(0, 4);
    lead = h('span.sh-avatars', shown.map((p) => avatar(p.name)),
      a.people.length > shown.length ? h('span.avatar.sh-avatar.sh-more', `+${a.people.length - shown.length}`) : null);
  } else {
    lead = h('span.sh-who-ico', icon(a && a.mode === 'custom' ? 'shield' : 'users'));
  }
  return h('div.sh-who', lead, h('span.sh-who-text', accessText(a)));
}

// Space line with a meter when there is a size limit.
export function spaceBlock(s) {
  if (s.limit) {
    const p = percent(s.used, s.limit);
    return h('div.sh-space',
      h('div.sh-space-line', h('span.sh-space-used', bytes(s.used)), h('span.muted', `used of its ${bytes(s.limit)} limit`), h('span.sh-space-pct', `${p}%`)),
      meter(s.used, s.limit));
  }
  const pool = h('div.meter.sh-meter-pool', { role: 'presentation' }, h('span'));
  const whole = (s.used || 0) + (s.free || 0);
  pool.firstChild.style.width = `${whole ? Math.max(0.6, (s.used / whole) * 100) : 0}%`;
  return h('div.sh-space',
    h('div.sh-space-line', h('span.sh-space-used', bytes(s.used)), h('span.muted', `used · no size limit, ${bytes(s.free)} free on pool ${s.pool || '?'}`)),
    pool);
}

// Copy text to the clipboard. The clipboard API only works over https (or
// on localhost), so fall back to a hidden text box and the copy command.
export async function copyText(text) {
  try {
    if (navigator.clipboard && window.isSecureContext) { await navigator.clipboard.writeText(text); return true; }
  } catch { /* fall back */ }
  const box = h('textarea.sh-copy-box', { readonly: true, 'aria-hidden': 'true', tabindex: '-1' });
  box.value = text;
  const back = document.activeElement;
  document.body.append(box);
  box.select();
  let ok = false;
  try { ok = document.execCommand('copy'); } catch { ok = false; }
  box.remove();
  if (back && back.focus) back.focus({ preventScroll: true });
  return ok;
}

export async function copy(text, btn, what = 'Copied.') {
  if (await copyText(text)) {
    toast(what);
    if (btn) {
      btn.classList.add('sh-copied');
      setTimeout(() => btn.classList.remove('sh-copied'), 1600);
    }
  } else {
    toast('Copying did not work here. Select the text and copy it by hand: ' + text, 'error');
  }
}

// A copy button with an icon that turns into a tick for a moment.
export function copyButton(text, label = 'Copy') {
  const b = h('button.small.ghost.sh-copy', { type: 'button', title: `Copy ${text}`, onclick: () => copy(text, b) },
    h('span.sh-copy-ico', icon('copy')), h('span.sh-copy-done', icon('check')), label);
  return b;
}

const deviceIcon = { windows: 'monitor', mac: 'laptop', linux: 'square-terminal', iphone: 'smartphone', android: 'tablet' };

// How to connect from each kind of device, as tabs.
export function connectPanel(s) {
  const ways = s.connect || [];
  if (!ways.length) return null;
  const panel = h('div.sh-way', { role: 'tabpanel' });
  const tabs = h('div.sh-tabs', { role: 'tablist', 'aria-label': 'Device' });
  const show = (i) => {
    for (const [j, b] of [...tabs.children].entries()) b.setAttribute('aria-selected', String(i === j));
    const w = ways[i];
    panel.replaceChildren(
      h('ol.sh-steps', w.steps.map((st) => h('li', h('span.sh-step-text', st)))),
      h('div.sh-addresses',
        h('span.sh-addr-label', w.address.length > 1 ? 'Address (either works)' : 'Address'),
        w.address.map((a, k) => h('div.sh-address',
          k > 0 ? h('span.hint.sh-or', 'or') : null,
          h('code', a),
          copyButton(a)))));
  };
  ways.forEach((w, i) => tabs.append(h('button.sh-tab', { type: 'button', role: 'tab', onclick: () => show(i) },
    icon(deviceIcon[w.device] || 'monitor'), w.title)));
  const guess = /iPhone|iPad/.test(navigator.userAgent || '') ? 'iphone' : /Android/.test(navigator.userAgent || '') ? 'android'
    : /Mac/.test(navigator.userAgent || '') ? 'mac' : /Linux/.test(navigator.userAgent || '') ? 'linux' : 'windows';
  show(Math.max(0, ways.findIndex((w) => w.device === guess)));
  return h('div.sh-connect', tabs, panel);
}

let editorCount = 0;

// Choose who may use a folder. people: [{name, full_name, smb}].
// Returns {el, value(), touched()}.
export function accessEditor(people, current) {
  const id = `sh-who-${++editorCount}`;
  const cur = current || { mode: 'everyone', write: true, people: [] };
  let touched = false;
  const mark = () => { touched = true; sync(); };
  const everyone = h('input', { type: 'radio', name: id, value: 'everyone', checked: cur.mode !== 'people', onchange: mark });
  const chosen = h('input', { type: 'radio', name: id, value: 'people', checked: cur.mode === 'people', onchange: mark });
  const everyoneWrite = h('select', { 'aria-label': 'What everyone can do', onchange: mark },
    h('option', { value: 'write', selected: cur.mode !== 'everyone' || cur.write }, 'can read and change files'),
    h('option', { value: 'read', selected: cur.mode === 'everyone' && !cur.write }, 'can only read files'));
  const rows = people.map((p) => {
    const was = (cur.people || []).find((x) => x.name === p.name);
    const box = h('input', { type: 'checkbox', value: p.name, checked: !!was, disabled: !p.smb, onchange: mark });
    const mode = h('select', { 'aria-label': `What ${p.name} can do`, disabled: !p.smb, onchange: mark },
      h('option', { value: 'write', selected: !was || was.write }, 'Read and change'),
      h('option', { value: 'read', selected: was && !was.write }, 'Read only'));
    const row = h('div.sh-person' + (p.smb ? '' : '.sh-person-off'),
      h('label.check', box, avatar(p.name),
        h('span.sh-person-name', h('strong', p.name), p.full_name && p.full_name !== p.name ? h('span.muted', ` ${p.full_name}`) : null)),
      p.smb ? mode : h('span.hint', 'Not allowed to use shared folders yet'));
    return { p, box, mode, row };
  });
  const list = h('div.sh-people', rows.length ? rows.map((r) => r.row) : h('p.hint', 'There are no people yet.'),
    rows.some((r) => !r.p.smb) || !rows.length ? h('p.hint.sh-people-note', icon('info'), h('span', 'Add people, or let them use shared folders, under ', link('/people', 'People'), '.')) : null);
  const everyoneRow = h('div.sh-indent', h('span', 'Everyone'), everyoneWrite);
  function sync() {
    everyoneRow.hidden = !everyone.checked;
    list.hidden = !chosen.checked;
  }
  const el = h('fieldset.sh-access',
    h('legend', 'Who can use it'),
    cur.mode === 'custom' ? h('div.notice.warn', h('p', 'This folder\'s access was set up in TrueNAS: ', accessText(cur), '. Choosing here replaces it.')) : null,
    h('div.sh-access-opt',
      h('label.check.sh-opt', everyone, h('span.sh-opt-ico', icon('users')),
        h('span.sh-opt-text', h('strong', 'Everyone with an account on the NAS'), h('span.hint', 'Simplest for a family folder.'))),
      everyoneRow),
    h('div.sh-access-opt',
      h('label.check.sh-opt', chosen, h('span.sh-opt-ico', icon('lock')),
        h('span.sh-opt-text', h('strong', 'Only people I choose'), h('span.hint', 'Everyone else cannot see the files.'))),
      list));
  sync();
  return {
    el,
    touched: () => touched || cur.mode !== 'custom',
    value() {
      if (everyone.checked) return { mode: 'everyone', write: everyoneWrite.value === 'write', people: [] };
      return { mode: 'people', write: false, people: rows.filter((r) => r.box.checked).map((r) => ({ name: r.p.name, write: r.mode.value === 'write' })) };
    },
  };
}

// Optional size limit. Returns {el, value()} in bytes (0 = no limit).
export function limitField(current) {
  const on = h('input', { type: 'checkbox', checked: !!current, onchange: () => sync() });
  const tb = current && current >= 1e12;
  const num = h('input', { type: 'number', min: '1', step: 'any', 'aria-label': 'Size limit', value: current ? String(+(current / (tb ? 1e12 : 1e9)).toFixed(2)) : '100' });
  const unit = h('select', { 'aria-label': 'Unit' }, h('option', { value: '1e9', selected: !tb }, 'GB'), h('option', { value: '1e12', selected: tb }, 'TB'));
  const row = h('div.row.sh-limit', num, unit);
  function sync() { row.hidden = !on.checked; }
  sync();
  return {
    el: h('div.field.sh-box',
      h('label.check.sh-opt', on, h('span.sh-opt-ico', icon('gauge')),
        h('span.sh-opt-text', h('strong', 'Limit how much space it can use'),
          h('span.hint', 'Handy to stop one folder (or a Time Machine backup) filling the whole pool.'))),
      row),
    value() {
      if (!on.checked) return 0;
      const n = Number(num.value);
      if (!(n > 0)) throw new Error('Enter a size limit, or untick the box.');
      return Math.round(n * Number(unit.value));
    },
  };
}

// A tick box laid out like the others in the dialogs: icon, bold title, hint.
export function optionCheck(input, ico, title, hint) {
  return h('label.check.sh-opt.sh-box', input, h('span.sh-opt-ico', icon(ico)),
    h('span.sh-opt-text', h('strong', title), hint ? h('span.hint', hint) : null));
}

// An icon for a file kind.
const kinds = {
  folder: ['folder', 'folder'], image: ['file-image', 'image'], photo: ['file-image', 'image'],
  video: ['file-video', 'video'], audio: ['file-music', 'audio'], document: ['file-text', 'doc'],
  text: ['file-text', 'text'], archive: ['file-archive', 'archive'], link: ['link', 'link'], file: ['file', 'file'],
};
export function kindTone(kind) { return (kinds[kind] || kinds.file)[1]; }
export function kindIcon(kind, big) {
  const [name, tone] = kinds[kind] || kinds.file;
  return h(`span.sh-icon.sh-k-${tone}${big ? '.sh-icon-big' : ''}`, { 'aria-hidden': 'true' }, icon(name));
}

// ---- files ----

const kindWords = { folder: 'Folder', image: 'Picture', photo: 'Photo', video: 'Video', audio: 'Sound or music', document: 'Document', text: 'Text file', archive: 'Archive', link: 'Link', file: 'File' };

// "JPG picture", "PDF document", "Folder".
export function typeLabel(e) {
  if (e.folder) return 'Folder';
  const word = kindWords[e.kind] || 'File';
  const dot = e.name.lastIndexOf('.');
  const ext = dot > 0 ? e.name.slice(dot + 1).toUpperCase() : '';
  if (!ext || ext.length > 6) return word;
  return `${ext} ${word.toLowerCase()}`;
}

// A full local date and time, like "12 Mar 2026, 14:05".
export function when(d) {
  if (!d) return '';
  try { return new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' }).format(new Date(d)); } catch { return String(d); }
}

// The network addresses of a path inside a shared folder:
// {windows: "\\\\TRUENAS\\Family\\Photos" (written \\TRUENAS\Family\Photos), other: "smb://truenas.local/Family/Photos"}.
export function netAddress(s, rel = '') {
  const way = (d) => (s.connect || []).find((w) => w.device === d);
  const win = way('windows');
  const mac = way('mac') || way('linux');
  const parts = rel ? rel.split('/') : [];
  return {
    windows: win && win.address[0] ? [win.address[0], ...parts].join('\\') : '',
    other: mac && mac.address[0] ? [mac.address[0], ...parts.map(enc)].join('/') : '',
  };
}

// The path on the NAS itself, such as /mnt/tank/Family/Photos.
export function nasPath(s, rel = '') { return rel ? `${s.path}/${rel}` : s.path; }

// Hand a file to the browser as a download.
export async function download(s, e) {
  const f = await get(`/api/shares/${enc(s.name)}/file?mode=download&path=${enc(e.path)}`);
  const a = h('a.sr-only', { href: f.data, download: f.name || e.name });
  document.body.append(a);
  a.click();
  a.remove();
}
