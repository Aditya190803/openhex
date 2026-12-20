// Shared folders UI flow test: renders the shares pages in jsdom against a
// running `openhex --demo`. It creates a pool and changes the demo's state,
// so run it against a fresh demo server.
//
//   go run ./cmd/openhex --demo --listen 127.0.0.1:8102 &
//   node web-tests/shares.mjs http://127.0.0.1:8102
import { JSDOM } from 'jsdom';
import { pathToFileURL } from 'node:url';
import path from 'node:path';

const base = process.argv[2] || 'http://127.0.0.1:8099';
const staticDir = path.resolve(import.meta.dirname, '../internal/web/static');

const dom = new JSDOM('<!doctype html><body></body>', { url: base + '/', pretendToBeVisual: true });
const { window } = dom;
for (const k of ['window', 'document', 'Node', 'HTMLElement', 'CustomEvent', 'Event', 'history', 'location', 'navigator', 'getComputedStyle', 'requestAnimationFrame', 'localStorage']) {
  Object.defineProperty(globalThis, k, { value: window[k] ?? window, configurable: true, writable: true });
}
window.HTMLDialogElement.prototype.showModal = function () { this.open = true; };
window.HTMLDialogElement.prototype.close = function () { this.open = false; this.dispatchEvent(new window.Event('close')); };

let cookie = '';
const realFetch = globalThis.fetch;
globalThis.fetch = async (url, opts = {}) => {
  const res = await realFetch(new URL(url, base), { ...opts, headers: { ...(opts.headers || {}), cookie } });
  const sc = res.headers.get('set-cookie');
  if (sc) cookie = sc.split(';')[0];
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
  for (let t = 0; t < ms; t += 100) {
    const v = fn();
    if (v) return v;
    await sleep(100);
  }
  return fail('timed out waiting for ' + what);
}

function button(root, text) {
  return [...root.querySelectorAll('button')].find((b) => b.textContent.trim() === text && !b.disabled);
}

function openDialog(text) {
  return [...document.querySelectorAll('dialog')].find((d) => d.open && d.textContent.includes(text));
}

async function render(target) {
  const el = document.createElement('main');
  document.body.replaceChildren(el);
  const parts = target.slice('/shares'.length).split('/').filter(Boolean).map(decodeURIComponent);
  await page.render(el, { parts, meta, refresh: () => {} });
  await sleep(200);
  if (el.querySelector('.notice.bad')) fail(`${target}: error box: ${el.querySelector('.notice.bad').textContent}`);
  if (errors.length) fail(`${target}: errors`);
  return el;
}

// ---- no storage ----
let el = await render('/shares');
if (!el.textContent.includes('No storage yet') || !el.querySelector('a[href="/setup"]')) fail('without a pool the page should point to /setup');
ok('no storage: points to setup');

// ---- make a pool through the storage API ----
const job = await api('POST', '/api/storage/pools', { name: 'tank', disks: ['sda', 'sdb'], layout: 'mirror' });
for (let i = 0; i < 100; i++) {
  const st = await api('GET', `/api/jobs/${job.job}`);
  if (st.done) { if (st.state !== 'SUCCESS') fail('pool create failed: ' + st.error); break; }
  await sleep(200);
}
ok('pool created');

// ---- list ----
el = await render('/shares');
const cards = el.querySelectorAll('.sh-share');
if (cards.length !== 2 || !el.textContent.includes('Family') || !el.textContent.includes('Media')) fail('demo shares should be listed');
if (!el.textContent.includes('File sharing is turned off')) fail('stopped SMB service should be pointed out');
if (!el.textContent.includes('can only read files')) fail('Media access text');
ok('list shows folders, space and access');

button(el, 'Turn on').click();
await until(() => document.querySelector('#toasts') && document.querySelector('#toasts').textContent.includes('File sharing is on'), 'service toast');
ok('turn on file sharing');

// ---- create ----
el = await render('/shares');
button(el, 'New shared folder').click();
let dlg = await until(() => openDialog('New shared folder'), 'create dialog');
const nameIn = dlg.querySelector('input[name="name"]');
nameIn.value = 'bad/name';
nameIn.dispatchEvent(new window.Event('input'));
if (!dlg.querySelector('.error').textContent.includes('letters')) fail('name not checked in the browser');
nameIn.value = 'Photos';
nameIn.dispatchEvent(new window.Event('input'));
dlg.querySelector('input[name="description"]').value = 'Pictures';
const radios = dlg.querySelectorAll('fieldset input[type="radio"]');
radios[1].checked = true;
radios[1].dispatchEvent(new window.Event('change'));
const person = [...dlg.querySelectorAll('.sh-person input[type="checkbox"]')].find((b) => !b.disabled);
if (person) { person.checked = true; } else { radios[0].checked = true; radios[0].dispatchEvent(new window.Event('change')); }
dlg.querySelector('.sh-access + .field input[type="checkbox"]').checked = true;
dlg.querySelector('.sh-limit input').value = '50';
button(dlg, 'Create').click();
await until(() => document.querySelector('#toasts') && document.querySelector('#toasts').textContent.includes('Photos is ready'), 'created toast');
const created = (await api('GET', '/api/shares')).shares.find((s) => s.name === 'Photos');
if (!created || created.limit !== 50e9 || created.description !== 'Pictures') fail('created share: ' + JSON.stringify(created));
ok(`create dialog made Photos (${created.access.mode}, 50 GB limit)`);

