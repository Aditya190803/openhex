// File browser UI flow test: uploads (button, drop, name clashes, refused
// names), the right-click and ⋯ menus, Properties, copying addresses, the
// keyboard (arrows, Enter, Space, Backspace, typing a name), sorting and the
// search box. Renders the shares pages in jsdom against a running
// `openhex --demo`; it creates a pool and uploads files, so run it against a
// fresh demo server.
//
//   go run ./cmd/openhex --demo --listen 127.0.0.1:8114 &
//   node web-tests/files.mjs http://127.0.0.1:8114
import { JSDOM, CookieJar } from 'jsdom';
import { pathToFileURL } from 'node:url';
import path from 'node:path';

const base = process.argv[2] || 'http://127.0.0.1:8099';
const staticDir = path.resolve(import.meta.dirname, '../internal/web/static');

const cookieJar = new CookieJar();
const dom = new JSDOM('<!doctype html><body></body>', { url: base + '/', pretendToBeVisual: true, cookieJar });
const { window } = dom;
for (const k of ['window', 'document', 'Node', 'HTMLElement', 'CustomEvent', 'Event', 'history', 'location', 'navigator', 'getComputedStyle', 'requestAnimationFrame', 'localStorage']) {
  Object.defineProperty(globalThis, k, { value: window[k] ?? window, configurable: true, writable: true });
}
window.HTMLDialogElement.prototype.showModal = function () { this.open = true; };
window.HTMLDialogElement.prototype.close = function () { this.open = false; this.dispatchEvent(new window.Event('close')); };
window.HTMLElement.prototype.scrollIntoView = function () {};
let copied = null;
document.execCommand = (cmd) => { if (cmd !== 'copy') return false; copied = document.querySelector('.sh-copy-box').value; return true; };

let cookie = '';
const realFetch = globalThis.fetch;
globalThis.fetch = async (url, opts = {}) => {
  const res = await realFetch(new URL(url, base), { ...opts, headers: { ...(opts.headers || {}), cookie } });
  const sc = res.headers.get('set-cookie');
  if (sc) {
    cookie = sc.split(';')[0];
    cookieJar.setCookieSync(sc, base); // uploads go through jsdom's XMLHttpRequest
  }
  return res;
};
window.fetch = globalThis.fetch;

const errors = [];
window.addEventListener('error', (e) => errors.push(e.error || e.message));
process.on('unhandledRejection', (e) => errors.push(e));

const api = async (method, p, body) => {
  const res = await fetch(p, { method, headers: { 'X-OpenHex': '1', 'Content-Type': 'application/json' }, body: body === undefined ? undefined : JSON.stringify(body) });
  const data = await res.json().catch(() => null);
  if (!res.ok) throw new Error(`${method} ${p}: ${res.status} ${JSON.stringify(data)}`);
  return data;
};
await api('POST', '/api/login', { username: 'truenas_admin', password: 'demo' });

const page = (await import(pathToFileURL(path.join(staticDir, 'js/pages/shares.js')))).default;
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const meta = { demo: true, user: 'truenas_admin', version: 'test' };

function fail(msg) { console.error('✗ ' + msg); for (const e of errors) console.error('   ', e && e.stack ? e.stack.split('\n').slice(0, 3).join('\n    ') : e); process.exit(1); }
function ok(msg) { console.log('✓ ' + msg); }

async function until(fn, what, ms = 15000) {
  for (let t = 0; t < ms; t += 50) {
    const v = fn();
    if (v) return v;
    await sleep(50);
  }
  return fail('timed out waiting for ' + what);
}

const button = (root, text) => [...root.querySelectorAll('button')].find((b) => b.textContent.trim() === text && !b.disabled);
const openDialog = (text) => [...document.querySelectorAll('dialog')].find((d) => d.open && d.textContent.includes(text));
const closeDialogs = () => { for (const d of document.querySelectorAll('dialog')) if (d.open) d.close(); };
const rows = (el) => [...el.querySelectorAll('.sh-table tbody tr')];
const rowNames = (el) => rows(el).map((r) => r.querySelector('.sh-name-text > :first-child').textContent);
const rowOf = (el, name) => rows(el).find((r) => r.querySelector('.sh-name-text > :first-child').textContent === name);
const selected = (el) => { const r = el.querySelector('.sh-row.sh-sel'); return r && r.querySelector('.sh-name-text > :first-child').textContent; };
const menuItems = () => [...document.querySelectorAll('.sh-menu .sh-menu-label')].map((s) => s.textContent);
const toastText = () => (document.querySelector('#toasts') || { textContent: '' }).textContent;

