// Sign-in and HTTPS checks: the session cookie, sign-out needing the
// X-OpenHex header, no folder listings, and the certificate fingerprint on
// Settings > About. Run it against a fresh `openhex --demo` (plain HTTP) or
// `openhex --demo --https` (with NODE_TLS_REJECT_UNAUTHORIZED=0 for the
// self-signed certificate).
//
//   go run ./cmd/openhex --demo --listen 127.0.0.1:8171 &
//   node web-tests/websec.mjs http://127.0.0.1:8171
import { JSDOM } from 'jsdom';
import { pathToFileURL } from 'node:url';
import path from 'node:path';

const base = process.argv[2] || 'http://127.0.0.1:8099';
const staticDir = path.resolve(import.meta.dirname, '../internal/web/static');
const https = base.startsWith('https:');

const dom = new JSDOM('<!doctype html><body></body>', { url: base + '/', pretendToBeVisual: true });
const { window } = dom;
for (const k of ['window', 'document', 'Node', 'HTMLElement', 'CustomEvent', 'Event', 'history', 'location', 'navigator', 'getComputedStyle', 'requestAnimationFrame']) {
  Object.defineProperty(globalThis, k, { value: window[k] ?? window, configurable: true, writable: true });
}
window.HTMLDialogElement.prototype.showModal = function () { this.open = true; };
window.HTMLDialogElement.prototype.close = function () { this.open = false; this.dispatchEvent(new window.Event('close')); };

let cookie = '';
let lastSetCookie = '';
const realFetch = globalThis.fetch;
globalThis.fetch = async (url, opts = {}) => {
  const res = await realFetch(new URL(url, base), { redirect: 'manual', ...opts, headers: { ...(opts.headers || {}), cookie } });
  const sc = res.headers.get('set-cookie');
  if (sc) { lastSetCookie = sc; cookie = sc.split(';')[0]; }
  return res;
};
window.fetch = globalThis.fetch;

let failed = 0;
const check = (ok, what) => {
  if (ok) console.log(`✓ ${what}`);
  else { failed++; console.error(`✗ ${what}`); }
};
const errors = [];
window.addEventListener('error', (e) => errors.push(e.error || e.message));
process.on('unhandledRejection', (e) => errors.push(e));

const signIn = () => fetch('/api/login', { method: 'POST', headers: { 'X-OpenHex': '1', 'Content-Type': 'application/json' }, body: JSON.stringify({ username: 'truenas_admin', password: 'demo' }) });
const me = async () => (await fetch('/api/me')).status;

// 1. The cookie.
const login = await signIn();
check(login.ok, 'signs in');
check(/HttpOnly/i.test(lastSetCookie) && /SameSite=Strict/i.test(lastSetCookie), 'session cookie is HttpOnly and SameSite=Strict');
if (https) check(lastSetCookie.startsWith('__Host-openhex_session=') && /;\s*Secure/i.test(lastSetCookie), 'over HTTPS the cookie is __Host- and Secure');
else check(lastSetCookie.startsWith('openhex_session='), 'over plain HTTP the cookie is openhex_session');

// 2. Signing out needs the header a plain form cannot send.
const formOut = await fetch('/api/logout', { method: 'POST', headers: { 'Content-Type': 'application/x-www-form-urlencoded' }, body: '' });
check(formOut.status === 403, 'sign-out without X-OpenHex is refused');
check(await me() === 200, 'still signed in after a cross-site style sign-out');

// 3. No folder listings.
for (const p of ['/img/apps/', '/js/', '/css/']) {
  const r = await fetch(p);
  const text = await r.text();
  check(r.status === 404 && !text.includes('<a href'), `${p} is not listed`);
}

// 4. Settings > About shows the certificate fingerprint.
const meta = await (await fetch('/api/meta')).json();
if (https) check(meta.https === true && /^([0-9A-F]{2}:){31}[0-9A-F]{2}$/.test(meta.tls && meta.tls.fingerprint), 'meta has the certificate fingerprint');
const tls = meta.tls || { fingerprint: Array.from({ length: 32 }, (_, i) => (i * 7 % 256).toString(16).padStart(2, '0').toUpperCase()).join(':'), self_signed: true, names: ['nas'], not_after: '2029-01-01T00:00:00Z' };
const ui = await import(pathToFileURL(path.join(staticDir, 'js/ui.js')));
const pages = (await import(pathToFileURL(path.join(staticDir, 'js/pages/index.js')))).default;
const system = pages.find((p) => p.path === '/system');
const el = document.createElement('main');
document.body.append(el);
await system.render(el, { parts: ['about'], meta: { demo: true, user: 'truenas_admin', version: 'test', tls }, refresh: () => {} });
await new Promise((r) => setTimeout(r, 300));
const heads = [...el.querySelectorAll('h2')].map((x) => x.textContent);
check(heads.includes('Secure connection'), 'About has a Secure connection card');
const fpShown = [...el.querySelectorAll('.kv-list dd')].map((d) => d.textContent.replace(/\s+/g, '')).find((t) => (t.match(/:/g) || []).length === 31);
check(fpShown === tls.fingerprint, 'About shows the whole fingerprint');
check(!el.querySelector('.notice.bad') && !errors.length, 'About renders without errors');
el.remove();
void ui;

// 5. Sign-out with the header works.
const out = await fetch('/api/logout', { method: 'POST', headers: { 'X-OpenHex': '1' } });
check(out.ok && await me() === 401, 'sign-out with X-OpenHex ends the session');

if (errors.length) for (const e of errors) console.error('   ', e && e.stack ? e.stack.split('\n').slice(0, 3).join('\n    ') : e);
process.exit(failed || errors.length ? 1 : 0);
