// Small helpers shared by the shared-folder pages.
import { h, badge, bytes, meter, meterRow, toast, link, icon, segmented, get } from '../../ui.js';

export const enc = encodeURIComponent;

// Address of a folder page, with an optional path inside it.
export function folderPath(name, rel = '') {
  const parts = rel ? rel.split('/').map(enc) : [];
  return ['/shares', enc(name), ...parts].join('/');
}

// "Anna", "Anna and Ben", "Anna, Ben and Cleo", "Anna, Ben and 3 others".
export function names(list, most = 3) {
  const n = list.length;
  if (!n) return '';
  if (n === 1) return list[0];
  if (n <= most) return `${list.slice(0, -1).join(', ')} and ${list[n - 1]}`;
  return `${list.slice(0, most - 1).join(', ')} and ${n - most + 1} others`;
}

// Who can use a folder, in one sentence (folder page, edit dialog).
export function accessText(a) {
  if (!a) return 'Unknown.';
  if (a.mode === 'everyone') return `Everyone with an account on the NAS can ${a.write ? 'read and change files' : 'only read files'}.`;
  if (a.mode === 'people') {
    const all = a.people.map((p) => p.name);
    if (!all.length) return 'Nobody yet.';
    const writers = a.people.filter((p) => p.write).map((p) => p.name);
    const readers = a.people.filter((p) => !p.write).map((p) => p.name);
    if (!readers.length) return `Only ${names(all, 6)}, who can read and change files.`;
    if (!writers.length) return `Only ${names(all, 6)}, who can only read files.`;
    return `Only ${names(all, 6)}. ${names(writers, 6)} can read and change files; ${names(readers, 6)} can only read them.`;
  }
  const s = (a.summary || []).join('; ');
  return s ? `Set up in TrueNAS: ${s}.` : 'Set up in TrueNAS.';
}

// Who can use a folder, short enough for a table cell.
export function whoShort(a) {
  if (!a) return 'Unknown';
  if (a.mode === 'everyone') return a.write ? 'Everyone can read and change files' : 'Everyone can only read files';
  if (a.mode === 'people') {
    if (!a.people.length) return 'Nobody yet';
    const readers = a.people.filter((p) => !p.write);
    const t = `Only ${names(a.people.map((p) => p.name))}`;
    if (!readers.length) return t;
    if (readers.length === a.people.length) return `${t}, read only`;
    return `${t}; ${names(readers.map((p) => p.name))} can only read`;
  }
  return 'Set up in TrueNAS';
}

// Status of a folder as a badge: the one status style.
export function shareStatus(s) {
  if (s.locked) return badge('bad', 'Locked');
  if (!s.enabled) return badge('warn', 'Turned off');
  if (s.limit && s.used / s.limit >= 0.9) return badge('warn', 'Almost full');
  if (s.readonly) return badge('neutral', 'Read-only');
  return badge('ok', 'Shared');
}

// The same badge for the folder page's title.
export function problemPills(s) { return [shareStatus(s)]; }

// The extras a folder has, as a short sentence: "Time Machine backups. Linux (NFS) on."
export function extrasText(s) {
  return [s.time_machine ? 'Mac backups (Time Machine)' : null, s.nfs && s.nfs.enabled ? 'Linux computers can mount it (NFS)' : null]
    .filter(Boolean).join('. ');
}

// Space used, for the folder page's facts: with a limit, a meter with its
// numbers; without, the size and what is free on the pool.
export function spaceDetail(s) {
  if (s.limit) return meterRow(s.used, s.limit, { label: h('span', h('strong', bytes(s.used)), ` of its ${bytes(s.limit)} limit`) });
  return [h('span', bytes(s.used), h('span.muted', ', no size limit')),
    h('span.sh-dd-sub', `${bytes(s.free)} free on pool ${s.pool || 'tank'}`)];
}