function key(target, k, extra = {}) {
  target.dispatchEvent(new window.KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true, ...extra }));
}

async function render(target) {
  const el = document.createElement('main');
  document.body.replaceChildren(el);
  history.pushState({}, '', target);
  const parts = target.slice('/shares'.length).split('/').filter(Boolean).map(decodeURIComponent);
  await page.render(el, { parts, meta, refresh: () => {} });
  await until(() => el.querySelector('.sh-files'), 'file browser');
  await sleep(100);
  if (el.querySelector('.notice.bad')) fail(`${target}: error box: ${el.querySelector('.notice.bad').textContent}`);
  if (errors.length) fail(`${target}: errors`);
  return el;
}

function dropFiles(el, files) {
  const browser = el.querySelector('.sh-browser');
  const dt = { types: ['Files'], files, dropEffect: 'none' };
  const ev = (type) => { const e = new window.Event(type, { bubbles: true, cancelable: true }); e.dataTransfer = dt; return e; };
  browser.dispatchEvent(ev('dragenter'));
  browser.dispatchEvent(ev('dragover'));
  const overlay = !el.querySelector('.sh-drop').hidden;
  browser.dispatchEvent(ev('drop'));
  return overlay;
}

const listing = async (dir = '') => (await api('GET', `/api/shares/Family/files?path=${encodeURIComponent(dir)}`)).entries;

// ---- a pool with the demo folders ----
const job = await api('POST', '/api/storage/pools', { name: 'tank', disks: ['sda', 'sdb'], layout: 'mirror' });
for (let i = 0; i < 100; i++) {
  const st = await api('GET', `/api/jobs/${job.job}`);
  if (st.done) { if (st.state !== 'SUCCESS') fail('pool create failed: ' + st.error); break; }
  await sleep(200);
}
await api('GET', '/api/shares');
ok('pool and demo folders ready');

// ---- uploads ----
let el = await render('/shares/Family/Documents');
if (!button(el, 'Upload')) fail('no Upload button');
if (button(el, 'Rename') || button(el, 'Delete') || button(el, 'Move')) fail('dead Rename/Move/Delete buttons are shown');
const hello = new window.File(['Hello <b>there</b>\nsecond line\n'], 'hello.txt', { type: 'text/plain' });
const pic = new window.File([new Uint8Array(5000)], 'scan 1.png', { type: 'image/png' });
const hidden = new window.File(['x'], '.secret', { type: 'text/plain' });
if (!dropFiles(el, [hello, pic, hidden])) fail('drop overlay did not show while dragging files');
if (!el.querySelector('.sh-drop').hidden) fail('drop overlay should hide after the drop');
const panel = await until(() => document.querySelector('.sh-up'), 'upload panel');
await until(() => panel.querySelectorAll('.sh-up-done').length === 2, 'two uploads done');
if (!panel.querySelector('.sh-up-error') || !panel.textContent.includes('start with a dot')) fail('a hidden name should be refused in the panel: ' + panel.textContent);
if (!panel.textContent.includes('2 uploaded, 1 not uploaded')) fail('panel title: ' + panel.querySelector('.sh-up-title').textContent);
let entries = await listing('Documents');
const up = entries.find((e) => e.name === 'hello.txt');
if (!up || up.size !== hello.size || !entries.some((e) => e.name === 'scan 1.png') || entries.some((e) => e.name === '.secret')) fail('uploaded files on the NAS: ' + JSON.stringify(entries.map((e) => e.name)));
const text = await api('GET', '/api/shares/Family/file?mode=text&path=' + encodeURIComponent('Documents/hello.txt'));
if (text.text !== 'Hello <b>there</b>\nsecond line\n') fail('uploaded contents: ' + JSON.stringify(text));
await until(() => rowOf(el, 'hello.txt'), 'list refreshed with the upload');
ok('drag and drop upload: two files saved, a hidden name refused, list refreshed');

// Same name again: Keep both renames it.
el = await render('/shares/Family/Documents');
dropFiles(el, [new window.File(['v2'], 'hello.txt')]);
let dlg = await until(() => openDialog('hello.txt is already here'), 'name clash question');
button(dlg, 'Keep both').click();
await until(() => [...document.querySelectorAll('.sh-up-item')].some((r) => r.textContent.includes('hello (2).txt') && r.classList.contains('sh-up-done')), 'hello (2).txt uploaded');
entries = await listing('Documents');
if (!entries.some((e) => e.name === 'hello (2).txt') || entries.find((e) => e.name === 'hello.txt').size !== hello.size) fail('keep both: ' + JSON.stringify(entries.map((e) => [e.name, e.size])));
// Replace writes over it.
dropFiles(el, [new window.File(['replaced'], 'hello.txt')]);
dlg = await until(() => openDialog('hello.txt is already here'), 'name clash question');
button(dlg, 'Replace').click();
for (let i = 0; i < 100 && (await listing('Documents')).find((e) => e.name === 'hello.txt').size !== 8; i++) await sleep(100);
if ((await listing('Documents')).find((e) => e.name === 'hello.txt').size !== 8) fail('replace did not write over the file');
ok('name clash: Keep both adds a number, Replace writes over');

