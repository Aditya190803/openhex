// Encryption UI flow test: makes an encrypted pool with a passphrase in the
// setup wizard, locks it from the pool page, sees its shared folder locked,
// then unlocks it from the folder page with a wrong and then the right
// passphrase. Also makes a folder with a passphrase of its own.
// It changes the demo's state, so run it against a fresh demo server.
//
//   go run ./cmd/openhex --demo --listen 127.0.0.1:8175 &
//   node web-tests/encryption.mjs http://127.0.0.1:8175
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
// Downloads: remember them instead of navigating.
const downloads = [];
const realClick = window.HTMLAnchorElement.prototype.click;
window.HTMLAnchorElement.prototype.click = function () {
  if (this.hasAttribute('download')) { downloads.push({ name: this.getAttribute('download'), href: this.href }); return; }
  return realClick.call(this);
};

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

const pages = (await import(pathToFileURL(path.join(staticDir, 'js/pages/index.js')))).default;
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

const button = (root, text) => [...root.querySelectorAll('button')].find((b) => b.textContent.trim() === text && !b.disabled);
const anyButton = (root, text) => [...root.querySelectorAll('button')].find((b) => b.textContent.trim() === text);
const openDialog = (text) => [...document.querySelectorAll('dialog')].find((d) => d.open && d.textContent.includes(text));
const toasts = () => (document.querySelector('#toasts') || { textContent: '' }).textContent;
const type = (input, value) => { input.value = value; input.dispatchEvent(new window.Event('input')); };

async function render(target) {
  const page = pages.find((p) => p.path === target) || pages.find((p) => p.path !== '/' && target.startsWith(p.path + '/'));
  const el = document.createElement('main');
  document.body.replaceChildren(el);
  const parts = target.slice(page.path.length).split('/').filter(Boolean).map(decodeURIComponent);
  await page.render(el, { parts, meta, refresh: () => {} });
  await sleep(150);
  if (errors.length) fail(`${target}: errors`);
  return el;
}

// ---- 1. the wizard: an encrypted pool with a passphrase ----
let el = await render('/setup');
// Two disks each, so the second pool has disks left.
for (const b of [...el.querySelectorAll('input[name="disk"]')].slice(2)) { b.checked = false; b.dispatchEvent(new window.Event('change')); }
button(el, 'Next').click();
await until(() => el.querySelector('input[name="layout"]'), 'layout step');
button(el, 'Next').click();
const nameInput = await until(() => el.querySelector('input[name="name"]'), 'name step');
type(nameInput, 'vault');
const toggle = el.querySelector('input[name="encrypt"]');
if (!toggle || toggle.checked) fail('the wizard should offer "Encrypt this pool", off by default');
if (!el.querySelector('.enc-body').hidden) fail('encryption details should be hidden while it is off');
toggle.click();
if (el.querySelector('.enc-body').hidden) fail('ticking "Encrypt this pool" should show the choices');
if (!el.textContent.includes('the files are gone')) fail('the step should say the files are gone without the passphrase');
type(el.querySelector('input[name="enc_passphrase"]'), 'correct horse');
type(el.querySelector('input[name="enc_again"]'), 'correct hose');
button(el, 'Create pool').click();
await sleep(50);
if (!el.querySelector('.enc-error').textContent.includes('not the same')) fail('mismatched passphrases should be caught: ' + el.querySelector('.enc-error').textContent);
type(el.querySelector('input[name="enc_again"]'), 'correct horse');
button(el, 'Create pool').click();
let dlg = await until(() => openDialog('Keep your passphrase safe'), 'save passphrase dialog');
const go = anyButton(dlg, 'Continue');
if (!go.disabled) fail('Continue should wait for the tick');
dlg.querySelector('input[name="saved"]').click();
if (go.disabled) fail('Continue should be on after the tick');
go.click();
dlg = await until(() => [...document.querySelectorAll('dialog')].find((d) => d.open && d.querySelector('input[aria-label="Type to confirm"]')), 'erase dialog');
dlg.querySelector('input').value = 'vault';
[...dlg.querySelectorAll('.actions button')].pop().click();
await until(() => el.textContent.includes('is ready'), 'done step', 20000);
if (!el.textContent.includes('unlock it with your passphrase')) fail('done step should say how to unlock after a restart');
let roots = (await api('GET', '/api/storage/encryption')).roots;
if (!roots.some((r) => r.name === 'vault' && r.kind === 'passphrase' && !r.locked)) fail('vault should be encrypted with a passphrase: ' + JSON.stringify(roots));
ok('wizard: encrypted pool made with a passphrase, saved first');

// A key-file pool: the key must be downloaded before it is made.
el = await render('/setup');
for (const b of [...el.querySelectorAll('input[name="disk"]')].slice(2)) { b.checked = false; b.dispatchEvent(new window.Event('change')); }
button(el, 'Next').click();
await until(() => el.querySelector('input[name="layout"]'), 'layout step');
button(el, 'Next').click();
type(await until(() => el.querySelector('input[name="name"]'), 'name step'), 'safe');
el.querySelector('input[name="encrypt"]').click();
el.querySelector('input[name="enc_mode"][value="key"]').click();
el.querySelector('input[name="enc_mode"][value="key"]').dispatchEvent(new window.Event('change', { bubbles: true }));
if (!el.querySelector('.enc-pass').hidden) fail('key mode should hide the passphrase fields');
button(el, 'Create pool').click();
dlg = await until(() => openDialog('Save the key for safe'), 'save key dialog');
dlg.querySelector('input[name="saved"]').click();
if (!anyButton(dlg, 'Continue').disabled) fail('Continue should wait for the download');
button(dlg, 'Download key file').click();
if (!downloads.length || downloads[0].name !== 'safe-key.json') fail('the key file should download: ' + JSON.stringify(downloads));
const file = JSON.parse(decodeURIComponent(downloads[0].href.split(',').slice(1).join(',')));
if (!/^[0-9a-f]{64}$/.test(file.safe || '')) fail('key file should hold a 64-digit key: ' + JSON.stringify(file));
button(dlg, 'Continue').click();
dlg = await until(() => [...document.querySelectorAll('dialog')].find((d) => d.open && d.querySelector('input[aria-label="Type to confirm"]')), 'erase dialog');
dlg.querySelector('input').value = 'safe';
[...dlg.querySelectorAll('.actions button')].pop().click();
await until(() => el.textContent.includes('is ready'), 'done step', 20000);
const kf = await fetch('/api/storage/encryption/key?dataset=safe').then((r) => r.json());
if (kf.safe !== file.safe) fail('TrueNAS should hold the same key that was downloaded');
ok('wizard: key-file pool made only after the key was downloaded and ticked');