// A small meter for the folders table: against the limit, or the pool.
export function spaceCell(s, pool) {
  const total = s.limit || (pool && pool.size) || 0;
  return h('div.sh-space-cell',
    h('div.sh-space-text', h('span.sh-space-used', bytes(s.used)), h('span.sh-space-of', s.limit ? `of ${bytes(s.limit)}` : 'no limit')),
    total ? meter(s.used, total) : null);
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

// A quiet copy button whose icon turns into a tick for a moment.
// With label null it is a 28px icon-only button with a tooltip.
export function copyButton(text, label = 'Copy', what = 'Copied.') {
  const b = h(label ? 'button.sm.ghost.sh-copy' : 'button.ghost.icon-btn.small.sh-copy', { type: 'button', title: label ? null : `Copy ${text}`,
    'aria-label': `Copy ${text}`, 'data-tip': label ? null : 'Copy', onclick: () => copy(text, b, what) },
  h('span.sh-copy-ico', icon('copy')), h('span.sh-copy-done', icon('check')), label);
  return b;
}

// An address or path in a quiet mono box with a copy button at its end.
export function copyField(text, what = 'Copied.') {
  return h('div.sh-copy-field', h('code', text), copyButton(text, null, what));
}

// How to connect from each kind of device: a segmented switch of devices,
// then numbered steps and the address to type, ready to copy.
export function connectPanel(s) {
  const ways = s.connect || [];
  if (!ways.length) return null;
  const panel = h('div.sh-way', { role: 'tabpanel' });
  const ua = navigator.userAgent || '';
  const guess = /iPhone|iPad/.test(ua) ? 'iphone' : /Android/.test(ua) ? 'android' : /Mac/.test(ua) ? 'mac' : /Linux/.test(ua) ? 'linux' : 'windows';
  const first = Math.max(0, ways.findIndex((w) => w.device === guess));
  const show = (i) => {
    const w = ways[i];
    panel.replaceChildren(
      h('ol.sh-steps', w.steps.map((st) => h('li', st))),
      h('div.sh-addresses',
        h('span.sh-addr-label', w.address.length > 1 ? 'Address to type (either works)' : 'Address to type'),
        w.address.map((a) => copyField(a, 'Address copied.'))));
  };
  const seg = segmented(ways.map((w, i) => ({ id: String(i), label: w.title })), String(first), (id) => show(Number(id)), { label: 'Device' });
  const btns = [...seg.children];
  btns.forEach((b, i) => {
    b.classList.add('sh-tab');
    b.addEventListener('keydown', (e) => {
      const d = e.key === 'ArrowRight' ? 1 : e.key === 'ArrowLeft' ? -1 : 0;
      if (!d) return;
      e.preventDefault();
      const n = (i + d + ways.length) % ways.length;
      btns[n].click();
      btns[n].focus();
    });
  });
  show(first);
  return h('div.sh-connect', h('div.sh-seg-wrap', seg), panel);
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
    h('option', { value: 'write', selected: cur.mode !== 'everyone' || cur.write }, 'Can read and change files'),
    h('option', { value: 'read', selected: cur.mode === 'everyone' && !cur.write }, 'Can only read files'));
  const rows = people.map((p) => {
    const was = (cur.people || []).find((x) => x.name === p.name);
    const box = h('input', { type: 'checkbox', value: p.name, checked: !!was, disabled: !p.smb, onchange: mark });
    const mode = h('select', { 'aria-label': `What ${p.name} can do`, disabled: !p.smb, onchange: mark },
      h('option', { value: 'write', selected: !was || was.write }, 'Read and change'),
      h('option', { value: 'read', selected: was && !was.write }, 'Read only'));
    const row = h('li.sh-person' + (p.smb ? '' : '.sh-person-off'),
      h('label.check', box,
        h('span.sh-person-name', p.name, p.full_name && p.full_name !== p.name ? h('span.muted', ` ${p.full_name}`) : null)),
      p.smb ? mode : h('span.hint', 'Not allowed to use shared folders yet'));
    return { p, box, mode, row };
  });
  const list = h('div.sh-people',
    rows.length ? h('ul.sh-people-list', rows.map((r) => r.row)) : h('p.hint', 'There are no people yet.'),
    rows.some((r) => !r.p.smb) || !rows.length ? h('p.hint', 'Add people, or let them use shared folders, under ', link('/people', 'People'), '.') : null);
  const everyoneRow = h('div.sh-sub-choice', everyoneWrite);
  const everyoneBox = h('div.sh-choice',
    h('label.check', everyone, h('span.sh-check-text', h('strong', 'Everyone with an account on the NAS'), h('span.hint', 'Simplest for a family folder.'))),
    everyoneRow);
  const chosenBox = h('div.sh-choice',
    h('label.check', chosen, h('span.sh-check-text', h('strong', 'Only people I choose'), h('span.hint', 'Everyone else cannot see the files.'))),
    list);
  function sync() {
    everyoneRow.hidden = !everyone.checked;
    list.hidden = !chosen.checked;
    everyoneBox.classList.toggle('on', everyone.checked);
    chosenBox.classList.toggle('on', chosen.checked);
  }
  const el = h('fieldset.sh-access',
    h('legend', 'Who can use it'),
    cur.mode === 'custom' ? h('div.notice.warn', icon('triangle-alert'), h('div.notice-text', 'This folder\'s access was set up in TrueNAS. ', accessText(cur), ' Choosing here replaces it.')) : null,
    everyoneBox, chosenBox);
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
    el: h('div.field.sh-option',
      h('label.check', on,
        h('span.sh-check-text', h('strong', 'Limit how much space it can use'),
          h('span.hint', 'Stops one folder, or a Time Machine backup, from filling the whole pool.'))),
      row),
    value() {
      if (!on.checked) return 0;
      const n = Number(num.value);
      if (!(n > 0)) throw new Error('Enter a size limit, or untick the box.');
      return Math.round(n * Number(unit.value));
    },
  };
}

// A tick box with a bold title and a hint. (The icon argument is kept for
// older callers; DESIGN.md keeps options to words.)
export function optionCheck(input, _ico, title, hint) {
  return h('label.check.sh-option', input,
    h('span.sh-check-text', h('strong', title), hint ? h('span.hint', hint) : null));
}

// A plain one-colour icon for a file kind, in --muted.
const kinds = {
  folder: 'folder', image: 'file-image', photo: 'file-image', video: 'file-video', audio: 'file-music',
  document: 'file-text', text: 'file-text', archive: 'file-archive', link: 'link', file: 'file',
};
export function kindIcon(kind, big) {
  return h(`span.sh-icon${kind === 'folder' ? '.sh-icon-folder' : ''}${big ? '.sh-icon-big' : ''}`, { 'aria-hidden': 'true' }, icon(kinds[kind] || 'file'));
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

// One list row that is not a link: the kit's row parts straight in the <li>,
// so it has the same height, padding and hairlines as every other list row.
export function plainRow({ media, title, sub, side, cls } = {}) {
  return h('li' + (cls ? '.' + cls : ''),
    media ? h('span.list-media', typeof media === 'string' ? icon(media) : media) : null,
    h('span.list-text', h('span.list-title', title), sub ? h('span.list-sub.wrap', sub) : null),
    side ? h('span.list-side', side) : null);
}
