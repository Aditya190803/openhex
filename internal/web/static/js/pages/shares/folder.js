// /shares/<name>[/<sub>...]: one shared folder, its details and its files.
// The file browser is read-only apart from "New folder"; pictures get
// previews when OpenHex can read files from TrueNAS.
import { h, mount, get, post, link, go, modal, toast, field, action, bytes, ago, empty, errorBox } from '../../ui.js';
import { enc, folderPath, accessText, sharePills, spaceBlock, connectPanel, kindIcon } from './common.js';
import { editDialog, stopDialog, deleteDialog, nfsDialog } from './dialogs.js';

const viewKey = 'openhex.shares.view';

function savedView() {
  try { return localStorage.getItem(viewKey) === 'grid' ? 'grid' : 'list'; } catch { return 'list'; }
}

function saveView(v) {
  try { localStorage.setItem(viewKey, v); } catch { /* private mode */ }
}

export async function renderFolder(el, ctx, name, rest) {
  const rel = rest.join('/');
  let info;
  try {
    info = await get(`/api/shares/${enc(name)}`);
  } catch (err) {
    if (err.status === 404) {
      mount(el, h('h1', 'Not found'), empty(`There is no shared folder called ${name}`, null, link('/shares', h('span.button', 'Back to Shared folders'))));
      return;
    }
    throw err;
  }
  const s = info.share;
  const reload = () => renderFolder(el, ctx, s.name, rest);
  const afterEdit = (v) => { if (v && v.name && v.name !== s.name) go(folderPath(v.name)); else reload(); };
  const gone = () => go('/shares');

  const head = h('div.page-head',
    h('div',
      h('p.sh-back', link('/shares', '← Shared folders')),
      h('div.row', h('h1', s.name), sharePills(s)),
      s.description ? h('p.muted', s.description) : null),
    h('div.actions',
      h('button', { type: 'button', onclick: action(() => connectDialog(s)) }, 'How to connect'),
      h('button', { type: 'button', onclick: action(() => editDialog(s, null, afterEdit)) }, 'Edit')));

  const facts = h('section.card.sh-section',
    spaceBlock(s),
    h('p.sh-who', h('strong', 'Who can use it: '), accessText(s.access)),
    h('p.hint', 'On the NAS: ', h('code', s.path)),
    h('div.row',
      h('button.small', { type: 'button', onclick: action(() => nfsDialog(s, reload)) }, 'Linux (NFS)'),
      h('button.small', { type: 'button', onclick: action(() => stopDialog(s, gone)) }, 'Stop sharing'),
      s.own_folder ? h('button.small.sh-danger-text', { type: 'button', onclick: action(() => deleteDialog(s, gone)) }, 'Delete folder and files') : null));

  const files = h('section.card.sh-section.sh-browser');
  mount(el, head, facts, files);
  await renderFiles(files, s, rel);
}

function connectDialog(s) {
  modal({ title: `Open ${s.name} from a device`, wide: true, body: [connectPanel(s)] });
}