// ---- folder page and files ----
el = await render('/shares/Family');
if (!el.querySelector('h1').textContent.includes('Family')) fail('folder page heading');
await until(() => el.querySelector('.sh-table'), 'file list');
const names = [...el.querySelectorAll('.sh-table tbody tr')].map((r) => r.querySelector('td').textContent.trim());
if (!names.some((n) => n.includes('Photos')) || !names.some((n) => n.includes('beach.jpg'))) fail('files: ' + names);
if (names.some((n) => n.includes('Link to system') || n.includes('.DS_Store'))) fail('hidden items shown');
if (el.textContent.includes('Picture previews and downloads are not available')) fail('previews should be available now');
ok('file list: ' + names.join(', '));

const how = el.querySelector('details.sh-how');
if (!how.querySelector('code') || !how.textContent.includes('\\\\TRUENAS\\Family') && !how.textContent.includes('smb://truenas.local/Family')) fail('connect help: ' + how.textContent);
const tabs = [...how.querySelectorAll('.sh-tab')].map((b) => b.textContent);
if (tabs.join(',') !== 'Windows,Mac,Linux,iPhone and iPad,Android') fail('connect tabs: ' + tabs);
how.querySelectorAll('.sh-tab')[1].click();
if (!how.textContent.includes('smb://truenas.local/Family')) fail('Mac tab');
ok('folder page shows how to connect');

button(el, 'Pictures').click();
if (!el.querySelector('.sh-grid .sh-tile')) fail('grid view');
button(el, 'List').click();
ok('list and picture grid views');

el = await render('/shares/Family/Photos/2024');
await until(() => el.querySelector('.sh-crumbs'), 'crumbs');
if (el.querySelectorAll('.sh-crumbs a').length !== 2 || !el.textContent.includes('snow.jpg')) fail('sub folder crumbs/files');
ok('sub folder with breadcrumbs');

button(el, 'New folder').click();
dlg = await until(() => openDialog('New folder'), 'new folder dialog');
dlg.querySelector('input').value = 'Ski trip';
button(dlg, 'Create').click();
await until(() => el.textContent.includes('Ski trip'), 'new folder listed');
ok('new folder created and listed');

// Escaping the folder is refused and shown plainly.
el = document.createElement('main');
document.body.replaceChildren(el);
await page.render(el, { parts: ['Family', '..', 'Media'], meta, refresh: () => {} });
await sleep(200);
if (!el.querySelector('.notice.bad') || !el.textContent.includes('outside this shared folder')) fail('path traversal should be refused');
ok('path outside the folder is refused');

// ---- edit and delete ----
el = await render('/shares/Photos');
button(el, 'Edit').click();
dlg = await until(() => openDialog('Edit Photos'), 'edit dialog');
dlg.querySelector('input[name="description"]').value = 'All our pictures';
button(dlg, 'Save').click();
await until(() => document.querySelector('#toasts')?.textContent.includes('Photos was saved'), 'saved toast');
ok('edit saved');

el = await render('/shares/Photos');
button(el, 'Delete folder and files').click();
const conf = await until(() => [...document.querySelectorAll('dialog')].find((d) => d.open && d.querySelector('input[aria-label="Type to confirm"]')), 'confirm');
conf.querySelector('input').value = 'Photos';
const cb = conf.querySelectorAll('.actions button');
cb[cb.length - 1].click();
for (let i = 0; i < 50 && (await api('GET', '/api/shares')).shares.some((s) => s.name === 'Photos'); i++) await sleep(100);
if ((await api('GET', '/api/shares')).shares.some((s) => s.name === 'Photos')) fail('Photos should be deleted');
ok('delete with typed confirmation');

// ---- advanced ----
el = await render('/shares');
const adv = el.querySelector('details.sh-advanced');
adv.open = true;
adv.dispatchEvent(new window.Event('toggle'));
await until(() => adv.querySelector('input'), 'advanced settings');
if (!adv.textContent.includes('Workgroup') || !adv.textContent.includes('/mnt/tank/Family')) fail('advanced section');
ok('advanced settings load');

if (errors.length) fail('errors during the run');
process.exit(0);
