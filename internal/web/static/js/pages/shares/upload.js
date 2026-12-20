// Uploading files into a shared folder: a queue (two files at a time) with a
// small panel in the corner showing each file's progress. Each file goes as
// the raw body of POST /api/shares/<name>/files/upload; OpenHex streams it on
// to TrueNAS. The panel stays while you move between folders.
import { h, icon, bytes, modal, confirmDialog } from '../../ui.js';
import { enc } from './common.js';

const parallel = 2;
const items = [];
let nextId = 0;
let panel = null;
let collapsed = false;

// What a file name may not be (the server checks the same).
export function fileNameProblem(n) {
  if (!n) return 'The file has no name.';
  if (n === '.' || n === '..') return 'That name cannot be used for a file.';
  if (/[/\\]/.test(n)) return 'A file name cannot contain / or \\.';
  // eslint-disable-next-line no-control-regex
  if (/[\u0000-\u001f\u007f]/.test(n)) return 'That file name contains characters that cannot be used.';
  if (n.startsWith('.')) return 'Names that start with a dot are hidden on the NAS. Rename the file first.';
  if (n.trim() !== n) return 'The name cannot start or end with a space.';
  if (new TextEncoder().encode(n).length > 255) return 'That file name is too long.';
  return '';
}

// "photo.jpg" -> "photo (2).jpg", skipping names that are taken.
function freeName(name, taken) {
  const dot = name.lastIndexOf('.');
  const stem = dot > 0 ? name.slice(0, dot) : name;
  const ext = dot > 0 ? name.slice(dot) : '';
  for (let i = 2; ; i++) {
    const n = `${stem} (${i})${ext}`;
    if (!taken.has(n)) return n;
  }
}

// Files from a drop: leaves out folders, which cannot be uploaded as one.
export function droppedFiles(dt) {
  const files = [];
  const folders = [];
  const list = dt.items ? [...dt.items] : [];
  if (list.length && list[0].webkitGetAsEntry) {
    for (const it of list) {
      if (it.kind !== 'file') continue;
      const entry = it.webkitGetAsEntry();
      const f = it.getAsFile();
      if (entry && entry.isDirectory) folders.push(entry.name);
      else if (f) files.push(f);
    }
  } else {
    files.push(...(dt.files || []));
  }
  return { files, folders };
}

// Add files to the queue. target: {share, dir, label, existing: [names], limit}.
// Asks what to do when names are already taken. Returns the number queued.
export async function uploadFiles(target, files, folders = []) {
  const taken = new Set(target.existing || []);
  const fresh = [];
  const bad = [];
  for (const name of folders) bad.push({ name, size: 0, error: 'Folders cannot be uploaded here. Upload the files inside it, or copy the folder from a computer.' });
  for (const file of files) {
    const problem = fileNameProblem(file.name);
    if (problem) bad.push({ name: file.name, size: file.size, error: problem });
    else if (target.limit && file.size > target.limit) bad.push({ name: file.name, size: file.size, error: `Too big to upload here (${bytes(target.limit)} at most). Copy it from a computer through the shared folder.` });
    else fresh.push({ file, name: file.name, replace: false });
  }
  // Names already in the folder, or twice in this batch.
  const seen = new Set();
  const clash = fresh.filter((f) => { const dup = taken.has(f.name) || seen.has(f.name); seen.add(f.name); return dup; });
  let skip = new Set();
  if (clash.length) {
    const choice = await askClash(target, clash);
    if (choice === 'skip') skip = new Set(clash);
    for (const f of clash) {
      if (choice === 'replace' && taken.has(f.name)) f.replace = true;
      else if (choice !== 'skip') {
        const all = new Set([...taken, ...fresh.map((x) => x.name)]);
        f.name = freeName(f.name, all);
      }
    }
  }
  const go = fresh.filter((f) => !skip.has(f));
  for (const b of bad) items.push({ id: ++nextId, ...target, name: b.name, size: b.size, state: 'error', error: b.error, loaded: 0, final: true });
  for (const f of go) items.push({ id: ++nextId, ...target, file: f.file, name: f.name, size: f.file.size, replace: f.replace, state: 'waiting', loaded: 0 });
  if (go.length || bad.length) {
    collapsed = false;
    draw();
    pump();
  }
  return go.length;
}

