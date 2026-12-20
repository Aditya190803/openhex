// Settings and storage flows added with the API review fixes, in jsdom
// against a running `openhex --demo`: older TrueNAS versions (boot
// environments), the settings backup for full administrators only and its
// restore dialog, the network bridge for virtual machines and the pool
// feature upgrade. It changes the demo's state, so run it against a fresh
// demo server.
//
//   go run ./cmd/openhex --demo --listen 127.0.0.1:8107 &
//   node web-tests/apifix.mjs http://127.0.0.1:8107
import { JSDOM } from 'jsdom';
import { pathToFileURL } from 'node:url';
import path from 'node:path';

const base = process.argv[2] || 'http://127.0.0.1:8099';
const staticDir = path.resolve(import.meta.dirname, '../internal/web/static');

const dom = new JSDOM('<!doctype html><body></body>', { url: base + '/', pretendToBeVisual: true });
const { window } = dom;
for (const k of ['window', 'document', 'Node', 'HTMLElement', 'CustomEvent', 'Event', 'history', 'location', 'navigator', 'getComputedStyle', 'requestAnimationFrame']) {
  Object.defineProperty(globalThis, k, { value: window[k] ?? window, configurable: true, writable: true });
}
window.HTMLDialogElement.prototype.showModal = function () { this.open = true; };
window.HTMLDialogElement.prototype.close = function () { this.open = false; this.dispatchEvent(new window.Event('close')); };

let cookie = '';
// stubs: path -> function returning a reply body, to show states the demo cannot reach.
const stubs = new Map();
const realFetch = globalThis.fetch;
globalThis.fetch = async (url, opts = {}) => {
  const u = new URL(url, base);
  const stub = stubs.get(`${(opts.method || 'GET').toUpperCase()} ${u.pathname}`);
  if (stub) {
    const real = await realFetch(u, { ...opts, headers: { ...(opts.headers || {}), cookie } });
    const body = stub(await real.json());
    return new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } });
  }
  const res = await realFetch(u, { ...opts, headers: { ...(opts.headers || {}), cookie } });
  const sc = res.headers.get('set-cookie');
  if (sc) cookie = sc.split(';')[0];
  return res;
};
window.fetch = globalThis.fetch;

const errors = [];
window.addEventListener('error', (e) => errors.push(e.error || e.message));
process.on('unhandledRejection', (e) => errors.push(e));

const api = async (method, p, body) => {
  const res = await fetch(p, { method, headers: { 'X-OpenHex': '1', 'Content-Type': 'application/json' }, body: body ? JSON.stringify(body) : undefined });
  const data = await res.json().catch(() => null);
  if (!res.ok) throw new Error(`${method} ${p}: ${res.status} ${JSON.stringify(data)}`);
  return data;
};
await api('POST', '/api/login', { username: 'truenas_admin', password: 'demo' });

const pages = {
  system: (await import(pathToFileURL(path.join(staticDir, 'js/pages/system.js')))).default,
  storage: (await import(pathToFileURL(path.join(staticDir, 'js/pages/storage.js')))).default,
};
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const meta = { demo: true, user: 'truenas_admin', version: 'test' };

function fail(msg) { console.error('✗ ' + msg); for (const e of errors) console.error('   ', e && e.stack ? e.stack.split('\n').slice(0, 3).join('\n    ') : e); process.exit(1); }
function ok(msg) { console.log('✓ ' + msg); }

async function until(fn, what, ms = 15000) {
  for (let t = 0; t < ms; t += 100) {
    const v = await fn();
    if (v) return v;
    await sleep(100);
  }
  return fail('timed out waiting for ' + what);
}

const text = (el) => el.textContent.replace(/\s+/g, ' ');
const button = (root, label) => [...root.querySelectorAll('button')].find((b) => b.textContent.trim() === label && !b.disabled);
const dialog = () => [...document.querySelectorAll('dialog')].filter((d) => d.open).pop();
const toasts = () => text(document.getElementById('toasts') || document.createElement('div'));
const card = (root, title) => [...root.querySelectorAll('.card')].find((c) => { const h2 = c.querySelector('h2, h3'); return h2 && h2.textContent.trim() === title; });

