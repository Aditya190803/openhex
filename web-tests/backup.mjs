// Backups UI flow test: renders the backup pages in jsdom against a running
// `openhex --demo`. It creates pools and changes the demo's state, so run it
// against a fresh demo server.
//
//   go run ./cmd/openhex --demo --listen 127.0.0.1:8105 &
//   node web-tests/backup.mjs http://127.0.0.1:8105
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

const page = (await import(pathToFileURL(path.join(staticDir, 'js/pages/backup.js')))).default;
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const meta = { demo: true, user: 'truenas_admin', version: 'test' };

function fail(msg) {
  console.error('✗ ' + msg);
  for (const e of errors) console.error('   ', e && e.stack ? e.stack.split('\n').slice(0, 3).join('\n    ') : e);
  const t = document.querySelector('#toasts');
  if (t) console.error('    toasts:', t.textContent);
  process.exit(1);
}
function ok(msg) { console.log('✓ ' + msg); }

async function until(fn, what, ms = 15000) {
  for (let t = 0; t < ms; t += 100) {
    const v = fn();
    if (v) return v;
    await sleep(100);
  }
  return fail('timed out waiting for ' + what);
}
const buttons = (root, text) => [...root.querySelectorAll('button')].filter((b) => b.textContent.trim() === text);
function button(root, text) {
  const b = buttons(root, text)[0];
  if (!b) fail(`no button "${text}"`);
  return b;
}
const dialog = () => [...document.querySelectorAll('dialog')].filter((d) => d.open).pop();
// Rarer actions on a row sit in its ⋯ menu: open it and pick one.
async function menuItem(root, text) {
  const more = root.querySelector('button[aria-haspopup="menu"]');
  if (!more) fail(`no ⋯ menu for "${text}"`);
  more.click();
  const item = await until(() => [...document.querySelectorAll('.menu .menu-item')].find((b) => b.textContent.trim() === text), `menu item "${text}"`);
  item.click();
}
const toastText = () => (document.querySelector('#toasts') || { textContent: '' }).textContent;
function set(root, sel, value) {
  const el = root.querySelector(sel);
  if (!el) fail('no field ' + sel);
  if (el.type === 'checkbox' || el.type === 'radio') el.checked = value; else el.value = value;
  el.dispatchEvent(new window.Event('change', { bubbles: true }));
  return el;
}

const el = document.createElement('main');
document.body.append(el);
async function render(p) {
  const parts = p.slice('/backup'.length).split('/').filter(Boolean).map(decodeURIComponent);
  errors.length = 0;
  await page.render(el, { parts, meta, refresh: () => render(p) });
  await sleep(150);
  if (errors.length) fail(`${p} threw`);
  if (el.querySelector('.notice.bad')) fail(`${p} shows an error: ${el.querySelector('.notice.bad').textContent}`);
}
async function finishJob() {
  await until(() => !document.querySelector('dialog[open] progress'), 'the job to finish', 20000);
  await sleep(300);
}

// ---- no pool ----
await render('/backup');
if (!el.querySelector('a[href="/setup"]')) fail('without a pool the page should point to /setup');
for (const p of ['/backup/undo', '/backup/buddy', '/backup/import', '/backup/host']) {
  await render(p);
  if (!el.querySelector('a[href="/setup"]')) fail(`${p} without a pool should point to /setup`);
}
ok('no pool: every page points to /setup');

// ---- pools and folders ----
for (const [name, disks, layout] of [['tank', ['sda', 'sdb'], 'mirror'], ['usb', ['sdc'], 'stripe']]) {
  const job = await api('POST', '/api/storage/pools', { name, disks, layout });
  for (;;) {
    const st = await api('GET', `/api/jobs/${job.job}`);
    if (st.done) { if (st.state !== 'SUCCESS') fail(`pool ${name}: ${st.error}`); break; }
    await sleep(200);
  }
}
for (const name of ['Photos', 'Documents']) await api('POST', '/api/shares', { name, pool: 'tank', access: { mode: 'everyone', write: true } });
ok('pools tank and usb, folders Photos and Documents');

