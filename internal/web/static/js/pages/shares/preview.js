// Quick look (Space) and Properties for files in a shared folder.
// Pictures show as pictures, text files as plain text (never as HTML), and
// anything else as a card with its details and a Download button. PDFs
// cannot be shown inside OpenHex: its security policy does not let the page
// embed documents, so they are downloaded instead.
import { h, get, modal, bytes, ago, icon, toast } from '../../ui.js';
import { enc, kindIcon, typeLabel, when, netAddress, nasPath, download, copy } from './common.js';

// The muted line about what the browser cannot do.
export function cannotNote(s, howTo) {
  return h('p.hint.sh-note.sh-cannot', icon('info'),
    h('span', 'To rename, move or delete files, open ', h('strong', s.name), ' from a computer. ',
      howTo ? h('button.link.sh-inline-link', { type: 'button', onclick: howTo }, 'How to connect') : null));
}

function noPreview(s, e, canRead) {
  const pdf = /\.pdf$/i.test(e.name);
  return h('div.sh-look-card',
    kindIcon(e.kind, true),
    h('strong.sh-look-name', e.name),
    h('span.muted', [typeLabel(e), e.folder ? null : bytes(e.size)].filter(Boolean).join(' · ')),
    h('p.hint', !canRead ? 'Open the folder from your computer to use this file.'
      : pdf ? 'PDFs cannot be shown inside OpenHex. Download it to open it on this device.'
        : e.kind === 'image' ? 'This picture is too big to show here. Download it to see it.'
          : 'There is no preview for this kind of file. Download it to open it on this device.'));
}

// list: the files to step through; start: index of the one to show first.
// canRead: whether files can be read (previews and downloads).
export function quickLook(s, list, start, { canRead, onShow, onClose } = {}) {
  let i = Math.max(0, start);
  const stage = h('div.sh-look-stage');
  const note = h('p.hint.sh-look-note');
  let dlg = null;
  let seq = 0;
  async function show() {
    const e = list[i];
    const mine = ++seq;
    if (dlg) dlg.el.querySelector('h2').textContent = e.name;
    if (onShow) onShow(e);
    note.textContent = [e.folder ? 'Folder' : bytes(e.size), e.modified ? `changed ${ago(e.modified)}` : null, list.length > 1 ? `${i + 1} of ${list.length}` : null].filter(Boolean).join(' · ');
    if (dl) dl.hidden = e.folder || !canRead;
    if (canRead && e.preview) {
      const img = h('img.sh-preview', { alt: e.name });
      stage.replaceChildren(h('div.sh-preview-box', h('span.sh-look-wait', 'Loading…'), img));
      try {
        const f = await get(`/api/shares/${enc(s.name)}/file?path=${enc(e.path)}`);
        if (mine === seq) { img.src = f.data; img.previousSibling.remove(); }
      } catch (err) { if (mine === seq) stage.replaceChildren(h('div.notice.warn', err.message)); }
    } else if (canRead && e.text) {
      const pre = h('pre.sh-text', 'Loading…');
      stage.replaceChildren(pre);
      try {
        const f = await get(`/api/shares/${enc(s.name)}/file?mode=text&path=${enc(e.path)}`);
        if (mine !== seq) return;
        pre.textContent = f.text || '(This file is empty.)';
        if (f.truncated) stage.append(h('p.hint.sh-look-cut', 'Only the start of this file is shown. Download it to see all of it.'));
      } catch (err) { if (mine === seq) stage.replaceChildren(noPreview(s, e, canRead), h('p.hint.sh-look-err', err.message)); }
    } else {
      stage.replaceChildren(noPreview(s, e, canRead));
    }
  }
  const step = (d) => { i = (i + d + list.length) % list.length; show(); };
  const actions = [{ label: 'Close', cancel: true }];
  if (list.length > 1) actions.push({ label: 'Previous', onclick: () => { step(-1); return false; } }, { label: 'Next', onclick: () => { step(1); return false; } });
  actions.push({ label: 'Download', primary: true, onclick: async () => { await download(s, list[i]); return false; } });
  dlg = modal({ title: list[i].name, wide: true, body: [stage, note], actions });
  dlg.el.classList.add('sh-look');
  const dl = [...dlg.el.querySelectorAll('.actions button')].find((b) => b.textContent === 'Download');
  dlg.el.addEventListener('keydown', (e) => {
    if (e.key === 'ArrowRight' && list.length > 1) { e.preventDefault(); step(1); }
    else if (e.key === 'ArrowLeft' && list.length > 1) { e.preventDefault(); step(-1); }
    else if (e.key === ' ' && !e.target.matches('input, textarea')) { e.preventDefault(); dlg.close(); }
  }, true);
  dlg.el.addEventListener('close', () => { if (onClose) onClose(list[i]); });
  show();
  return dlg;
}

// Properties of a file or folder.
export function properties(s, e, { canRead, howTo } = {}) {
  const net = netAddress(s, e.path);
  const where = nasPath(s, e.path);
  const parent = e.path.includes('/') ? e.path.slice(0, e.path.lastIndexOf('/')) : '';
  const copyRow = (label, value, what) => [h('dt', label), h('dd.sh-prop-copy', h('code', value),
    h('button.icon-btn.ghost.small', { type: 'button', title: `Copy ${label.toLowerCase()}`, 'aria-label': `Copy ${label.toLowerCase()}`, onclick: (ev) => copy(value, ev.currentTarget, what) }, icon('copy')))];
  const rows = [
    h('dt', 'Type'), h('dd', typeLabel(e)),
    e.folder ? null : [h('dt', 'Size'), h('dd', bytes(e.size), e.size >= 1000 ? h('span.muted', ` (${Number(e.size).toLocaleString()} bytes)`) : null)],
    e.modified ? [h('dt', 'Changed'), h('dd', when(e.modified), h('span.muted', ` · ${ago(e.modified)}`))] : null,
    h('dt', 'In'), h('dd', [s.name, ...(parent ? parent.split('/') : [])].join(' / ')),
    copyRow('Path on the NAS', where, 'Path copied.'),
    net.windows ? copyRow('Windows address', net.windows, 'Windows address copied.') : null,
    net.other ? copyRow('Mac and Linux address', net.other, 'Address copied.') : null,
  ];
  const actions = [{ label: 'Close', cancel: true }];
  if (!e.folder && canRead && e.kind !== 'link') actions.push({ label: 'Download', primary: true, onclick: async () => { await download(s, e); toast(`Downloading ${e.name}.`); return false; } });
  const dlg = modal({ title: 'Properties', body: [
    h('div.sh-props-head', kindIcon(e.kind, true), h('div.sh-props-name', h('strong', e.name), h('span.muted', typeLabel(e)))),
    h('dl.kv.sh-props', rows),
    cannotNote(s, howTo && (() => { dlg.close(); howTo(); })),
  ], actions });
  dlg.el.classList.add('sh-props-dialog');
  return dlg;
}