async function render(target) {
  document.body.replaceChildren();
  const el = document.createElement('main');
  document.body.append(el);
  history.pushState({}, '', target);
  const page = target.startsWith('/storage') ? pages.storage : pages.system;
  const parts = target.slice(page.path.length).split('/').filter(Boolean);
  errors.length = 0;
  await page.render(el, { parts, meta, refresh: () => {} });
  await sleep(150);
  if (el.querySelector('.notice.bad') && !target.startsWith('/system/backup')) fail(`${target}: error box: ${text(el.querySelector('.notice.bad'))}`);
  if (errors.length) fail(`${target}: errors`);
  return el;
}

async function confirmTyped(word, label) {
  const dlg = await until(() => dialog() && dialog().querySelector('input[aria-label="Type to confirm"]') && dialog(), 'type to confirm');
  dlg.querySelector('input[aria-label="Type to confirm"]').value = word;
  button(dlg, label).click();
  await until(() => !dialog(), 'confirm dialog to close');
}

// 1. Settings > Updates > Older TrueNAS versions.
let el = await render('/system/updates');
let older = card(el, 'Older TrueNAS versions');
if (!older) fail('updates page should list older TrueNAS versions');
for (const v of ['25.10.9', '25.10.1', '25.04.2.6', '24.10.2.4']) if (!text(older).includes(`TrueNAS ${v}`)) fail(`missing version ${v}`);
if (!text(older).includes('Running now') || !text(older).includes('Kept')) fail('the running version and kept ones should be marked');
const removes = [...older.querySelectorAll('button')].filter((b) => b.textContent.trim() === 'Remove');
if (removes.length !== 3) fail(`3 older versions can be removed, found ${removes.length} buttons`);
ok('Updates lists older TrueNAS versions, marks the running one, offers Remove for the rest');
older.querySelector('button[aria-label="Remove TrueNAS 25.10.1"]').click();
await confirmTyped('25.10.1', 'Remove version');
await until(async () => (await api('GET', '/api/system/update/versions')).versions.length === 3, 'version removed');
ok('removing an older version needs the version typed');

// 2. Settings backup: only full administrators; restore dialog with progress.
stubs.set('GET /api/system/config-backup', (r) => ({ ...r, full_admin: false }));
el = await render('/system/backup');
if (!text(el).includes('Only a full administrator can download the settings file') || button(el, 'Download settings file')) fail('a non-full admin should see why there is no download button');
if (!text(el).includes('Only a full administrator can restore the settings file')) fail('a non-full admin should see why there is no restore');
ok('settings backup explains that only a full administrator can download or restore');

