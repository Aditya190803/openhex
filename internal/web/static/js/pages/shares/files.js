// The file browser on a shared folder's page.
//   - list or picture grid, sorted by name, size or date, filtered by a search box
//   - one selected item; arrow keys move it, Enter opens, Space previews,
//     Backspace or Alt+Up goes to the parent folder, Shift+F10 opens the menu
//   - right-click (or the row's More button) for Open, Preview, Download, Copy path,
//     Copy network address and Properties
//   - Upload button and drag and drop, with progress in a corner panel
// TrueNAS's API cannot rename, move or delete files, so the browser offers
// none of that; a short note points to doing it from a computer.
import { h, mount, get, post, link, go, modal, toast, field, action, bytes, ago, empty, errorBox, icon, segmented, iconButton } from '../../ui.js';
import { enc, folderPath, kindIcon, copy, netAddress, nasPath, download, typeLabel, when } from './common.js';
import { openMenu, closeMenu } from './menu.js';
import { quickLook, properties, cannotNote } from './preview.js';
import { uploadFiles, droppedFiles } from './upload.js';

const viewKey = 'openhex.shares.view';
const sortKey = 'openhex.shares.sort';
const sorts = {
  'name-asc': 'Name, A to Z', 'name-desc': 'Name, Z to A',
  'date-desc': 'Newest first', 'date-asc': 'Oldest first',
  'size-desc': 'Largest first', 'size-asc': 'Smallest first',
};

function saved(key, ok, fallback) {
  try { const v = localStorage.getItem(key); return ok(v) ? v : fallback; } catch { return fallback; }
}
function save(key, v) {
  try { localStorage.setItem(key, v); } catch { /* private mode */ }
}

// Remembered between folder pages: where we came from (to select it after
// going up) and whether the browser had the keyboard focus.
const memory = { share: '', from: '', focus: false, select: '' };

