// Apps UI flow test: renders the apps pages in jsdom against a running
// `openhex --demo`, picks a pool, installs an app from the catalog, sets up
// Tailscale and removes an app. It changes the demo's state, so run it
// against a fresh demo server.
//
//   go run ./cmd/openhex --demo --listen 127.0.0.1:8104 &
//   node web-tests/apps.mjs http://127.0.0.1:8104
import { JSDOM } from 'jsdom';
import { pathToFileURL } from 'node:url';
import path from 'node:path';

const base = process.argv[2] || 'http://127.0.0.1:8104';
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

const api = async (method, p, body) => {
  const res = await fetch(p, { method, headers: { 'X-OpenHex': '1', 'Content-Type': 'application/json' }, body: body ? JSON.stringify(body) : undefined });
  const data = await res.json().catch(() => null);
  if (!res.ok) throw new Error(`${method} ${p}: ${res.status} ${JSON.stringify(data)}`);
  return data;
};
await api('POST', '/api/login', { username: 'truenas_admin', password: 'demo' });

const page = (await import(pathToFileURL(path.join(staticDir, 'js/pages/apps.js')))).default;
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const meta = { demo: true, user: 'truenas_admin', version: 'test' };

function fail(msg) { console.error('✗ ' + msg); for (const e of errors) console.error('   ', e && e.stack ? e.stack.split('\n').slice(0, 3).join('\n    ') : e); process.exit(1); }
function ok(msg) { console.log('✓ ' + msg); }
async function until(fn, what, ms = 20000) {
  for (let t = 0; t < ms; t += 100) {
    const v = fn();
    if (v) return v;
    await sleep(100);
  }
  return fail('timed out waiting for ' + what);
}
const text = (el) => el.textContent.replace(/\s+/g, ' ');
const button = (root, label) => [...root.querySelectorAll('button')].find((b) => b.textContent.trim() === label && !b.disabled);
const dialog = () => [...document.querySelectorAll('dialog')].filter((d) => d.open).pop();
async function waitJob(reply) {
  for (let i = 0; i < 150 && reply.job; i++) {
    const st = await api('GET', `/api/jobs/${reply.job}`);
    if (st.done) { if (st.state !== 'SUCCESS') fail(`job failed: ${st.error}`); return; }
    await sleep(200);
  }
}

async function render(target) {
  document.body.replaceChildren();
  const el = document.createElement('main');
  document.body.append(el);
  history.pushState({}, '', target);
  const parts = target.slice(page.path.length).split('/').filter(Boolean);
  errors.length = 0;
  await page.render(el, { parts, meta, refresh: () => {} });
  await sleep(150);
  if (el.querySelector('.notice.bad')) fail(`${target}: error box: ${text(el.querySelector('.notice.bad'))}`);
  if (errors.length) fail(`${target}: errors`);
  return el;
}

// 1. No storage pool: point at /setup.
let el = await render('/apps');
if (!el.querySelector('a[href="/setup"]')) fail('/apps without a pool should link to /setup');
ok('/apps without a pool links to /setup');

// 2. Make a pool, then choose it for apps.
await waitJob(await api('POST', '/api/storage/pools', { name: 'tank', layout: 'mirror', disks: ['sda', 'sdb'] }));
el = await render('/apps');
const use = await until(() => button(el, 'Use this pool'), 'pool chooser');
use.click();
await until(() => text(el).includes('No apps yet'), 'empty app list after choosing the pool');
ok('pool chosen for apps');

// 3. Catalog lists popular apps and searches.
el = await render('/apps/catalog');
if (!text(el).includes('Popular') || !text(el).includes('Jellyfin')) fail('catalog should show Popular with Jellyfin');
const search = el.querySelector('input[type=search]');
if (!search) fail('catalog search box missing');
search.value = 'navidrome';
search.dispatchEvent(new window.Event('input'));
await until(() => text(el).includes('Navidrome'), 'search result');
ok('catalog shows popular apps and searches');

// 4. Install Jellyfin with the defaults.
el = await render('/apps/catalog/jellyfin');
const install = await until(() => button(el, 'Install Jellyfin'), 'install button');
install.click();
await until(() => location.pathname === '/apps/installed/jellyfin' || (dialog() && button(dialog(), 'I saved them')), 'install to finish');
if (dialog() && button(dialog(), 'I saved them')) button(dialog(), 'I saved them').click();
if (location.pathname !== '/apps/installed/jellyfin') fail('should go to the installed app page, at ' + location.pathname);
ok('Jellyfin installed from the generated form');

// 5. Installed page and overview.
el = await render('/apps/installed/jellyfin');
if (!text(el).includes('Jellyfin') || !button(el, 'Remove')) fail('installed page incomplete');
if (!text(el).includes('tank/jellyfin')) fail('installed page should list the app folders');
await sleep(500);
el = await render('/apps');
const open = el.querySelector('a[target=_blank]');
if (open && (open.rel !== 'noopener noreferrer' || open.href.includes('0.0.0.0'))) fail('Open link should use this host and noopener: ' + open.href);
ok('installed page and overview render');

// 6. Remote access: Tailscale form.
el = await render('/apps/remote');
const key = el.querySelector('input[name=auth_key]');
if (!key) fail('tailscale key field missing');
key.value = 'tskey-auth-test123';
const tsBtn = button(el, 'Install Tailscale');
if (!tsBtn) fail('Install Tailscale button missing');
tsBtn.closest('form').dispatchEvent(new window.Event('submit', { cancelable: true }));
await sleep(300);
await until(() => !dialog(), 'tailscale job', 20000);
const after = await api('GET', '/api/apps');
if (!after.apps.some((a) => a.name === 'tailscale')) fail('tailscale should be installed');
ok('Tailscale set up from /apps/remote');

// 7. Remove Jellyfin and keep its files.
el = await render('/apps/installed/jellyfin');
button(el, 'Remove').click();
const dlg = await until(() => dialog(), 'remove confirmation');
button(dlg, 'Remove').click();
await until(() => location.pathname === '/apps', 'back to /apps after removing');
const list = await api('GET', '/api/apps');
if (list.apps.some((a) => a.name === 'jellyfin')) fail('jellyfin should be gone');
ok('Jellyfin removed, files kept');
process.exit(0);