stubs.set('GET /api/system/config-backup', (r) => ({ ...r, full_admin: true, restore_supported: true }));
el = await render('/system/backup');
const restoreCard = card(el, 'Restore a settings backup');
if (!restoreCard || !text(restoreCard).includes('Restarts the NAS')) fail('restore card should warn that the NAS restarts');
button(el, 'Restore from a file').click();
let dlg = await until(() => dialog() && dialog().querySelector('input[type="file"]') && dialog(), 'restore dialog');
if (!text(dlg).includes('The NAS restarts with the restored settings') || !text(dlg).includes('Type truenas to confirm')) fail('restore dialog should warn and ask for the NAS name');
button(dlg, 'Restore and restart').click();
await until(() => toasts().includes('Choose the settings file first'), 'no file error');
const fileInput = dlg.querySelector('input[type="file"]');
const file = new window.File(['SQLite format 3\0 demo settings'], 'truenas-settings.db', { type: 'application/octet-stream' });
Object.defineProperty(fileInput, 'files', { value: [file], configurable: true });
fileInput.dispatchEvent(new window.Event('change'));
dlg.querySelector('input[name="confirm"]').value = 'nas';
button(dlg, 'Restore and restart').click();
await until(() => toasts().includes('Type truenas exactly'), 'wrong name error');
// The upload goes to TrueNAS through OpenHex; here a real demo job stands in for config.upload.
const job = (await api('POST', '/api/storage/import/find', {})).job;
let sent = null;
globalThis.XMLHttpRequest = window.XMLHttpRequest = class {
  constructor() { this.upload = {}; this.headers = {}; }
  open(method, url) { this.url = url; }
  setRequestHeader(k, v) { this.headers[k] = v; }
  send(body) {
    sent = { url: this.url, body, headers: this.headers };
    setTimeout(() => { this.upload.onprogress && this.upload.onprogress({ lengthComputable: true, loaded: 1, total: 1 }); this.status = 200; this.responseText = JSON.stringify({ job }); this.onload(); }, 50);
  }
};
dlg.querySelector('input[name="confirm"]').value = 'truenas';
button(dlg, 'Restore and restart').click();
await until(() => dlg.querySelector('progress'), 'progress');
await until(() => text(dlg).includes('The NAS is restarting now'), 'restore to finish');
if (!sent || !sent.url.includes('/api/system/config-backup/restore?name=truenas-settings.db&confirm=truenas') || sent.headers['X-OpenHex'] !== '1' || sent.body !== file) fail(`restore should send the file raw: ${JSON.stringify(sent && sent.url)}`);
ok('restore dialog checks the file and the typed name, then shows progress until the restart');
dlg.close();
stubs.clear();

// 3. Settings > Network: let virtual machines reach the NAS.
el = await render('/system/network');
let vm = card(el, 'Virtual machines');
if (!vm || !text(vm).includes('Let virtual machines reach the NAS') || !text(vm).includes('eno1')) fail('network page should offer the bridge over eno1');
button(vm, 'Set up').click();
dlg = await until(() => dialog(), 'bridge dialog');
if (!text(dlg).includes('network restarts for a moment') || !text(dlg).includes('puts the old settings back') || !text(dlg).includes('different address')) fail('bridge dialog should warn about the restart, the undo and a new address');
button(dlg, 'Set up the bridge').click();
await until(() => text(document.body).includes('Testing the new network settings'), 'testing dialog');
await until(() => toasts().includes('the new settings stay'), 'the change to be kept', 20000);
const net = await api('GET', '/api/system/network');
if (net.vm_bridge.name !== 'br0' || net.pending) fail('bridge br0 should be kept');
el = await render('/system/network');
vm = card(el, 'Virtual machines');
if (!text(vm).includes('Virtual machines can reach the NAS') || !text(el).includes('Carries bridge br0')) fail('network page should show the bridge in use');
ok('network page sets up a bridge for virtual machines with test-and-keep');

// 4. Pool feature upgrade after a TrueNAS update.
let reply = await api('POST', '/api/storage/pools', { name: 'tank', layout: 'mirror', disks: ['sda', 'sdb'] });
await until(async () => (await api('GET', `/api/jobs/${reply.job}`)).done, 'pool create');
el = await render('/storage/pools/tank');
if (text(el).includes('newer storage features')) fail('a new pool needs no upgrade');
reply = await api('POST', '/api/system/update/install', { restart: true });
await until(async () => (await api('GET', `/api/jobs/${reply.job}`)).done, 'update install');
el = await render('/storage/pools/tank');
if (!text(el).includes('This pool can use newer storage features')) fail('after an update the pool page should offer new features');
button(el, 'Upgrade pool').click();
dlg = await until(() => dialog(), 'upgrade dialog');
if (!text(dlg).includes('one-way') || !text(dlg).includes('older TrueNAS versions can no longer open this pool')) fail('upgrade should say it is one-way');
await confirmTyped('tank', 'Upgrade pool');
await until(async () => !(await api('GET', '/api/storage/pools/tank')).upgrade.available, 'pool upgraded');
ok('pool page offers the feature upgrade after a TrueNAS update, with typed confirmation');

process.exit(0);
