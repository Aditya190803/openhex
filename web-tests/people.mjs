// People UI test: renders every people page in jsdom against a running
// `openhex --demo`, then adds a person, changes them, makes a group and
// starts two-step sign-in. It changes the demo's state, so run it against a
// fresh demo server.
//
//   go run ./cmd/openhex --demo --listen 127.0.0.1:8103 &
//   node web-tests/people.mjs http://127.0.0.1:8103
//
// It imports only the people page, so it runs while other pages are being built.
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

const page = (await import(pathToFileURL(path.join(staticDir, 'js/pages/people.js')))).default;
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const meta = { demo: true, user: 'truenas_admin', version: 'test' };

function fail(msg) { console.error('✗ ' + msg); process.exit(1); }
function ok(msg) { console.log('✓ ' + msg); }

async function until(fn, what, ms = 10000) {
  for (let t = 0; t < ms; t += 50) {
    const v = fn();
    if (v) return v;
    await sleep(50);
  }
  return fail('timed out waiting for ' + what);
}

function button(root, text) {
  return [...root.querySelectorAll('button')].find((b) => b.textContent.trim() === text && !b.disabled);
}

function openDialog(text) {
  return until(() => [...document.querySelectorAll('dialog')].find((d) => d.open && d.textContent.includes(text)), `dialog "${text}"`);
}

function type(input, value) {
  input.value = value;
  input.dispatchEvent(new window.Event('input'));
}

function toastText() { const t = document.getElementById('toasts'); return t ? t.textContent : ''; }

async function render(target) {
  const el = document.createElement('main');
  document.body.replaceChildren(el);
  const parts = target.slice(page.path.length).split('/').filter(Boolean).map(decodeURIComponent);
  await page.render(el, { parts, meta, refresh: () => {} });
  await sleep(50);
  if (el.querySelector('.notice.bad')) fail(`${target}: error box: ${el.querySelector('.notice.bad').textContent}`);
  if (!el.querySelector('h1')) fail(`${target}: no heading`);
  return el;
}

// ---- every page renders ----
for (const p of ['/people', '/people/groups', '/people/me', '/people/person/jamie', '/people/person/truenas_admin', '/people/nothing']) {
  const el = await render(p);
  ok(`${p} renders (${el.querySelector('h1').textContent}; ${el.querySelectorAll('*').length} elements)`);
}

// ---- list ----
let el = await render('/people');
if (!el.textContent.includes('Main administrator') || !el.textContent.includes('Jamie Rivera')) fail('people list content');
if (el.querySelectorAll('.pp-person').length !== 2) fail('expected 2 people');
ok('list shows the administrator and Jamie');

// ---- add a person ----
button(el, 'Add a person').click();
let dlg = await openDialog('Add a person');
const [fullName, username] = ['full_name', 'username'].map((n) => dlg.querySelector(`input[name="${n}"]`));
type(fullName, 'Jamie Okafor');
if (username.value !== 'jamieo') fail('username suggestion should skip the taken "jamie": ' + username.value);
type(username, 'bad name');
if (!dlg.textContent.includes('no spaces')) fail('username not checked in the browser');
type(username, 'jamieo');
const pw = dlg.querySelector('input[name="password"]');
type(pw, 'abc');
if (!dlg.querySelector('.pp-strength').textContent.includes('Too short')) fail('strength hint');
button(dlg, 'Generate one').click();
if (pw.value.length < 20 || pw.type !== 'text' || dlg.querySelector('.pp-generated').hidden) fail('generated password not shown once');
if (!dlg.querySelector('.pp-strength').textContent.includes('Strong')) fail('generated password should be strong');
const generated = pw.value;
button(dlg, 'Add person').click();
await until(() => !dlg.open, 'add dialog to close');
await until(() => toastText().includes('can now sign in as jamieo'), 'added toast');
ok('add-a-person dialog suggests a username, generates a password and creates the account');

const signIn = await realFetch(new URL('/api/login', base), { method: 'POST', headers: { 'X-OpenHex': '1', 'Content-Type': 'application/json' }, body: JSON.stringify({ username: 'jamieo', password: generated }) });
if (!signIn.ok) fail('new person cannot sign in with the generated password');
ok('the new person can sign in with the generated password');