// ---- 2. lock the pool from its page ----
// The demo puts its Family folder on the first pool.
if (!(await api('GET', '/api/shares')).shares.some((x) => x.name === 'Family' && x.pool === 'vault')) {
  await api('POST', '/api/shares', { name: 'Family', pool: 'vault', access: { mode: 'everyone', write: true, people: [] }, description: '' });
}
el = await render('/storage/pools/vault');
const encCard = el.querySelector('.enc-card');
if (!encCard || !encCard.textContent.includes('Unlocked') || !encCard.textContent.includes('Change the passphrase')) fail('pool page should have an Encryption card');
button(encCard, 'Lock').click();
dlg = await until(() => openDialog('Lock vault?'), 'lock dialog');
if (!dlg.textContent.includes('Family')) fail('the lock warning should name the shared folder that stops: ' + dlg.textContent);
button(dlg, 'Lock').click();
await until(() => toasts().includes('vault is locked'), 'locked toast');
el = await render('/storage/pools/vault');
if (!el.querySelector('.notice') || !el.textContent.includes('vault is locked') || !button(el.querySelector('.notice'), 'Unlock')) fail('a locked pool should say so with Unlock');
ok('pool page: Lock warns about Family, then the page shows the pool locked with Unlock');

// ---- 3. the shared folder shows locked ----
el = await render('/shares');
const row = [...el.querySelectorAll('tr.sh-share')].find((r) => r.textContent.includes('Family'));
if (!row || !row.textContent.includes('Locked') || !button(row, 'Unlock')) fail('the Family row should be locked with Unlock');
el = await render('/shares/Family');
const lockNote = el.querySelector('.sh-locked');
if (!lockNote || el.textContent.includes('in TrueNAS.')) fail('the folder page should explain the lock without sending people to TrueNAS');
ok('shares: Family shows Locked with Unlock on the list and its page');

// ---- 4. unlock: wrong, then right passphrase ----
button(lockNote, 'Unlock').click();
dlg = await until(() => openDialog('Unlock vault'), 'unlock dialog');
if (!dlg.textContent.includes('uses the lock of pool vault')) fail('the dialog should say the folder uses the pool\'s lock');
if (!/brings back shared folders? [^.]*Family/.test(dlg.textContent)) fail('the dialog should say Family comes back: ' + dlg.textContent);
const pass = dlg.querySelector('input[name="passphrase"]');
type(pass, 'wrong horse');
button(dlg, 'Unlock').click();
await until(() => dlg.querySelector('.enc-error').textContent.includes('not right'), 'wrong passphrase message');
if (!dlg.open) fail('the dialog should stay open after a wrong passphrase');
type(pass, 'correct horse');
button(dlg, 'Unlock').click();
await until(() => !dlg.open, 'dialog closes after unlocking');
await until(() => toasts().includes('vault is unlocked') && /Family[^.]* (is|are) back/.test(toasts()), 'unlocked toast');
const share = (await api('GET', '/api/shares/Family')).share;
if (share.locked) fail('Family should be unlocked');
ok('unlock: a wrong passphrase is refused in plain words, the right one brings Family back');

// ---- 5. a folder with a passphrase of its own ----
el = await render('/shares');
button(el, 'New encrypted folder').click();
dlg = await until(() => openDialog('New encrypted folder'), 'encrypted folder dialog');
const poolSelect = dlg.querySelector('select[name="pool"]');
if (poolSelect) { poolSelect.value = 'vault'; poolSelect.dispatchEvent(new window.Event('change')); }
type(dlg.querySelector('input[name="name"]'), 'Diary');
dlg.querySelector('input[name="sh_lock"][value="own"]').click();
dlg.querySelector('input[name="sh_lock"][value="own"]').dispatchEvent(new window.Event('change'));
type(dlg.querySelector('input[name="passphrase"]'), 'another secret');
type(dlg.querySelector('input[name="again"]'), 'another secret');
button(dlg, 'Create').click();
const save = await until(() => openDialog('Keep your passphrase safe'), 'save dialog for the folder');
save.querySelector('input[name="saved"]').click();
button(save, 'Continue').click();
await until(() => toasts().includes('Diary is ready'), 'folder made');
roots = (await api('GET', '/api/storage/encryption')).roots;
if (!roots.some((r) => r.name === 'vault/Diary' && r.kind === 'passphrase')) fail('Diary should be its own encryption root: ' + JSON.stringify(roots.map((r) => r.name)));
el = await render('/shares/Diary');
if (!el.textContent.includes('Encrypted with its own passphrase') || !button(el, 'Lock')) fail('Diary\'s page should show its own lock');
ok('New encrypted folder: Diary gets a passphrase of its own');

await sleep(200);
if (errors.length) fail('errors were thrown');
process.exit(0);
