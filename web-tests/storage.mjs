// Storage UI flow test: walks the setup wizard in jsdom against a running
// `openhex --demo`, then opens the storage pages of the new pool.
// It changes the demo's state, so run it against a fresh demo server.
//
//   go run ./cmd/openhex --demo --listen 127.0.0.1:8101 &
//   node web-tests/storage.mjs http://127.0.0.1:8101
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

const login = await fetch('/api/login', { method: 'POST', headers: { 'X-OpenHex': '1', 'Content-Type': 'application/json' }, body: JSON.stringify({ username: 'truenas_admin', password: 'demo' }) });
if (!login.ok) { console.error('login failed', login.status); process.exit(1); }

const pages = (await import(pathToFileURL(path.join(staticDir, 'js/pages/index.js')))).default;
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const meta = { demo: true, user: 'truenas_admin', version: 'test' };

function fail(msg) { console.error('✗ ' + msg); process.exit(1); }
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

async function render(target) {
  const page = pages.find((p) => p.path === target) || pages.find((p) => p.path !== '/' && target.startsWith(p.path + '/'));
  const el = document.createElement('main');
  document.body.replaceChildren(el);
  const parts = target.slice(page.path.length).split('/').filter(Boolean);
  await page.render(el, { parts, meta, refresh: () => {} });
  if (el.querySelector('.notice.bad')) fail(`${target}: error box: ${el.querySelector('.notice.bad').textContent}`);
  return el;
}

// Answer the open confirm dialog, typing the word it asks for.
async function confirm(word) {
  const dlg = await until(() => [...document.querySelectorAll('dialog')].find((d) => d.open && d.querySelector('input[aria-label="Type to confirm"]')), 'confirm dialog');
  const input = dlg.querySelector('input');
  input.value = word;
  const buttons = dlg.querySelectorAll('.actions button');
  buttons[buttons.length - 1].click();
}

// ---- wizard ----
let el = await render('/setup');
const boxes = el.querySelectorAll('input[name="disk"]');
if (boxes.length !== 6 || [...boxes].some((b) => !b.checked)) fail(`wizard should preselect 6 free disks, got ${boxes.length}`);
if (!button(el, 'Use this') || !el.textContent.includes('Use all 6 disks together')) fail('step 1 should offer the suggested setup');
ok('step 1 suggests a setup, and lists and preselects the free disks');

button(el, 'Next').click();
await until(() => el.querySelector('input[name="layout"]'), 'layout step');
const layouts = [...el.querySelectorAll('input[name="layout"]')];
if (layouts.length < 2 || layouts[0].value !== 'raidz2' || !layouts[0].checked) fail('six disks should recommend raidz2: ' + layouts.map((l) => l.value));
if (!el.textContent.includes('Recommended')) fail('recommended option not marked');
ok(`step 2 offers ${layouts.map((l) => l.value).join(', ')}`);

button(el, 'Back').click();
// Untick three disks: layout advice changes to 3 disks.
[...el.querySelectorAll('input[name="disk"]')].slice(3).forEach((b) => { b.checked = false; b.dispatchEvent(new window.Event('change')); });
button(el, 'Next').click();
await until(() => el.querySelector('input[name="layout"]'), 'layout step again');
const three = [...el.querySelectorAll('input[name="layout"]')].map((l) => l.value);
if (three[0] !== 'raidz1') fail('three disks should recommend raidz1: ' + three);
ok('step 2 follows the disk choice (3 disks: ' + three.join(', ') + ')');

button(el, 'Next').click();
const nameInput = await until(() => el.querySelector('input[name="name"]'), 'name step');
if (nameInput.value !== 'storage') fail('suggested name should be storage, got ' + nameInput.value);
nameInput.value = 'bad name';
nameInput.dispatchEvent(new window.Event('input'));
if (!el.querySelector('.error').textContent.includes('no spaces')) fail('name not validated in the browser');
nameInput.value = 'tank';
nameInput.dispatchEvent(new window.Event('input'));
button(el, 'Create pool').click();
await confirm('tank');
await until(() => el.textContent.includes('is ready'), 'done step', 20000);
if (!el.querySelector('a[href="/shares"]') || !el.querySelector('a[href="/backup"]')) fail('done step should point to shares and backups');
ok('pool created, apps pool set, done step points to Shared folders and Backups');

// ---- storage pages ----
el = await render('/storage');
const tile = el.querySelector('button.st-tile');
if (!tile || !tile.textContent.includes('tank') || !tile.textContent.includes('nothing is lost')) fail('storage page should show the new pool and how safe it is');
if (el.querySelectorAll('.st-drive').length !== 7 || !el.textContent.includes('not in use') || !el.textContent.includes('Boot drive')) fail('storage page should show every disk, the free ones and the boot drive');
tile.click();
const panel = await until(() => [...document.querySelectorAll('dialog.side')].find((d) => d.open), 'pool panel');
if (!panel.textContent.includes('Apps live here')) fail('the panel should say apps live on this pool');
if (panel.querySelectorAll('.st-panel-disks a').length !== 3) fail('the panel should list 3 disks');
if (!panel.querySelector('a[href="/storage/pools/tank"]')) fail('the panel should lead to the full page');
button(panel, 'Check for errors').click();
await until(() => document.querySelector('#toasts') && document.querySelector('#toasts').textContent.includes('Checking tank for errors'), 'check started toast');
ok('storage page shows the pool, its panel, the free disks and the boot drive; Check for errors starts a check');

el = await render('/storage/pools/tank');
for (const text of ['Disk groups', 'Integrity check', 'Danger zone', 'Delete pool']) {
  if (!el.textContent.includes(text)) fail('pool page lacks ' + text);
}
button(el, 'Add space').click();
const growDlg = await until(() => [...document.querySelectorAll('dialog')].find((d) => d.open && d.textContent.includes('Add space to tank')), 'grow dialog');
if (!growDlg.textContent.includes('Add another disk group of 3 disks') || !growDlg.textContent.includes('Widen disk group')) fail('grow dialog options: ' + growDlg.textContent);
growDlg.close();
ok('pool page renders with grow options');

el = await render('/storage/disks');
if (!el.querySelector('table') || !el.textContent.includes('Needs attention')) fail('disks page should flag the warm disk');
el = await render('/storage/disks/sdf');
if (!el.textContent.includes('Running warm') || !el.textContent.includes('Wipe')) fail('warm unused disk detail');
el = await render('/storage/disks/sda');
if (!el.textContent.includes('Replace this disk')) fail('pool member should offer replacement');
ok('disk pages render with verdicts and actions');

await sleep(200);
if (errors.length) { for (const e of errors) console.error(e); fail('errors were thrown'); }
process.exit(0);
