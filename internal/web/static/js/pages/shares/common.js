// Small helpers shared by the shared-folder pages.
import { h, pill, bytes, meter, toast, link } from '../../ui.js';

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

// Space line with a meter when there is a size limit.
export function spaceBlock(s) {
  if (s.limit) {
    return h('div.sh-space', meter(s.used, s.limit), h('span.muted', `${bytes(s.used)} used of its ${bytes(s.limit)} limit`));
  }
  return h('div.sh-space', h('span.muted', `${bytes(s.used)} used · no size limit, ${bytes(s.free)} free on pool ${s.pool || '?'}`));
}

async function copy(text) {
  try {
    await navigator.clipboard.writeText(text);
    toast('Copied.');
  } catch {
    toast('Select the address and copy it by hand.', 'error');
  }
}

// How to connect from each kind of device, as tabs.
export function connectPanel(s) {
  const ways = s.connect || [];
  if (!ways.length) return null;
  const panel = h('div.sh-way', { role: 'tabpanel' });
  const tabs = h('div.sh-tabs', { role: 'tablist' });
  const show = (i) => {
    for (const [j, b] of [...tabs.children].entries()) b.setAttribute('aria-selected', String(i === j));
    const w = ways[i];
    panel.replaceChildren(
      h('ol.sh-steps', w.steps.map((st) => h('li', st))),
      h('div.sh-addresses', w.address.map((a, k) => h('div.sh-address',
        h('code', a), k > 0 ? h('span.hint', 'or') : null,
        h('button.small', { type: 'button', onclick: () => copy(a) }, 'Copy')))));
  };
  ways.forEach((w, i) => tabs.append(h('button.sh-tab', { type: 'button', role: 'tab', onclick: () => show(i) }, w.title)));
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
    const row = h('div.sh-person',
      h('label.check', box, h('span', h('strong', p.name), p.full_name && p.full_name !== p.name ? h('span.muted', ` ${p.full_name}`) : null)),
      p.smb ? mode : h('span.hint', 'Not allowed to use shared folders yet'));
    return { p, box, mode, row };
  });
  const list = h('div.sh-people', rows.length ? rows.map((r) => r.row) : h('p.hint', 'There are no people yet.'),
    rows.some((r) => !r.p.smb) || !rows.length ? h('p.hint', 'Add people, or let them use shared folders, under ', link('/people', 'People'), '.') : null);
  const everyoneRow = h('div.sh-indent', 'Everyone ', everyoneWrite);
  function sync() {
    everyoneRow.hidden = !everyone.checked;
    list.hidden = !chosen.checked;
  }
  const el = h('fieldset.sh-access',
    h('legend', 'Who can use it'),
    cur.mode === 'custom' ? h('div.notice.warn', 'This folder\'s access was set up in TrueNAS: ', accessText(cur), '. Choosing here replaces it.') : null,
    h('label.check', everyone, h('span', 'Everyone with an account on the NAS')),
    everyoneRow,
    h('label.check', chosen, h('span', 'Only people I choose')),
    list);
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
    el: h('div.field', h('label.check', on, h('span', 'Limit how much space it can use')), row,
      h('small.muted', 'Handy to stop one folder (or a Time Machine backup) filling the whole pool.')),
    value() {
      if (!on.checked) return 0;
      const n = Number(num.value);
      if (!(n > 0)) throw new Error('Enter a size limit, or untick the box.');
      return Math.round(n * Number(unit.value));
    },
  };
}

// An icon for a file kind.
const icons = { folder: '📁', image: '🖼️', photo: '📷', video: '🎬', audio: '🎵', document: '📄', text: '📝', archive: '🗜️', link: '🔗', file: '📄' };
export function kindIcon(kind) { return h('span.sh-icon', { 'aria-hidden': 'true' }, icons[kind] || icons.file); }