export async function renderFiles(box, s, rel, { howTo } = {}) {
  let data;
  try {
    data = await get(`/api/shares/${enc(s.name)}/files?path=${enc(rel)}`);
  } catch (err) {
    mount(box, h('div.card-head', h('div.card-head-text', h('h2', 'Files'))),
      h('div.sh-files.sh-files-error', errorBox(err, () => renderFiles(box, s, rel, { howTo })),
        h('p.sh-back-top', link(folderPath(s.name), `Go to the top of ${s.name}`))));
    return;
  }

  let view = saved(viewKey, (v) => v === 'grid' || v === 'list', 'list');
  let sort = saved(sortKey, (v) => v in sorts, 'name-asc');
  let query = '';
  let shown = [];
  let sel = -1;
  const canRead = data.previews;
  // TrueNAS lets only a full administrator open, download or upload files;
  // writable is false for a read-only share, dataset or person.
  const full = data.full_admin !== false;
  const writable = data.writable !== false;
  const label = data.path ? data.crumbs[data.crumbs.length - 1].name : s.name;
  const here = () => box.isConnected;

  // Pick what to select on arrival: the folder we came up from, or a new upload.
  let want = '';
  if (memory.share === s.name && memory.from && memory.from.startsWith(data.path ? data.path + '/' : '')) {
    const rest = memory.from.slice(data.path ? data.path.length + 1 : 0);
    want = (data.path ? data.path + '/' : '') + rest.split('/')[0];
  }
  if (memory.select) { want = memory.select; memory.select = ''; }

  // ---- parts ----
  const fileInput = h('input.sh-file-input', { type: 'file', multiple: true, tabindex: '-1', 'aria-hidden': 'true',
    onchange: () => { const f = [...fileInput.files]; fileInput.value = ''; if (f.length) startUpload(f); } });
  const pickFiles = () => fileInput.click();
  const reload = () => { memory.share = s.name; memory.select = sel >= 0 && shown[sel] ? shown[sel].path : ''; return renderFiles(box, s, data.path, { howTo }); };

  const last = data.crumbs.length - 1;
  const crumbs = h('nav.sh-crumbs', { 'aria-label': 'Folder path' }, data.crumbs.map((c, i) => [
    i ? h('span.sh-crumb-sep', { 'aria-hidden': 'true' }, icon('chevron-right')) : null,
    i === last ? h('h2.sh-crumb-here', { 'aria-current': 'location' }, c.name)
      : crumbLink(link(folderPath(s.name, c.path), c.name))]));
  const up = data.parent !== null && data.parent !== undefined
    ? iconButton('arrow-up', 'Up to the folder above', () => goUp(), { cls: 'sh-up-btn' })
    : h('span.sh-root-ico', { 'aria-hidden': 'true' }, icon('folder-open'));
  if (up.tagName === 'BUTTON') up.title = 'Up to the folder above (Backspace)';

  const uploadBtn = data.uploads !== false
    ? h('button.primary.sh-upload-btn', { type: 'button', title: 'Upload files (or drop them onto the list)', onclick: pickFiles }, icon('upload'), h('span', 'Upload'))
    : null;
  const refreshBtn = iconButton('refresh-cw', 'Refresh the list', action(reload), { cls: 'sh-refresh' });
  refreshBtn.title = 'Refresh the list';

  const search = h('input.sh-search-input', { type: 'search', placeholder: `Search in ${label}`, 'aria-label': `Search in ${label}`, autocomplete: 'off', spellcheck: 'false',
    oninput: () => { query = search.value.trim().toLocaleLowerCase(); clearBtn.hidden = !search.value; refilter(); },
    onkeydown: (e) => {
      if (e.key === 'Escape' && search.value) { e.preventDefault(); e.stopPropagation(); search.value = ''; search.dispatchEvent(new Event('input')); }
      else if (e.key === 'ArrowDown' || e.key === 'Enter') { e.preventDefault(); if (shown.length) { select(sel < 0 ? 0 : sel); list.focus({ preventScroll: true }); } }
    } });
  const clearBtn = h('button.ghost.icon-btn.small.sh-search-clear', { type: 'button', hidden: true, title: 'Clear the search', 'aria-label': 'Clear the search',
    onclick: () => { search.value = ''; search.dispatchEvent(new Event('input')); search.focus(); } }, icon('x'));
  const sortSel = h('select.sh-sort', { 'aria-label': 'Sort by', hidden: view !== 'grid', onchange: () => setSort(sortSel.value) },
    Object.entries(sorts).map(([v, t]) => h('option', { value: v, selected: v === sort }, t)));
  const viewSwitch = segmented([{ id: 'list', label: 'List' }, { id: 'grid', label: 'Pictures' }], view, (v) => setView(v), { label: 'Show as' });
  viewSwitch.classList.add('sh-toggle');
  const has = data.entries.length > 0;
  // Quiet tools first, the main action (Upload) last, as in every page head.
  const actionsBar = h('div.sh-actions',
    has ? h('div.sh-search', icon('search'), search, clearBtn) : null,
    has ? sortSel : null,
    has ? viewSwitch : null,
    refreshBtn,
    writable ? h('button.sh-new-folder', { type: 'button', 'aria-label': 'New folder', onclick: action(() => newFolder(s, data.path, (name) => { memory.select = (data.path ? data.path + '/' : '') + name; renderFiles(box, s, data.path, { howTo }); })) }, icon('folder-plus'), h('span', 'New folder')) : null,
    uploadBtn);

  const list = h('div.sh-files', { tabindex: '0', role: 'region', 'aria-label': `Files in ${label}`,
    onkeydown: onKey, onfocus: () => { if (sel < 0 && shown.length && focusVisible(list)) select(0); },
    oncontextmenu: (e) => { if (e.target.closest('.sh-row, .sh-tile')) return; e.preventDefault(); folderMenu({ at: { x: e.clientX, y: e.clientY } }); } });
  const foot = h('div.card-foot.start.sh-foot');
  const drop = h('div.sh-drop', { hidden: true, 'aria-hidden': 'true' },
    h('div.sh-drop-inner', h('div.sh-drop-msg', h('strong', `Drop to upload to ${label}`), h('span.muted', 'Files only; folders cannot be uploaded here.'))));

  // ---- sorting and filtering ----
  function sorted() {
    const [by, dir] = sort.split('-');
    const name = (a, b) => a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: 'base' });
    const key = {
      name, size: (a, b) => (a.size - b.size) || name(a, b),
      date: (a, b) => ((a.modified ? Date.parse(a.modified) : 0) - (b.modified ? Date.parse(b.modified) : 0)) || name(a, b),
    }[by];
    const out = data.entries.filter((e) => !query || e.name.toLocaleLowerCase().includes(query));
    out.sort((a, b) => {
      if (a.folder !== b.folder) return a.folder ? -1 : 1;
      if (a.folder && by === 'size') return name(a, b); // folders have no size of their own
      const k = key(a, b);
      return dir === 'desc' ? -k : k;
    });
    return out;
  }
  function setSort(v) {
    sort = v;
    save(sortKey, v);
    sortSel.value = v;
    refilter();
  }
  function setView(v) {
    view = v;
    save(viewKey, v);
    for (const b of viewSwitch.children) b.setAttribute('aria-pressed', String(b.textContent === (v === 'grid' ? 'Pictures' : 'List')));
    sortSel.hidden = v !== 'grid';
    draw();
  }
  function refilter() {
    const keep = sel >= 0 && shown[sel] ? shown[sel].path : '';
    shown = sorted();
    sel = keep ? shown.findIndex((e) => e.path === keep) : -1;
    draw();
  }

  // ---- drawing ----
  function draw() {
    closeMenu();
    if (!data.entries.length) {
      list.replaceChildren(empty({ icon: 'folder-open', title: 'This folder is empty' },
        uploadBtn ? 'Drop files here or upload them. Files you put here from your computer or phone show up here too.'
          : 'Files you put here from your computer or phone show up here.',
        uploadBtn ? h('button', { type: 'button', onclick: pickFiles }, icon('upload'), 'Upload files') : null));
    } else if (!shown.length) {
      list.replaceChildren(empty({ icon: 'search', title: `Nothing called “${search.value.trim()}” here` },
        'Only this folder is searched, not the folders inside it.',
        h('button', { type: 'button', onclick: () => { search.value = ''; search.dispatchEvent(new Event('input')); search.focus(); } }, 'Clear the search')));
    } else {
      list.replaceChildren(view === 'grid' ? grid() : table());
    }
    list.classList.toggle('sh-files-grid', view === 'grid');
    drawFoot();
    mark();
  }

  function drawFoot() {
    const folders = data.entries.filter((e) => e.folder).length;
    const files = data.entries.length - folders;
    const parts = [folders ? `${folders} folder${folders === 1 ? '' : 's'}` : null, files ? `${files} file${files === 1 ? '' : 's'}` : null].filter(Boolean);
    const total = data.entries.reduce((a, e) => a + (e.folder ? 0 : e.size), 0);
    const counts = parts.length ? `${parts.join(' and ')}${files ? `, ${bytes(total)} in all` : ''}.` : 'Nothing here yet.';
    const notes = [];
    if (data.hidden) notes.push(`${data.hidden} hidden item${data.hidden === 1 ? ' is' : 's are'} not shown: system files and links that lead outside this folder.`);
    if (data.truncated) notes.push('This folder holds a lot of items; only the first 2000 are shown.');
    if (!full) notes.push('Only a full administrator can open or upload files here.');
    else if (!canRead) notes.push('Picture previews and downloads are not available with this TrueNAS connection. To open files, connect to the folder from your computer.');
    if (!writable && data.readonly_reason) notes.push(data.readonly_reason);
    mount(foot, h('div.sh-foot-text.grow',
      h('p.sh-counts', query ? `${shown.length} of ${data.entries.length} shown.` : counts),
      notes.length ? h('p.sh-foot-note', notes.join(' ')) : null),
    cannotNote(s, howTo));
  }

  function sortHead(by, text, cls = '') {
    const [cur, dir] = sort.split('-');
    const on = cur === by;
    const first = by === 'name' ? 'asc' : 'desc';
    const next = on ? (dir === 'asc' ? 'desc' : 'asc') : first;
    return h(`th${cls}`, { 'aria-sort': on ? (dir === 'asc' ? 'ascending' : 'descending') : 'none' },
      h('button.sh-th-btn' + (on ? '.sh-th-on' : ''), { type: 'button', title: `Sort by ${text.toLowerCase()}`, onclick: () => setSort(`${by}-${next}`) },
        text, h('span.sh-th-arrow', icon(on && dir === 'asc' ? 'arrow-up' : 'arrow-down'))));
  }

  function nameNode(e) {
    if (e.folder) {
      const a = link(folderPath(s.name, e.path), e.name);
      a.tabIndex = -1;
      a.addEventListener('click', () => leaving());
      return a;
    }
    if (e.preview || e.text) return h('button.link', { type: 'button', tabindex: '-1', onclick: (ev) => { ev.stopPropagation(); open(e); } }, e.name);
    return h('span', e.name);
  }

  function moreBtn(e) {
    return h('button.icon-btn.ghost.small.sh-more', { type: 'button', title: 'More', 'aria-label': `More for ${e.name}`, 'aria-haspopup': 'menu',
      onclick: (ev) => { ev.stopPropagation(); select(shown.indexOf(e)); itemMenu(e, { anchor: ev.currentTarget }); } }, icon('ellipsis'));
  }

  function table() {
    return h('table.table.sh-table',
      h('thead', h('tr', sortHead('name', 'Name'), h('th.sh-kind', 'Kind'), sortHead('size', 'Size', '.sh-num'), sortHead('date', 'Changed', '.sh-when'), h('th.sh-act', h('span.sr-only', 'Actions')))),
      h('tbody', shown.map((e, i) => h('tr.sh-row' + (e.folder ? '.sh-row-folder' : ''), {
        'aria-selected': 'false', dataset: { i: String(i) },
        onclick: (ev) => { if (ev.target.closest('a, button')) return; select(i); list.focus({ preventScroll: true }); },
        ondblclick: (ev) => { if (ev.target.closest('a, button')) return; open(e); },
        oncontextmenu: (ev) => { ev.preventDefault(); select(i); list.focus({ preventScroll: true }); itemMenu(e, { at: { x: ev.clientX, y: ev.clientY } }); },
      },
      h('td', h('span.sh-name', kindIcon(e.kind),
        h('span.sh-name-text', nameNode(e),
          h('span.sh-name-meta', [e.folder ? 'Folder' : bytes(e.size), e.modified ? `changed ${ago(e.modified)}` : null].filter(Boolean).join(', '))))),
      h('td.sh-kind', typeLabel(e)),
      h('td.sh-num', e.folder ? h('span.sh-dash', '–') : bytes(e.size)),
      h('td.sh-when', e.modified ? h('span', { title: when(e.modified) }, ago(e.modified)) : ''),
      h('td.sh-act', moreBtn(e))))));
  }

  function grid() {
    const queue = [];
    const tiles = shown.map((e, i) => {
      const thumb = h('span.sh-thumb', kindIcon(e.kind, true));
      if (e.preview && canRead) queue.push({ e, thumb });
      return h('div.sh-tile' + (e.folder ? '.sh-tile-folder' : ''), {
        'aria-selected': 'false', dataset: { i: String(i) },
        oncontextmenu: (ev) => { ev.preventDefault(); select(i); list.focus({ preventScroll: true }); itemMenu(e, { at: { x: ev.clientX, y: ev.clientY } }); },
      },
      h('button.sh-tile-main', { type: 'button', tabindex: '-1', title: e.name, onclick: () => { select(i); open(e); } },
        thumb,
        h('span.sh-tile-text', h('span.sh-tile-name', e.name), h('span.sh-tile-meta', e.folder ? 'Folder' : bytes(e.size)))),
      moreBtn(e));
    });
    setTimeout(() => loadThumbs(s, queue.slice(0, 60)), 0);
    return h('div.sh-grid', tiles);
  }

  // ---- selection ----
  function items() { return [...list.querySelectorAll('.sh-row, .sh-tile')]; }
  function mark() {
    for (const [i, el] of items().entries()) {
      el.classList.toggle('sh-sel', i === sel);
      if (el.tagName === 'TR') el.classList.toggle('selected', i === sel);
      el.setAttribute('aria-selected', String(i === sel));
    }
  }
  function select(i, scroll = true) {
    if (!shown.length) { sel = -1; return; }
    sel = Math.max(0, Math.min(i, shown.length - 1));
    mark();
    const el = items()[sel];
    if (el && scroll && el.scrollIntoView) el.scrollIntoView({ block: 'nearest' });
  }
  function columns() {
    const t = items();
    if (view !== 'grid' || t.length < 2) return 1;
    const top = t[0].offsetTop;
    let n = 0;
    while (n < t.length && t[n].offsetTop === top) n++;
    return Math.max(1, n);
  }

  // ---- actions ----
  function leaving() { memory.share = s.name; memory.from = ''; memory.focus = list.contains(document.activeElement) || memory.focus; }
  function goUp() {
    if (data.parent === null || data.parent === undefined) return;
    memory.share = s.name;
    memory.from = data.path;
    memory.focus = list.contains(document.activeElement);
    go(folderPath(s.name, data.parent));
  }
  function open(e) {
    if (e.folder) { leaving(); memory.focus = list.contains(document.activeElement); return go(folderPath(s.name, e.path)); }
    if (canRead && (e.preview || e.text)) return look(e);
    if (canRead && e.kind !== 'link') return action(() => download(s, e))();
    return look(e);
  }
  function look(e) {
    const files = shown.filter((x) => !x.folder);
    const start = files.indexOf(e);
    if (start < 0) return;
    quickLook(s, files, start, {
      canRead,
      onClose: (cur) => { const i = shown.indexOf(cur); if (i >= 0 && here()) { select(i); list.focus({ preventScroll: true }); } },
    });
  }
  function copyAddr(rel, which) {
    const a = netAddress(s, rel);
    const v = which === 'windows' ? a.windows : a.other;
    if (v) copy(v, null, which === 'windows' ? 'Windows address copied.' : 'Address copied.');
  }
  function itemMenu(e, where) {
    const a = netAddress(s, e.path);
    openMenu({
      ...where,
      restore: list,
      label: `Actions for ${e.name}`,
      heading: { title: e.name, sub: [typeLabel(e), e.folder ? null : bytes(e.size)].filter(Boolean).join(', ') },
      items: [
        e.folder || full ? { label: 'Open', icon: e.folder ? 'folder-open' : 'external-link', hint: 'Enter', run: () => open(e) } : null,
        !e.folder ? { label: 'Preview', icon: 'eye', hint: 'Space', run: () => look(e) } : null,
        !e.folder && canRead && e.kind !== 'link' ? { label: 'Download', icon: 'download', run: action(() => download(s, e)) } : null,
        '-',
        { label: 'Copy path', icon: 'copy', run: () => copy(nasPath(s, e.path), null, 'Path copied.') },
        a.windows ? { label: 'Copy Windows address', icon: 'monitor', run: () => copyAddr(e.path, 'windows') } : null,
        a.other ? { label: 'Copy Mac or Linux address', icon: 'laptop', run: () => copyAddr(e.path, 'other') } : null,
        '-',
        { label: 'Properties', icon: 'info', run: () => properties(s, e, { canRead, howTo }) },
      ],
      note: 'To rename, move or delete, use a computer through the shared folder.',
    });
  }
  function folderMenu(where) {
    const a = netAddress(s, data.path);
    openMenu({
      ...where,
      restore: list,
      label: `Actions for ${label}`,
      heading: { title: label, sub: 'This folder' },
      items: [
        uploadBtn ? { label: 'Upload files', icon: 'upload', run: pickFiles } : null,
        writable ? { label: 'New folder', icon: 'folder-plus', run: () => newFolder(s, data.path, (name) => { memory.select = (data.path ? data.path + '/' : '') + name; renderFiles(box, s, data.path, { howTo }); }) } : null,
        { label: 'Refresh', icon: 'refresh-cw', run: action(reload) },
        '-',
        { label: 'Copy path', icon: 'copy', run: () => copy(nasPath(s, data.path), null, 'Path copied.') },
        a.windows ? { label: 'Copy Windows address', icon: 'monitor', run: () => copyAddr(data.path, 'windows') } : null,
        a.other ? { label: 'Copy Mac or Linux address', icon: 'laptop', run: () => copyAddr(data.path, 'other') } : null,
      ],
    });
  }

  // ---- keyboard ----
  let typed = '';
  let typedAt = 0;
  function onKey(e) {
    if (e.target !== list && e.target.matches('input, select, textarea')) return;
    const onControl = e.target !== list && e.target.matches('button, a');
    const k = e.key;
    const cur = sel >= 0 ? shown[sel] : null;
    if ((k === 'Backspace' && !e.altKey) || (k === 'ArrowUp' && e.altKey)) { e.preventDefault(); goUp(); return; }
    if (k === 'ArrowDown' || k === 'ArrowUp' || ((k === 'ArrowLeft' || k === 'ArrowRight') && view === 'grid')) {
      e.preventDefault();
      const n = k === 'ArrowDown' || k === 'ArrowUp' ? columns() : 1;
      const d = k === 'ArrowDown' || k === 'ArrowRight' ? n : -n;
      select(sel < 0 ? 0 : sel + d);
      if (onControl) list.focus({ preventScroll: true });
      return;
    }
    if (k === 'Home' || k === 'End') { e.preventDefault(); select(k === 'Home' ? 0 : shown.length - 1); return; }
    if (k === 'Enter' && !onControl) { if (cur) { e.preventDefault(); open(cur); } return; }
    if (k === ' ' && !onControl) { e.preventDefault(); if (cur && !cur.folder) look(cur); else if (cur) open(cur); return; }
    if ((k === 'F10' && e.shiftKey) || k === 'ContextMenu') {
      e.preventDefault();
      const el = items()[sel];
      if (cur && el) itemMenu(cur, { anchor: el.querySelector('.sh-more') || el });
      else folderMenu({ anchor: list });
      return;
    }
    if (k === 'Escape' && sel >= 0) { sel = -1; mark(); return; }
    if ((k === 'Delete' || k === 'F2') && cur) {
      e.preventDefault();
      toast(`${k === 'F2' ? 'Renaming' : 'Deleting'} files is not possible from the browser. Open ${s.name} from a computer to do it.`, 'info');
      return;
    }
    if (k === '/' && !onControl) { e.preventDefault(); search.focus(); return; }
    if (k.length === 1 && !e.ctrlKey && !e.metaKey && !e.altKey && k !== ' ' && !onControl) {
      // Type the start of a name to jump to it.
      const now = Date.now();
      typed = now - typedAt > 800 ? k.toLocaleLowerCase() : typed + k.toLocaleLowerCase();
      typedAt = now;
      const i = shown.findIndex((x) => x.name.toLocaleLowerCase().startsWith(typed));
      if (i >= 0) select(i);
    }
  }

  // ---- uploads ----
  function startUpload(files, folders = []) {
    return uploadFiles({ share: s.name, dir: data.path, label, existing: data.entries.map((e) => e.name), limit: data.upload_limit }, files, folders);
  }
  // A new render of the same box replaces the old listeners.
  if (box._shAbort) box._shAbort.abort();
  const ac = new window.AbortController();
  box._shAbort = ac;
  const opt = { signal: ac.signal };
  let depth = 0;
  const hasFiles = (e) => e.dataTransfer && [...(e.dataTransfer.types || [])].includes('Files');
  box.addEventListener('dragenter', (e) => { if (!hasFiles(e) || !uploadBtn) return; e.preventDefault(); depth++; drop.hidden = false; box.classList.add('sh-dragging'); }, opt);
  box.addEventListener('dragover', (e) => { if (!hasFiles(e) || !uploadBtn) return; e.preventDefault(); e.dataTransfer.dropEffect = 'copy'; }, opt);
  box.addEventListener('dragleave', (e) => { if (!hasFiles(e)) return; depth = Math.max(0, depth - 1); if (!depth) { drop.hidden = true; box.classList.remove('sh-dragging'); } }, opt);
  box.addEventListener('drop', (e) => {
    if (!hasFiles(e) || !uploadBtn) return;
    e.preventDefault();
    depth = 0;
    drop.hidden = true;
    box.classList.remove('sh-dragging');
    const { files, folders } = droppedFiles(e.dataTransfer);
    if (files.length || folders.length) startUpload(files, folders);
  }, opt);
  guardPageDrops();

  // Refresh when an upload into this folder finishes (a few at once wait for each other).
  let pending = null;
  const onUploaded = (ev) => {
    if (!here()) { ac.abort(); return; }
    const d = ev.detail || {};
    if (d.share !== s.name || d.dir !== data.path) return;
    if (d.name) memory.select = (data.path ? data.path + '/' : '') + d.name;
    clearTimeout(pending);
    pending = setTimeout(async () => {
      if (!here() || document.querySelector('dialog[open]')) return;
      memory.share = s.name;
      memory.focus = list.contains(document.activeElement);
      const keepQuery = search.value;
      await renderFiles(box, s, data.path, { howTo });
      const input = box.querySelector('.sh-search-input');
      if (keepQuery && input) { input.value = keepQuery; input.dispatchEvent(new Event('input')); }
    }, 250);
  };
  window.addEventListener('sh:uploaded', onUploaded, opt);

  shown = sorted();
  mount(box,
    h('div.card-head.sh-bar', h('div.sh-where', up, crumbs), actionsBar),
    list, foot,
    drop, fileInput);
  draw();
  if (want) { const i = shown.findIndex((e) => e.path === want); if (i >= 0) select(i, false); }
  if (memory.focus && memory.share === s.name) {
    list.focus({ preventScroll: true });
    if (sel < 0 && shown.length) select(0, false);
    const el = items()[sel];
    if (el && el.scrollIntoView) el.scrollIntoView({ block: 'nearest' });
  }
  memory.focus = false;
  memory.from = '';
}