// ---- undo points ----
await render('/backup/undo');
const photosCard = [...el.querySelectorAll('.bk-folder')].find((c) => c.textContent.includes('tank/Photos'));
if (!photosCard) fail('Photos is not listed');
set(photosCard, 'select', 'standard');
await until(() => toastText().includes('Saved'), 'protection saved');
const prot = (await api('GET', '/api/backup/folders')).folders.find((f) => f.id === 'tank/Photos').protection;
if (prot.preset !== 'standard') fail('preset not saved: ' + JSON.stringify(prot));
ok('undo points: Photos set to hourly + daily');

await render('/backup/undo/tank/Photos');
const before = el.querySelectorAll('tbody tr').length;
if (!before) fail('schedules should have made undo points');
button(el, 'Make an undo point now').click();
await until(() => toastText().includes('made'), 'undo point made');
await render('/backup/undo/tank/Photos');
if (el.querySelectorAll('tbody tr').length !== before + 1) fail('new undo point not listed');
ok(`undo points listed newest first (${before + 1})`);

button(el.querySelectorAll('tbody tr')[0], 'Look inside').click();
await until(() => dialog() && !dialog().textContent.includes('Loading'), 'browse dialog');
if (dialog().querySelector('.notice.bad')) fail('browse shows an error box');
ok('look inside: ' + dialog().querySelector('p').textContent.slice(0, 70));
dialog().close();

const rows = el.querySelectorAll('tbody tr');
await menuItem(rows[rows.length - 1], 'Restore as copy');
await until(dialog, 'restore dialog');
set(dialog(), 'input[name=name]', 'Photos back');
button(dialog(), 'Make the copy').click();
await until(() => toastText().includes('tank/Photos back'), 'copy made');
ok('restore as copy');

await render('/backup/undo/tank/Photos');
await menuItem(el.querySelectorAll('tbody tr')[1], 'Roll back');
await until(dialog, 'rollback dialog');
if (!dialog().textContent.includes('Every change since then is lost')) fail('rollback must explain what is lost');
button(dialog(), 'Roll back').click();
await sleep(200);
if (!dialog() || !toastText().includes('Type Photos')) fail('rollback must need the folder name typed');
set(dialog(), 'input', 'Photos');
button(dialog(), 'Roll back').click();
await until(() => toastText().includes('is back to'), 'rolled back');
ok('roll back needs the folder name and works');

await render('/backup/undo/tank/Photos');
const n = el.querySelectorAll('tbody tr').length;
await menuItem(el.querySelectorAll('tbody tr')[n - 1], 'Delete');
await until(dialog, 'delete dialog');
button(dialog(), 'Delete').click();
await until(() => toastText().includes('Delete that copy first'), 'the copy blocks deleting its undo point');
await menuItem(el.querySelectorAll('tbody tr')[n - 2], 'Delete');
await until(dialog, 'delete dialog');
button(dialog(), 'Delete').click();
await until(() => toastText().includes('deleted'), 'deleted');
ok('delete undo point');

// ---- buddy backup ----
await render('/backup/buddy');
button(el, 'Pair with a buddy').click();
await until(dialog, 'pair dialog');
set(dialog(), 'input[name=url]', 'nas2.local');
set(dialog(), 'input[name=name]', 'Sam');
set(dialog(), 'input[name=password]', 'wrong');
button(dialog(), 'Pair').click();
await until(() => toastText().includes('did not accept'), 'wrong password message');
if (dialog().querySelector('input[name=password]').value) fail('the password must be cleared from the form');
set(dialog(), 'input[name=password]', 'demo');
button(dialog(), 'Pair').click();
await until(() => toastText().includes('Paired with Sam'), 'paired');
ok('pairing: wrong password explained, password cleared, then paired');

await render('/backup/buddy');
button(el, 'New buddy backup').click();
await until(() => dialog() && dialog().querySelector('select[name=target_pool] option[value=tank]'), 'plan dialog with remote pools');
set(dialog(), 'select[name=target_pool]', 'tank');
set(dialog(), 'input[value="tank/Photos"]', true);
set(dialog(), 'input[value="tank/Documents"]', true);
set(dialog(), 'input[name=lock]', true);
const [p1, p2] = dialog().querySelectorAll('input[type=password]');
p1.value = 'correct horse battery'; p2.value = 'correct horse battery';
button(dialog(), 'Save and start tonight').click();
await until(() => toastText().includes('Daily undo points were turned on for tank/Documents'), 'plan saved');
await render('/backup/buddy');
const card = el.querySelector('.bk-plan');
if (!card || !card.textContent.includes('tank/openhex-backups/truenas') || !card.textContent.includes('passphrase')) fail('plan card: ' + (card && card.textContent));
button(card, 'Back up now').click();
await finishJob();
await until(() => toastText().includes('Backup finished'), 'backup finished');
await render('/backup/buddy');
if (!el.querySelector('.bk-plan .pill.ok')) fail('plan should be up to date after a run');
ok('buddy backup: made, locked, backed up now');

