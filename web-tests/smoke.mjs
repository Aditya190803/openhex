// UI smoke test: renders every OpenHex page in jsdom against a running
// `openhex --demo` and fails on any thrown error or error box.
//
//   go run ./cmd/openhex --demo --listen 127.0.0.1:8099 &
//   cd web-tests && npm install && node smoke.mjs http://127.0.0.1:8099 [/path ...]
//
// With paths, only those are rendered (e.g. /storage /setup).
import { JSDOM } from 'jsdom';
import { pathToFileURL } from 'node:url';
import path from 'node:path';

const base = process.argv[2] || 'http://127.0.0.1:8099';
const only = process.argv.slice(3);
const staticDir = path.resolve(import.meta.dirname, '../internal/web/static');

const dom = new JSDOM('<!doctype html><body><div id="app"></div></body>', { url: base + '/', pretendToBeVisual: true });
const { window } = dom;
for (const k of ['window', 'document', 'Node', 'HTMLElement', 'CustomEvent', 'Event', 'history', 'location', 'navigator', 'getComputedStyle', 'requestAnimationFrame']) {
  Object.defineProperty(globalThis, k, { value: window[k] ?? window, configurable: true, writable: true });
}
// jsdom has no <dialog> methods.
window.HTMLDialogElement.prototype.showModal = function () { this.open = true; };
window.HTMLDialogElement.prototype.close = function () { this.open = false; this.dispatchEvent(new window.Event('close')); };

let cookie = '';
const realFetch = globalThis.fetch;
globalThis.fetch = async (url, opts = {}) => {
  const u = new URL(url, base);
  const headers = { ...(opts.headers || {}), cookie };
  const res = await realFetch(u, { ...opts, headers });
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

const ui = await import(pathToFileURL(path.join(staticDir, 'js/ui.js')));
const pages = (await import(pathToFileURL(path.join(staticDir, 'js/pages/index.js')))).default;
const meta = { demo: true, user: 'truenas_admin', version: 'test' };

let failed = 0;
const targets = only.length ? only : pages.map((p) => p.path);
for (const target of targets) {
  const page = pages.find((p) => p.path === target) || pages.find((p) => p.path !== '/' && target.startsWith(p.path + '/'));
  if (!page) { console.error(`✗ ${target}: no page`); failed++; continue; }
  const parts = target.slice(page.path.length).split('/').filter(Boolean);
  const el = document.createElement('main');
  document.body.append(el);
  errors.length = 0;
  try {
    await page.render(el, { parts, meta, refresh: () => {} });
    await new Promise((r) => setTimeout(r, 300));
  } catch (e) { errors.push(e); }
  const bad = el.querySelector('.notice.bad');
  if (bad) errors.push(new Error('error box: ' + bad.textContent));
  if (errors.length) {
    failed++;
    console.error(`✗ ${target}`);
    for (const e of errors) console.error('   ', e && e.stack ? e.stack.split('\n').slice(0, 3).join('\n    ') : e);
  } else {
    const h1 = el.querySelector('h1');
    console.log(`✓ ${target}  (${h1 ? h1.textContent : 'no heading'}; ${el.querySelectorAll('*').length} elements)`);
  }
  el.remove();
}
void ui;
process.exit(failed ? 1 : 0);