// The Upload button opens the file picker.
let picked = false;
el.querySelector('.sh-file-input').click = () => { picked = true; };
button(el, 'Upload').click();
if (!picked) fail('Upload should open the file picker');
// The server refuses paths outside the shared folder.
const res = await fetch('/api/shares/Family/files/upload?path=..%2FMedia&name=x.txt', { method: 'POST', headers: { 'X-OpenHex': '1', 'Content-Type': 'application/octet-stream' }, body: 'x' });
if (res.status !== 403) fail('upload outside the shared folder: ' + res.status);
ok('Upload button opens the picker; uploads outside the folder are refused');
await until(() => !document.querySelector('.sh-up .sh-up-x'), 'uploads finished');
document.querySelector('.sh-up [aria-label="Close uploads"]').click();
await until(() => !document.querySelector('.sh-up'), 'panel closed');

// ---- context menu and ⋯ button ----
el = await render('/shares/Family');
const beach = rowOf(el, 'beach.jpg');
beach.dispatchEvent(new window.MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: 300, clientY: 200 }));
await until(() => document.querySelector('.sh-menu'), 'context menu');
if (selected(el) !== 'beach.jpg') fail('right-click should select the row');
const want = ['Open', 'Preview', 'Download', 'Copy path', 'Copy Windows address', 'Copy Mac or Linux address', 'Properties'];
if (menuItems().join(',') !== want.join(',')) fail('menu items: ' + menuItems());
if (!/rename, move or delete/i.test(document.querySelector('.sh-menu-note').textContent)) fail('menu should point to a computer for rename/move/delete');
key(document.querySelector('.sh-menu'), 'Escape');
if (document.querySelector('.sh-menu')) fail('Escape should close the menu');
rowOf(el, 'beach.jpg').querySelector('.sh-more').click();
await until(() => document.querySelector('.sh-menu'), '⋯ menu');
[...document.querySelectorAll('.sh-menu-item')].find((b) => b.textContent.includes('Copy Windows address')).click();
if (copied !== '\\\\TRUENAS\\Family\\beach.jpg') fail('Windows address copied: ' + copied);
rowOf(el, 'beach.jpg').querySelector('.sh-more').click();
[...document.querySelectorAll('.sh-menu-item')].find((b) => b.textContent.includes('Copy Mac or Linux address')).click();
if (copied !== 'smb://truenas.local/Family/beach.jpg') fail('smb address copied: ' + copied);
rowOf(el, 'beach.jpg').querySelector('.sh-more').click();
[...document.querySelectorAll('.sh-menu-item')].find((b) => b.textContent.includes('Copy path')).click();
if (copied !== '/mnt/tank/Family/beach.jpg') fail('path copied: ' + copied);
await sleep(30);
if (!toastText().includes('Path copied')) fail('copy toast: ' + toastText());
rowOf(el, 'beach.jpg').querySelector('.sh-more').click();
[...document.querySelectorAll('.sh-menu-item')].find((b) => b.textContent.includes('Properties')).click();
dlg = await until(() => openDialog('Properties'), 'properties');
for (const want of ['JPG picture', '3.4 MB', '/mnt/tank/Family/beach.jpg', '\\\\TRUENAS\\Family\\beach.jpg', 'Changed', 'rename, move or delete']) {
  if (!dlg.textContent.includes(want)) fail(`properties should show ${want}: ${dlg.textContent}`);
}
if (!button(dlg, 'Download')) fail('properties should offer Download');
closeDialogs();
// Right-click on the empty part of the list: folder actions.
el.querySelector('.sh-files').dispatchEvent(new window.MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: 10, clientY: 10 }));
if (!menuItems().includes('Upload files') || !menuItems().includes('New folder')) fail('folder menu: ' + menuItems());
key(document.querySelector('.sh-menu'), 'Escape');
ok('right-click and ⋯ menus, copy path and addresses, properties');