await menuItem(el.querySelector('.bk-plan'), 'Pause');
await until(() => toastText().includes('Paused'), 'paused');
await render('/backup/buddy');
await menuItem(el.querySelector('.bk-plan'), 'Resume');
await until(() => toastText().includes('Resumed'), 'resumed');
ok('pause and resume');

await render('/backup');
if (!el.textContent.includes('Your backup plans') || !el.querySelector('.bk-plan')) fail('overview should list the plan: ' + el.textContent.slice(0, 300));
ok('overview shows the plan');

// ---- local copy ----
await render('/backup/local');
button(el, 'New copy').click();
await until(dialog, 'local dialog');
set(dialog(), 'input[value="tank/Photos"]', true);
set(dialog(), 'select[name=target_pool]', 'usb');
button(dialog(), 'Save and start tonight').click();
await until(() => toastText().includes('Saved'), 'local plan saved');
await render('/backup/local');
button(el.querySelector('.bk-plan'), 'Back up now').click();
await finishJob();
ok('copy to another pool');

// ---- restore ----
await render('/backup/restore');
button(el, 'Get files back').click();
await until(() => dialog() && dialog().querySelector('input[name=remote]'), 'restore choices');
button(dialog(), 'Copy back').click();
await finishJob();
await until(() => [...document.querySelectorAll('dialog[open]')].some((d) => d.textContent.includes('Your files are back')), 'restore summary');
dialog().close();
ok('restore from buddy into a new folder');

// ---- be someone's buddy ----
await render('/backup/host');
button(el, 'Make room').click();
await until(() => toastText().includes('tank/openhex-backups'), 'receiving folder');
await render('/backup/host');
if (!el.textContent.includes('Done')) fail('step 1 should show done');
ok('be someone’s buddy: room made, SSH on');
if (!el.textContent.includes('runs storage commands here as an administrator')) fail('the buddy sign-in should say what it can do');
set(el, 'input[name=name]', 'Sam');
set(el, 'input[name=username]', 'sam_backup');
set(el, 'textarea[name=public_key]', 'ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIGq sam@laptop');
button(el, 'Make sign-in').click();
await until(() => toastText().includes('trust your buddy'), 'trust needed');
set(el, 'input[name=trusted]', true);
button(el, 'Make sign-in').click();
await until(() => toastText().includes('Made sam_backup'), 'buddy sign-in made');
await until(() => el.textContent.includes('Buddy sign-ins'), 'buddy sign-ins listed');
ok('be someone’s buddy: key sign-in needs the trust tick, then is made');

// ---- bring over ----
await render('/backup/import');
set(el, 'input[name=host]', '192.168.1.30');
set(el, 'input[name=module]', 'photos');
set(el, 'input[name=folder_name]', 'Old photos');
button(el, 'Start copying').click();
await finishJob();
await until(() => [...document.querySelectorAll('dialog[open]')].some((d) => d.textContent.includes('Files brought over')), 'import summary');
dialog().close();
await render('/backup/import');
if (!el.textContent.includes('tank/Old photos')) fail('import not listed');
ok('bring over from another NAS with rsync');

set(el, 'input[value=truenas]', true);
await until(() => el.querySelector('select[name=remote_dataset] option[value="tank/Family Photos"]'), 'remote folders');
set(el, 'select[name=remote_dataset]', 'tank/Media');
button(el, 'Start copying').click();
await finishJob();
ok('bring over from another TrueNAS');

await render('/backup/import');
set(el, 'input[value=usb]', true);
await until(() => el.textContent.includes('cannot copy files straight off'), 'usb explanation');
set(el, 'input[value=smb]', true);
if (!el.querySelector('a[href="/shares"]')) fail('smb should point to shares');
ok('USB and SMB explained');

for (const p of ['/backup', '/backup/undo', '/backup/buddy', '/backup/local', '/backup/restore', '/backup/host', '/backup/import']) await render(p);
ok('every page renders with data');
process.exit(0);
