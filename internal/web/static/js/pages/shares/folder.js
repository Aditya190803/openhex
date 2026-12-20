// /shares/<name>[/<sub>...]: one shared folder, its details and its files.
// The file browser is read-only apart from "New folder"; pictures get
// previews when OpenHex can read files from TrueNAS.
import { h, mount, get, post, link, go, modal, toast, field, action, bytes, ago, empty, errorBox, icon } from '../../ui.js';
import { enc, folderPath, sharePills, spaceBlock, whoLine, connectPanel, kindIcon, kindTone, copyButton } from './common.js';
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
      mount(el, backLink(), h('h1', 'Not found'), empty({ icon: 'folder', title: `There is no shared folder called ${name}` }, 'It may have been renamed or deleted.',
        link('/shares', h('span.button', icon('arrow-left'), 'Back to Shared folders'))));
      return;
    }
    throw err;
  }
  const s = info.share;
  const reload = () => renderFolder(el, ctx, s.name, rest);
  const afterEdit = (v) => { if (v && v.name && v.name !== s.name) go(folderPath(v.name)); else reload(); };
  const gone = () => go('/shares');

  const head = h('div.page-head.sh-head',
    h('div.sh-head-main',
      backLink(),
      h('div.sh-head-title',
        h('span.sh-folder-tile.sh-folder-big', icon(s.time_machine ? 'history' : 'folder')),
        h('div',
          h('div.row.sh-title-row', h('h1', s.name), sharePills(s)),
          h('p.muted', s.description || `On pool ${s.pool}`)))),
    h('div.actions',
      h('button', { type: 'button', onclick: action(() => connectDialog(s)) }, icon('monitor-smartphone'), 'How to connect'),
      h('button.primary', { type: 'button', onclick: action(() => editDialog(s, null, afterEdit)) }, icon('pencil'), 'Edit')));

  const nfsOn = s.nfs && s.nfs.enabled;
  const facts = h('div.sh-facts',
    h('section.card.sh-fact',
      factHead('hard-drive', 'accent', 'Space'),
      spaceBlock(s)),
    h('section.card.sh-fact',
      factHead('users', 'violet', 'Who can use it'),
      whoLine(s.access),
      s.readonly ? h('p.hint.sh-fact-note', icon('lock'), 'Read-only for everyone over the network.') : null),
    h('section.card.sh-fact',
      factHead('server', 'teal', 'On the NAS'),
      h('div.sh-path-chip', h('code', s.path), copyButton(s.path)),
      h('div.sh-fact-foot',
        h('span.sh-nfs-state', h('span.dot' + (nfsOn ? '.ok' : '')), nfsOn ? 'Linux computers can mount it (NFS)' : 'NFS is off for this folder'),
        h('button.small', { type: 'button', onclick: action(() => nfsDialog(s, reload)) }, icon('square-terminal'), 'Linux (NFS)'))));

  const files = h('section.card.sh-section.sh-browser');
  const danger = h('section.card.danger-zone.sh-danger',
    h('div.card-head', h('div.card-title', h('span.tone-tile.bad', icon('triangle-alert')), h('h2', 'Stop sharing or delete'))),
    h('div.sh-danger-row',
      h('div', h('strong', 'Stop sharing'), h('p.hint', `Computers and phones no longer see ${s.name}. The files stay on pool ${s.pool}, and you can share it again later.`)),
      h('button', { type: 'button', onclick: action(() => stopDialog(s, gone)) }, icon('unplug'), 'Stop sharing')),
    s.own_folder ? h('div.sh-danger-row',
      h('div', h('strong', 'Delete the folder'), h('p.hint', `Every file in ${s.name} (${bytes(s.used)}) and its snapshots are deleted for good.`)),
      h('button.danger', { type: 'button', onclick: action(() => deleteDialog(s, gone)) }, icon('trash-2'), 'Delete folder and files')) : null);
  mount(el, head, facts, files, danger);
  await renderFiles(files, s, rel);
}

function backLink() {
  const a = link('/shares', icon('arrow-left'), 'Shared folders');
  a.classList.add('back-link');
  return a;
}

function factHead(ico, tone, title) {
  return h('div.card-title.sh-fact-head', h('span.tone-tile.' + tone, icon(ico)), h('h2', title));
}

function connectDialog(s) {
  modal({ title: `Open ${s.name} from a device`, wide: true, body: [
    h('p.muted.sh-dialog-intro', 'Pick the kind of device, then follow the steps. Sign in with your NAS username and password.'),
    connectPanel(s)] });
}