// ---- edit page ----
el = await render('/people/person/jamieo');
for (const t of ['Details', 'What they can do', 'Signing in', 'Advanced: SSH access', 'Remove this person']) {
  if (!el.textContent.includes(t)) fail('person page lacks ' + t);
}
button(el, 'Lock').click();
dlg = await openDialog('Lock jamieo?');
button(dlg, 'Lock account').click();
await until(() => toastText().includes('Account locked'), 'locked toast');
el = await render('/people/person/jamieo');
if (!button(el, 'Unlock')) fail('no Unlock button after locking');
ok('lock works from the person page');

el = await render('/people/person/truenas_admin');
const adminBox = el.querySelector('.pp-section input[type="checkbox"]');
if (!adminBox.disabled) fail('you should not be able to untick your own admin box');
if ([...el.querySelectorAll('button')].find((b) => b.textContent === 'Remove person' && !b.disabled)) fail('remove yourself should be disabled');
ok('own account: admin box and remove are disabled');

// ---- remove ----
el = await render('/people/person/jamieo');
button(el, 'Remove person').click();
dlg = await until(() => [...document.querySelectorAll('dialog')].find((d) => d.open && d.querySelector('input[aria-label="Type to confirm"]')), 'remove dialog');
dlg.querySelector('input[aria-label="Type to confirm"]').value = 'jamieo';
button(dlg, 'Remove person').click();
await until(() => toastText().includes('jamieo was removed'), 'removed toast');
ok('remove asks for the username and removes the person');

// ---- groups ----
el = await render('/people/groups');
if (!el.textContent.includes('family')) fail('family group missing');
button(el, 'New group').click();
dlg = await openDialog('New group');
type(dlg.querySelector('input[name="name"]'), 'kids');
dlg.querySelector('.pp-member input[value="jamie"]').checked = true;
button(dlg, 'Create group').click();
await until(() => toastText().includes('Group kids created'), 'group toast');
el = await render('/people/groups');
const kids = [...el.querySelectorAll('.pp-group')].find((g) => g.textContent.includes('kids'));
if (!kids || !kids.textContent.includes('Jamie Rivera')) fail('kids group with Jamie');
button(kids, 'Delete').click();
dlg = await until(() => [...document.querySelectorAll('dialog')].find((d) => d.open && d.querySelector('input[aria-label="Type to confirm"]')), 'delete group dialog');
dlg.querySelector('input[aria-label="Type to confirm"]').value = 'kids';
button(dlg, 'Delete group').click();
await until(() => toastText().includes('Group kids deleted'), 'group deleted toast');
ok('groups: create with members, then delete');

// ---- my account ----
el = await render('/people/me');
if (!el.textContent.includes('Change your password') || !el.textContent.includes('Two-step sign-in')) fail('my account content');
button(el, 'Set up two-step sign-in').click();
dlg = await openDialog('Set up two-step sign-in');
button(dlg, 'Continue').click();
await until(() => toastText().includes('Enter your current password'), 'password needed');
type(dlg.querySelector('input[name="current-password"]'), 'not-my-password');
button(dlg, 'Continue').click();
await until(() => toastText().includes('current password is not right'), 'wrong password message');
if (!dlg.open) fail('the dialog should stay open after a wrong password');
type(dlg.querySelector('input[name="current-password"]'), 'demo');
button(dlg, 'Continue').click();
dlg = await openDialog('Add OpenHex to your authenticator app');
const secret = dlg.querySelector('.pp-secret code').textContent;
if (!/^[A-Z2-7 ]{20,}$/.test(secret)) fail('secret not shown as text: ' + secret);
if (!dlg.querySelector('a[href^="otpauth://"]')) fail('no setup link');
type(dlg.querySelector('input[name="code"]'), '000000');
button(dlg, 'Check code and finish').click();
await until(() => toastText().includes('did not match'), 'wrong code message');
button(dlg, 'Cancel').click();
await until(() => toastText().includes('Setup was cancelled'), 'cancel message');
ok('two-step setup asks for the password, shows the key and link, rejects a wrong code and can be cancelled');

await sleep(200);
if (errors.length) { for (const e of errors) console.error(e); fail('errors were thrown'); }
process.exit(0);