function askClash(target, clash) {
  return new Promise((resolve) => {
    let answer = 'skip';
    const shown = clash.slice(0, 4);
    const one = clash.length === 1;
    const dlg = modal({
      title: one ? `${clash[0].name} is already here` : `${clash.length} files are already here`,
      body: [
        h('p.sh-dialog-intro', one ? `${target.label} already has a file with this name.` : `${target.label} already has files with these names.`),
        one ? null : h('ul.sh-clash', shown.map((f) => h('li', icon('file'), h('span', f.name))),
          clash.length > shown.length ? h('li.muted', `and ${clash.length - shown.length} more`) : null),
        h('p.hint', 'Keep both adds a number to the new name, like “photo (2).jpg”. Replace writes over what is there; that cannot be undone.'),
      ],
      actions: [
        { label: 'Skip', cancel: true, onclick: () => { answer = 'skip'; } },
        { label: 'Replace', onclick: () => { answer = 'replace'; } },
        { label: 'Keep both', primary: true, onclick: () => { answer = 'both'; } },
      ],
    });
    dlg.el.addEventListener('close', () => resolve(answer));
  });
}

const active = (it) => it.state === 'waiting' || it.state === 'sending' || it.state === 'saving';

function pump() {
  const running = items.filter((it) => it.state === 'sending' || it.state === 'saving').length;
  const next = items.filter((it) => it.state === 'waiting').slice(0, Math.max(0, parallel - running));
  for (const it of next) send(it);
}

function send(it) {
  it.state = 'sending';
  it.loaded = 0;
  it.error = '';
  const url = `/api/shares/${enc(it.share)}/files/upload?path=${enc(it.dir)}&name=${enc(it.name)}${it.replace ? '&replace=1' : ''}`;
  const x = new window.XMLHttpRequest();
  it.xhr = x;
  x.open('POST', url);
  x.setRequestHeader('X-OpenHex', '1');
  x.setRequestHeader('Content-Type', 'application/octet-stream');
  x.upload.onprogress = (e) => {
    it.loaded = e.loaded;
    if (e.lengthComputable && e.loaded >= e.total) it.state = 'saving';
    drawItem(it);
  };
  x.upload.onload = () => { it.loaded = it.size; it.state = 'saving'; drawItem(it); };
  x.onload = () => {
    let data = null;
    try { data = JSON.parse(x.responseText); } catch { /* not JSON */ }
    if (x.status === 200) {
      it.state = 'done';
      it.loaded = it.size;
      window.dispatchEvent(new CustomEvent('sh:uploaded', { detail: { share: it.share, dir: it.dir, name: it.name } }));
      window.dispatchEvent(new CustomEvent('openhex:changed', { detail: { method: 'POST', path: url } }));
    } else {
      it.state = 'error';
      it.error = (data && data.error) || `The upload failed (${x.status}).`;
      if (x.status === 401) window.dispatchEvent(new CustomEvent('openhex:signed-out', { detail: it.error }));
      if (x.status === 400 || x.status === 409 || x.status === 413 || x.status === 507) it.final = true;
    }
    finish(it);
  };
  x.onerror = () => { it.state = 'error'; it.error = 'The connection to OpenHex broke off.'; finish(it); };
  x.onabort = () => {
    it.state = 'cancelled';
    finish(it);
    // A cut-off upload may have left part of the file; show the folder as it is now.
    if (it.loaded > 0) window.dispatchEvent(new CustomEvent('sh:uploaded', { detail: { share: it.share, dir: it.dir } }));
  };
  x.send(it.file);
  draw();
}

function finish(it) {
  it.xhr = null;
  draw();
  pump();
}

function cancel(it) {
  if (it.xhr) it.xhr.abort();
  else if (it.state === 'waiting') { it.state = 'cancelled'; draw(); }
}

function retry(it) {
  it.state = 'waiting';
  it.final = false;
  draw();
  pump();
}

async function closePanel() {
  if (items.some(active)) {
    const ok = await confirmDialog({ title: 'Stop the uploads?', text: 'Files that have not finished are not saved. Part of a file that was on its way may be left in the folder.', confirm: 'Stop uploads', danger: true });
    if (!ok) return;
    for (const it of items) if (active(it)) cancel(it);
  }
  items.length = 0;
  draw();
}

window.addEventListener('beforeunload', (e) => {
  if (items.some(active)) { e.preventDefault(); e.returnValue = ''; }
});

// ---- the panel ----