function focusVisible(el) {
  try { return el.matches(':focus-visible'); } catch { return false; }
}

function crumbLink(a) { a.classList.add('sh-crumb'); return a; }

// Dropping a file anywhere else on the page must not open it in the tab.
let guarded = false;
function guardPageDrops() {
  if (guarded) return;
  guarded = true;
  const stop = (e) => {
    if (!document.querySelector('.sh-browser')) return;
    if (e.dataTransfer && [...(e.dataTransfer.types || [])].includes('Files') && !e.defaultPrevented) {
      e.preventDefault();
      if (e.type === 'dragover') e.dataTransfer.dropEffect = 'none';
    }
  };
  window.addEventListener('dragover', stop);
  window.addEventListener('drop', stop);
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
        if (thumb.isConnected) thumb.replaceChildren(h('img', { src: f.data, alt: '', loading: 'lazy' }));
      } catch { /* keep the icon */ }
    }
  };
  await Promise.all([worker(), worker(), worker()]);
}

function newFolder(s, at, done) {
  const name = h('input', { autocomplete: 'off', maxlength: '255', required: true });
  modal({ title: 'New folder', body: [field('Name', name)], actions: [
    { label: 'Create', primary: true, onclick: async () => {
      const n = name.value.trim();
      if (!n) { toast('Give the folder a name.', 'error'); return false; }
      await post(`/api/shares/${enc(s.name)}/files/folder`, { path: at, name: n });
      toast(`Folder ${n} created.`);
      done(n);
      return true;
    } },
  ] });
  name.addEventListener('keydown', (e) => { if (e.key === 'Enter') { e.preventDefault(); name.closest('dialog').querySelector('.actions button.primary').click(); } });
  name.focus();
}