// ---- keyboard ----
el = await render('/shares/Family');
const list = el.querySelector('.sh-files');
list.focus(); // keyboard focus selects the first item, or the first arrow does
if (!selected(el)) key(list, 'ArrowDown');
if (selected(el) !== 'Documents') fail('the first item should be selected, got ' + selected(el));
key(list, 'ArrowDown');
if (selected(el) !== 'Photos') fail('ArrowDown moves down, got ' + selected(el));
key(list, 'End');
const names = rowNames(el);
if (selected(el) !== names[names.length - 1]) fail('End selects the last item');
key(list, 'ArrowUp');
if (selected(el) !== names[names.length - 2]) fail('ArrowUp moves up');
key(list, 'n');
if (selected(el) !== 'notes.txt') fail('typing a name selects it, got ' + selected(el));
key(list, ' ');
dlg = await until(() => openDialog('notes.txt'), 'quick look');
await until(() => dlg.querySelector('pre.sh-text') && dlg.querySelector('pre.sh-text').textContent.includes('Shopping list'), 'text preview');
if (dlg.querySelector('pre.sh-text').innerHTML.includes('<the')) fail('text must be shown as text');
key(dlg, 'ArrowRight');
await until(() => dlg.querySelector('h2').textContent === 'sunset.png', 'next file in quick look');
await until(() => dlg.querySelector('img.sh-preview') && dlg.querySelector('img.sh-preview').src.startsWith('data:image/png'), 'picture preview');
key(dlg, ' ');
if (dlg.open) fail('Space should close the quick look');
if (selected(el) !== 'sunset.png') fail('closing the quick look keeps the last file selected');
key(list, 'Home');
key(list, 'Enter');
if (location.pathname !== '/shares/Family/Documents') fail('Enter opens the folder, at ' + location.pathname);
el = await render('/shares/Family/Documents');
const list2 = el.querySelector('.sh-files');
list2.focus();
key(list2, 'Backspace');
if (location.pathname !== '/shares/Family') fail('Backspace goes up, at ' + location.pathname);
el = await render('/shares/Family');
if (selected(el) !== 'Documents') fail('going up selects the folder you came from, got ' + selected(el));
el = await render('/shares/Family/Photos/2024');
el.querySelector('.sh-files').focus();
key(el.querySelector('.sh-files'), 'ArrowUp', { altKey: true });
if (location.pathname !== '/shares/Family/Photos') fail('Alt+Up goes up, at ' + location.pathname);
ok('keyboard: arrows, Home/End, typing, Space quick look, Enter, Backspace and Alt+Up');

// ---- sorting and search ----
el = await render('/shares/Family');
const sizeHead = [...el.querySelectorAll('.sh-th-btn')].find((b) => b.textContent.includes('Size'));
sizeHead.click();
let n = rowNames(el);
if (n[0] !== 'Documents' || n[1] !== 'Photos' || n[2] !== 'holiday.mp4') fail('size sort (folders first, then largest): ' + n);
const sel = el.querySelector('select.sh-sort');
sel.value = 'name-desc';
sel.dispatchEvent(new window.Event('change'));
n = rowNames(el);
if (n[0] !== 'Photos' || n[2] !== 'sunset.png') fail('name Z to A: ' + n);
sel.value = 'name-asc';
sel.dispatchEvent(new window.Event('change'));
const search = el.querySelector('.sh-search-input');
search.value = 'BEACH';
search.dispatchEvent(new window.Event('input'));
if (rowNames(el).join(',') !== 'beach.jpg') fail('search: ' + rowNames(el));
if (!el.querySelector('.sh-counts').textContent.includes('1 of')) fail('search count: ' + el.querySelector('.sh-counts').textContent);
search.value = 'zzz';
search.dispatchEvent(new window.Event('input'));
if (!el.textContent.includes('Nothing called “zzz” here')) fail('no-match state');
button(el, 'Clear the search').click();
if (rowNames(el).length < 6) fail('clearing the search shows everything again');
ok('sort by size and name, search in the folder');

// ---- a share people may only read ----
el = await render('/shares/Media');
if (button(el, 'Upload') || button(el, 'New folder')) fail('a read-only share should offer no Upload or New folder');
if (!el.querySelector('.sh-foot-note') || !el.querySelector('.sh-foot-note').textContent.includes('only read')) fail('read-only note missing');
const roRes = await fetch('/api/shares/Media/files/folder', { method: 'POST', headers: { 'X-OpenHex': '1', 'Content-Type': 'application/json' }, body: JSON.stringify({ path: '', name: 'Nope' }) });
if (roRes.status !== 403) fail('new folder in a read-only share: ' + roRes.status);
ok('read-only share: no Upload or New folder, a plain note, writes refused');

if (errors.length) fail('errors during the run');
process.exit(0);