function title() {
  const n = items.length;
  const going = items.filter(active).length;
  const done = items.filter((it) => it.state === 'done').length;
  const failed = items.filter((it) => it.state === 'error').length;
  if (going) return n === 1 ? 'Uploading 1 file' : `Uploading files · ${done} of ${n} done`;
  if (failed && done) return `${done} uploaded, ${failed} not uploaded`;
  if (failed) return failed === 1 ? 'Not uploaded' : `${failed} files not uploaded`;
  if (done) return done === 1 ? '1 file uploaded' : `${done} files uploaded`;
  return 'Uploads stopped';
}

function statusText(it) {
  switch (it.state) {
    case 'waiting': return `Waiting · ${bytes(it.size)}`;
    case 'sending': return `${bytes(it.loaded)} of ${bytes(it.size)} · ${it.size ? Math.floor((it.loaded / it.size) * 100) : 100}%`;
    case 'saving': return 'Saving on the NAS…';
    case 'done': return `${bytes(it.size)} · in ${it.label}`;
    case 'cancelled': return it.loaded > 0 ? 'Cancelled. Part of the file may be left in the folder.' : 'Cancelled';
    default: return it.error;
  }
}

const stateIcon = { waiting: 'clock', sending: 'upload', saving: 'upload', done: 'circle-check', error: 'circle-x', cancelled: 'circle-x' };

function row(it) {
  const bar = h('div.meter.sh-up-meter', { role: 'presentation' }, h('span'));
  const r = h(`li.sh-up-item.sh-up-${it.state}`, { dataset: { id: String(it.id) } },
    h('span.sh-up-ico', icon(stateIcon[it.state] || 'file')),
    h('div.sh-up-text',
      h('span.sh-up-name', { title: it.name }, it.name),
      h('span.sh-up-status', statusText(it)),
      it.state === 'sending' || it.state === 'saving' ? bar : null),
    active(it) ? h('button.icon-btn.ghost.small.sh-up-x', { type: 'button', title: `Cancel ${it.name}`, 'aria-label': `Cancel ${it.name}`, onclick: () => cancel(it) }, icon('x'))
      : it.state === 'error' && !it.final && it.file ? h('button.small.ghost.sh-up-retry', { type: 'button', onclick: () => retry(it) }, icon('rotate-cw'), 'Try again') : null);
  bar.firstChild.style.width = `${it.state === 'saving' ? 100 : it.size ? (it.loaded / it.size) * 100 : 0}%`;
  return r;
}

function drawItem(it) {
  if (!panel) return;
  const old = panel.querySelector(`.sh-up-item[data-id="${it.id}"]`);
  if (old) old.replaceWith(row(it));
  panel.querySelector('.sh-up-title').textContent = title();
  overall();
}

function overall() {
  const bar = panel && panel.querySelector('.sh-up-total');
  if (!bar) return;
  const going = items.filter((it) => active(it) || it.state === 'done');
  const total = going.reduce((a, it) => a + it.size, 0);
  const sent = going.reduce((a, it) => a + (it.state === 'done' ? it.size : it.loaded), 0);
  bar.hidden = !items.some(active);
  bar.firstChild.style.width = `${total ? (sent / total) * 100 : 0}%`;
}

function draw() {
  if (!items.length) {
    if (panel) { panel.remove(); panel = null; }
    return;
  }
  if (!panel || !panel.isConnected) {
    panel = h('section.sh-up', { 'aria-label': 'Uploads', role: 'region' });
    document.body.append(panel);
  }
  panel.classList.toggle('sh-up-collapsed', collapsed);
  const toggle = h('button.icon-btn.ghost.small.sh-up-toggle', { type: 'button', title: collapsed ? 'Show uploads' : 'Hide the list', 'aria-label': collapsed ? 'Show uploads' : 'Hide the list', 'aria-expanded': String(!collapsed),
    onclick: () => { collapsed = !collapsed; draw(); } }, icon('chevron-down'));
  const close = h('button.icon-btn.ghost.small', { type: 'button', title: 'Close', 'aria-label': 'Close uploads', onclick: closePanel }, icon('x'));
  panel.replaceChildren(...[
    h('div.sh-up-head', h('span.sh-up-head-ico', icon('upload')), h('strong.sh-up-title', { 'aria-live': 'polite' }, title()), toggle, close),
    h('div.meter.sh-up-total', { role: 'presentation' }, h('span')),
    collapsed ? null : h('ul.sh-up-list', items.map(row))].filter(Boolean));
  overall();
}

// For tests and debugging.
export function uploadState() { return items.map(({ name, state, loaded, size, error }) => ({ name, state, loaded, size, error })); }