async function renderFiles(box, s, rel) {
  let data;
  try {
    data = await get(`/api/shares/${enc(s.name)}/files?path=${enc(rel)}`);
  } catch (err) {
    mount(box, h('div.card-head', h('div.card-title', h('span.tone-tile', icon('folder-open')), h('h2', 'Files'))),
      errorBox(err, () => renderFiles(box, s, rel)),
      link(folderPath(s.name), 'Go to the top of the folder'));
    return;
  }
  let view = savedView();
  const content = h('div.sh-files');
  const listBtn = h('button.small', { type: 'button', 'aria-pressed': String(view === 'list'), onclick: () => setView('list') }, icon('layout-list'), 'List');
  const gridBtn = h('button.small', { type: 'button', 'aria-pressed': String(view === 'grid'), onclick: () => setView('grid') }, icon('grid-2x2'), 'Pictures');
  function setView(v) {
    view = v;
    saveView(v);
    listBtn.setAttribute('aria-pressed', String(v === 'list'));
    gridBtn.setAttribute('aria-pressed', String(v === 'grid'));
    draw();
  }
  const last = data.crumbs.length - 1;
  const crumbs = h('nav.sh-crumbs', { 'aria-label': 'Folder path' }, data.crumbs.map((c, i) => [
    i ? h('span.sh-crumb-sep', icon('chevron-right')) : null,
    i === last ? h('strong.sh-crumb-here', i === 0 ? icon('folder-open') : null, c.name)
      : crumbLink(link(folderPath(s.name, c.path), i === 0 ? icon('folder') : null, c.name))]));
  const tools = h('div.sh-tools',
    h('div.sh-toggle', { role: 'group', 'aria-label': 'Show as' }, listBtn, gridBtn),
    h('button.small', { type: 'button', onclick: action(() => newFolder(s, data.path, () => renderFiles(box, s, rel))) }, icon('folder-plus'), 'New folder'),
    h('button.small.ghost', { type: 'button', title: 'Refresh', onclick: action(() => renderFiles(box, s, rel)) }, icon('refresh-cw'), h('span.sh-tool-text', 'Refresh')));

  const folders = data.entries.filter((e) => e.folder).length;
  const filesN = data.entries.length - folders;
  const counts = h('p.sh-counts', [
    folders ? `${folders} folder${folders === 1 ? '' : 's'}` : null,
    filesN ? `${filesN} file${filesN === 1 ? '' : 's'}` : null,
  ].filter(Boolean).join(' · ') || 'Empty');

  const notes = [];
  if (!data.previews) notes.push(h('p.hint.sh-note', icon('info'), h('span', 'Picture previews and downloads are not available with this TrueNAS connection. To open files, connect to the folder from your computer.')));
  if (data.hidden) notes.push(h('p.hint.sh-note', icon('eye-off'), h('span', `${data.hidden} hidden item${data.hidden === 1 ? ' is' : 's are'} not shown (system files and links that lead outside this folder).`)));
  if (data.truncated) notes.push(h('p.hint.sh-note', icon('info'), h('span', 'This folder holds a lot of items; only the first 2000 are shown.')));

  const pictures = data.entries.filter((e) => e.preview);

  function draw() {
    if (!data.entries.length) {
      content.replaceChildren(empty({ icon: 'folder-open', title: 'This folder is empty' }, 'Files you put here from your computer or phone show up here.'));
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
      h('tbody', data.entries.map((e) => h('tr' + (e.folder ? '.sh-row-folder' : ''),
        h('td', h('span.sh-name', kindIcon(e.kind),
          h('span.sh-name-text',
            e.folder ? link(folderPath(s.name, e.path), e.name)
              : e.preview ? h('button.link', { type: 'button', onclick: () => open(e) }, e.name) : h('span', e.name),
            h('span.sh-name-meta', [e.folder ? 'Folder' : bytes(e.size), e.modified ? ago(e.modified) : null].filter(Boolean).join(' · '))))),
        h('td.sh-num', e.folder ? '' : bytes(e.size)),
        h('td.sh-when', e.modified ? ago(e.modified) : ''),
        h('td.sh-act', !e.folder && data.previews && e.kind !== 'link'
          ? h('button.small.ghost.sh-dl', { type: 'button', title: `Download ${e.name}`, onclick: action(() => download(s, e)) }, icon('download'), h('span.sh-dl-text', 'Download'))
          : e.folder ? h('span.sh-chev', icon('chevron-right')) : null)))));
  }

  function grid() {
    const queue = [];
    const tiles = data.entries.map((e) => {
      const thumb = h(`span.sh-thumb.sh-k-${kindTone(e.kind)}`, kindIcon(e.kind, true));
      if (e.preview) queue.push({ e, thumb });
      return h('button.sh-tile' + (e.folder ? '.sh-tile-folder' : ''), { type: 'button', title: e.name, onclick: action(async () => open(e)) },
        thumb,
        h('span.sh-tile-text', h('span.sh-tile-name', e.name), h('span.hint', e.folder ? 'Folder' : bytes(e.size))));
    });
    setTimeout(() => loadThumbs(s, queue.slice(0, 60)), 0);
    return h('div.sh-grid', tiles);
  }

  mount(box, h('div.sh-toolbar', h('div.sh-where', crumbs, counts), tools), notes, content);
  draw();
}

function crumbLink(a) { a.classList.add('sh-crumb'); return a; }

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