async function renderFiles(box, s, rel) {
  let data;
  try {
    data = await get(`/api/shares/${enc(s.name)}/files?path=${enc(rel)}`);
  } catch (err) {
    mount(box, h('h2', 'Files'), errorBox(err, () => renderFiles(box, s, rel)), link(folderPath(s.name), 'Go to the top of the folder'));
    return;
  }
  let view = savedView();
  const content = h('div.sh-files');
  const listBtn = h('button.small', { type: 'button', 'aria-pressed': String(view === 'list'), onclick: () => setView('list') }, 'List');
  const gridBtn = h('button.small', { type: 'button', 'aria-pressed': String(view === 'grid'), onclick: () => setView('grid') }, 'Pictures');
  function setView(v) {
    view = v;
    saveView(v);
    listBtn.setAttribute('aria-pressed', String(v === 'list'));
    gridBtn.setAttribute('aria-pressed', String(v === 'grid'));
    draw();
  }
  const crumbs = h('nav.sh-crumbs', { 'aria-label': 'Folder path' }, data.crumbs.map((c, i) => [
    i ? h('span.muted', ' / ') : null,
    i === data.crumbs.length - 1 ? h('strong', c.name) : link(folderPath(s.name, c.path), c.name)]));
  const tools = h('div.row.sh-tools',
    h('div.sh-toggle', { role: 'group', 'aria-label': 'Show as' }, listBtn, gridBtn),
    h('button.small', { type: 'button', onclick: action(() => newFolder(s, data.path, () => renderFiles(box, s, rel))) }, 'New folder'),
    h('button.small', { type: 'button', onclick: action(() => renderFiles(box, s, rel)) }, 'Refresh'));

  const notes = [];
  if (!data.previews) notes.push(h('p.hint', 'Picture previews and downloads are not available with this TrueNAS connection. To open files, connect to the folder from your computer.'));
  if (data.hidden) notes.push(h('p.hint', `${data.hidden} hidden item${data.hidden === 1 ? ' is' : 's are'} not shown (system files and links that lead outside this folder).`));
  if (data.truncated) notes.push(h('p.hint', 'This folder holds a lot of items; only the first 2000 are shown.'));

  const pictures = data.entries.filter((e) => e.preview);

  function draw() {
    if (!data.entries.length) {
      content.replaceChildren(empty('This folder is empty', 'Files you put here from your computer or phone show up here.'));
      return;
    }
    content.replaceChildren(view === 'grid' ? grid() : table());
  }

  function open(e) {
    if (e.folder) return go(folderPath(s.name, e.path));
    if (e.preview) return preview(s, pictures, pictures.indexOf(e));
    if (data.previews) return download(s, e);
    return toast('Open the folder from your computer to use this file.');
  }

  function table() {
    return h('table.table.sh-table',
      h('thead', h('tr', h('th', 'Name'), h('th.sh-num', 'Size'), h('th.sh-when', 'Changed'), h('th', h('span.sr-only', 'Actions')))),
      h('tbody', data.entries.map((e) => h('tr',
        h('td', h('span.sh-name', kindIcon(e.kind),
          e.folder ? link(folderPath(s.name, e.path), e.name)
            : e.preview ? h('button.link', { type: 'button', onclick: () => open(e) }, e.name) : h('span', e.name))),
        h('td.sh-num', e.folder ? '' : bytes(e.size)),
        h('td.sh-when', e.modified ? ago(e.modified) : ''),
        h('td.sh-act', !e.folder && data.previews && e.kind !== 'link'
          ? h('button.small', { type: 'button', onclick: action(() => download(s, e)) }, 'Download') : null)))));
  }

  function grid() {
    const queue = [];
    const tiles = data.entries.map((e) => {
      const thumb = h('span.sh-thumb', kindIcon(e.kind));
      if (e.preview) queue.push({ e, thumb });
      return h('button.sh-tile', { type: 'button', title: e.name, onclick: action(async () => open(e)) },
        thumb, h('span.sh-tile-name', e.name), h('span.hint', e.folder ? 'Folder' : bytes(e.size)));
    });
    setTimeout(() => loadThumbs(s, queue.slice(0, 60)), 0);
    return h('div.sh-grid', tiles);
  }

  mount(box, h('div.row.spread', crumbs, tools), notes, content);
  draw();
}

// Load picture thumbnails a few at a time.
async function loadThumbs(s, queue) {
  let next = 0;
  const worker = async () => {
    while (next < queue.length) {
      const { e, thumb } = queue[next++];
      if (!thumb.isConnected) continue; // the view changed
      try {
        const f = await get(`/api/shares/${enc(s.name)}/file?path=${enc(e.path)}`);
        thumb.replaceChildren(h('img', { src: f.data, alt: '', loading: 'lazy' }));
      } catch { /* keep the icon */ }
    }
  };
  await Promise.all([worker(), worker(), worker()]);
}

function preview(s, pictures, start) {
  let i = start;
  const img = h('img.sh-preview', { alt: '' });
  const note = h('p.hint');
  let dlg = null;
  async function show() {
    const e = pictures[i];
    if (dlg) dlg.el.querySelector('h2').textContent = e.name;
    note.textContent = `${bytes(e.size)}${e.modified ? ', changed ' + ago(e.modified) : ''} · ${i + 1} of ${pictures.length}`;
    img.removeAttribute('src');
    try {
      const f = await get(`/api/shares/${enc(s.name)}/file?path=${enc(e.path)}`);
      if (pictures[i] === e) img.src = f.data;
    } catch (err) { note.textContent = err.message; }
  }
  const step = (d) => async () => { i = (i + d + pictures.length) % pictures.length; await show(); return false; };
  const actions = [{ label: 'Download', onclick: async () => { await download(s, pictures[i]); return false; } }];
  if (pictures.length > 1) actions.unshift({ label: 'Previous', onclick: step(-1) }, { label: 'Next', onclick: step(1) });
  dlg = modal({ title: pictures[i].name, wide: true, body: [h('div.sh-preview-box', img), note], actions });
  show();
}

async function download(s, e) {
  const f = await get(`/api/shares/${enc(s.name)}/file?mode=download&path=${enc(e.path)}`);
  const a = h('a.sr-only', { href: f.data, download: f.name || e.name });
  document.body.append(a);
  a.click();
  a.remove();
}

function newFolder(s, at, done) {
  const name = h('input', { autocomplete: 'off', maxlength: '255', required: true });
  modal({ title: 'New folder', body: [field('Name', name)], actions: [
    { label: 'Create', primary: true, onclick: async () => {
      const n = name.value.trim();
      if (!n) { toast('Give the folder a name.', 'error'); return false; }
      await post(`/api/shares/${enc(s.name)}/files/folder`, { path: at, name: n });
      toast(`Folder ${n} created.`);
      done();
      return true;
    } },
  ] });
  name.focus();
}
