// OpenHex shell: sign-in, navigation, page routing, live updates and the
// connection state. The frame (sidebar, phone bars) is built once after
// sign-in; navigating only swaps the content area.
import { h, mount, api, get, post, go, toast, errorBox, skeleton, prefs, busy, tasksRunning, muteToasts, localGet, localSet, icon, menuOpen } from './ui.js';
import pages from './pages/index.js';
import { buildShell, popupOpen, logoMark } from './shell/layout.js';
import { openSearch, searchOpen } from './shell/search.js';
import { onboard, tourOpen } from './shell/tour.js';
import { applyTheme } from './shell/theme.js';

const root = document.getElementById('app');
let meta = { demo: false, version: '', user: '' };
let shell = null;
let signedOutWhy = null; // { reason } after the server ended the session
let route = null; // { page, path, parts }
let navGen = 0;
let renderedAt = 0;
let dirty = false;
let rendering = false;
let pendingRefresh = false;
const LIVE_MS = 20000;

applyTheme();

async function start() {
  if ('scrollRestoration' in history) history.scrollRestoration = 'manual';
  if (!history.state || !history.state.k) history.replaceState({ k: 'start' }, '', location.href);
  try { meta = await get('/api/meta'); } catch (e) {
    mount(root, h('div.boot-error', errorBox(e, () => { mount(root, h('div.boot', h('span.spinner'), 'Loading OpenHex…')); start(); })));
    return;
  }
  window.addEventListener('popstate', () => navigate({ pop: true }));
  window.addEventListener('openhex:navigate', () => navigate());
  window.addEventListener('openhex:signed-out', (e) => signedOut(e.detail || {}));
  window.addEventListener('openhex:offline', wentOffline);
  window.addEventListener('openhex:online', cameBack);
  window.addEventListener('openhex:changed', () => scheduleLive(700));
  window.addEventListener('openhex:tasks', (e) => { if (e.detail && !e.detail.running) scheduleLive(400); });
  window.addEventListener('focus', () => scheduleLive(200));
  document.addEventListener('visibilitychange', () => { if (document.visibilityState === 'visible') scheduleLive(200); });
  document.addEventListener('keydown', shortcuts);
  setInterval(() => { if (Date.now() - renderedAt >= LIVE_MS - 500) liveRender(); }, LIVE_MS);
  if (meta.user) { await prefs.load(); applyTheme(); enter(); } else renderLogin();
}

// ---- routing ----

function resolve() {
  const path = location.pathname.replace(/\/+$/, '') || '/';
  const page = pages.find((p) => p.path === path) ||
    pages.find((p) => p.path !== '/' && path.startsWith(p.path + '/')) ||
    pages.find((p) => p.path === '/');
  const parts = path.slice(page.path.length).split('/').filter(Boolean).map((p) => { try { return decodeURIComponent(p); } catch { return p; } });
  return { page, path, parts };
}

function ctxFor() {
  return { parts: route.parts, meta, path: route.path, refresh: () => refresh() };
}

// Skeleton shape by page: a bare list for list pages, a head and sections elsewhere.
function skeletonFor(r) {
  if (r.parts.length) return 'page';
  return ({ '/people': 'list', '/shares': 'list', '/vms': 'list', '/activity': 'list' })[r.page.path] || 'page';
}

const scrolls = new Map();
let lastKey = (history.state && history.state.k) || 'start';

function enter() {
  muteToasts(false);
  if (shell) shell.stop();
  shell = buildShell({ meta, pages, onSignOut: signOut, onSearch: () => openSearch(), onSkip: () => shell.content.focus() });
  root.className = '';
  mount(root, shell.root);
  navigate({ initial: true });
  onboard();
}

async function navigate({ pop = false, initial = false } = {}) {
  if (!meta.user) return renderLogin();
  if (!shell) return enter();
  scrolls.set(lastKey, window.scrollY);
  lastKey = (history.state && history.state.k) || location.pathname;
  route = resolve();
  const gen = ++navGen;
  dirty = false;
  shell.setCurrent(route.path, route.page);
  document.title = route.page.path === '/' ? 'OpenHex' : `${route.page.title} – OpenHex`;
  const content = h('main#content', { tabindex: '-1' }, skeleton(skeletonFor(route)));
  shell.content.replaceWith(content);
  if (!pop) window.scrollTo(0, 0);
  if (!initial && !pop && !tourOpen()) content.focus({ preventScroll: true });
  renderedAt = Date.now();
  try {
    await route.page.render(content, ctxFor());
  } catch (err) {
    if (gen === navGen) mount(content, errorBox(err, () => navigate()));
  }
  // A more specific title from the page's own heading, e.g. "sda · Storage – OpenHex".
  const h1 = gen === navGen && content.querySelector('h1');
  const name = h1 && h1.textContent.trim();
  if (name && route.parts.length && name !== route.page.title && name.length < 60) document.title = `${name} – ${route.page.title} – OpenHex`;
  if (pop && gen === navGen) {
    const y = scrolls.get(lastKey) || 0;
    requestAnimationFrame(() => window.scrollTo(0, y));
  }
}

// ---- quiet re-renders (live pages, refresh after an action) ----

function formish(el) {
  if (!el || !el.tagName) return false;
  if (el.isContentEditable) return true;
  if (el.tagName === 'TEXTAREA' || el.tagName === 'SELECT') return true;
  if (el.tagName === 'INPUT') return !['checkbox', 'radio', 'button', 'submit', 'range', 'file', 'reset'].includes(el.type) || !!el.closest('form');
  return false;
}

// Why a quiet re-render has to wait, or '' when it may go ahead now.
function holdReason() {
  if (!meta.user || !shell || !route) return 'off';
  if (document.visibilityState === 'hidden') return 'hidden';
  if (document.querySelector('dialog[open]:not(.shell-tray)') || popupOpen() || menuOpen() || searchOpen() || tourOpen()) return 'dialog';
  const a = document.activeElement;
  if (a && shell.content.contains(a) && formish(a)) return 'typing';
  if (dirty) return 'dirty';
  if (busy() || tasksRunning()) return 'busy';
  return '';
}

let liveTimer = null;
let liveTries = 0;
function scheduleLive(ms) {
  clearTimeout(liveTimer);
  liveTimer = setTimeout(() => { liveTries = 0; liveRender(); }, ms);
}

async function liveRender() {
  if (!route) return;
  const live = route.page.live;
  if (!(typeof live === 'function' ? live(route.parts) : live)) return;
  if (Date.now() - renderedAt < 2500) return;
  const why = holdReason();
  if (why === 'busy' && liveTries++ < 15) { clearTimeout(liveTimer); liveTimer = setTimeout(liveRender, 1000); return; }
  if (why) return;
  await quietRender(false);
}

function refresh() {
  if (!route) return Promise.resolve();
  if ((location.pathname.replace(/\/+$/, '') || '/') !== route.path) return navigate();
  return quietRender(true);
}

// Render the current page off-screen and swap it in when it is ready, so the
// page does not flash, the scroll position stays and open sections stay open.
async function quietRender(force) {
  if (rendering) { if (force) pendingRefresh = true; return; }
  rendering = true;
  const gen = navGen;
  const old = shell.content;
  const fresh = h('main.shell-offstage', { tabindex: '-1', 'aria-hidden': 'true' });
  fresh.style.width = `${old.getBoundingClientRect().width}px`;
  old.after(fresh);
  let ok = true;
  try { await route.page.render(fresh, ctxFor()); } catch { ok = false; }
  await new Promise((r) => setTimeout(r, 0));
  rendering = false;
  if (!ok || gen !== navGen || !old.isConnected || (!force && holdReason())) {
    fresh.remove();
    // A refresh the page asked for shows its error like a normal visit would.
    if (!ok && force && gen === navGen) { pendingRefresh = false; navigate({ pop: true }); return; }
    if (pendingRefresh) { pendingRefresh = false; refresh(); }
    return;
  }
  // Keep <details> that were open, matched by their summary text.
  const opened = new Set([...old.querySelectorAll('details[open] > summary')].map((s) => s.textContent.trim()));
  for (const s of fresh.querySelectorAll('details > summary')) if (opened.has(s.textContent.trim())) s.parentElement.open = true;
  // Remember which button or link had focus, to give it back.
  const a = document.activeElement;
  let focusSig = null;
  if (a && a !== old && old.contains(a)) {
    const same = [...old.querySelectorAll(a.tagName)].filter((x) => x.textContent.trim() === a.textContent.trim());
    focusSig = [a.tagName, a.textContent.trim(), same.indexOf(a)];
  }
  const y = window.scrollY;
  fresh.classList.remove('shell-offstage');
  fresh.removeAttribute('aria-hidden');
  fresh.style.width = '';
  fresh.id = 'content';
  old.remove();
  window.scrollTo(0, y);
  if (focusSig) {
    const match = [...fresh.querySelectorAll(focusSig[0])].filter((x) => x.textContent.trim() === focusSig[1])[focusSig[2]];
    if (match) match.focus({ preventScroll: true });
  }
  dirty = false;
  renderedAt = Date.now();
  if (pendingRefresh) { pendingRefresh = false; refresh(); }
}

document.addEventListener('input', (e) => { if (shell && shell.content.contains(e.target) && formish(e.target)) dirty = true; }, true);
document.addEventListener('change', (e) => { if (shell && shell.content.contains(e.target) && formish(e.target)) dirty = true; }, true);

// ---- keyboard ----

function shortcuts(e) {
  if (!meta.user || !shell) return;
  if ((e.metaKey || e.ctrlKey) && !e.altKey && (e.key === 'k' || e.key === 'K')) {
    e.preventDefault();
    openSearch();
    return;
  }
  const t = e.target;
  const typing = t && (t.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(t.tagName));
  if (e.key === '/' && !typing && !e.metaKey && !e.ctrlKey && !document.querySelector('dialog[open]:not(.shell-tray)')) {
    e.preventDefault();
    openSearch();
  }
}

// ---- connection ----

let retryTimer = null;
let retryDelay = 2000;
function wentOffline() {
  if (!shell || !meta.user) return;
  shell.setConnection('offline', { onRetry: () => retryNow() });
  if (!retryTimer) { retryDelay = 2000; retryTimer = setTimeout(retryNow, retryDelay); }
}
async function retryNow() {
  clearTimeout(retryTimer);
  retryTimer = null;
  try {
    const m = await api('GET', '/api/meta');
    if (!m.user && meta.user) signedOut({ reason: 'expired' });
  } catch {
    retryDelay = Math.min(retryDelay * 1.6, 15000);
    retryTimer = setTimeout(retryNow, retryDelay);
  }
}
function cameBack() {
  clearTimeout(retryTimer);
  retryTimer = null;
  if (!shell || !meta.user) return;
  shell.setConnection('online');
  toast('Connected to your NAS again');
  scheduleLive(300);
}

// ---- signing in and out ----

function signedOut({ reason, message } = {}) {
  if (!meta.user) return;
  meta.user = '';
  signedOutWhy = { reason: reason || 'expired', message };
  for (const d of document.querySelectorAll('dialog[open]')) { try { d.close(); } catch { d.removeAttribute('open'); } }
  muteToasts(true);
  clearTimeout(retryTimer);
  retryTimer = null;
  if (shell) shell.stop();
  shell = null;
  renderLogin();
}

async function signOut() {
  await post('/api/logout').catch(() => {});
  meta.user = '';
  signedOutWhy = null;
  if (shell) shell.stop();
  shell = null;
  prefs.reset();
  history.replaceState({ k: 'start' }, '', '/');
  renderLogin();
}

async function signedIn(user, server) {
  meta.user = user;
  meta.server = server;
  signedOutWhy = null;
  await prefs.load();
  applyTheme();
  enter();
}

function signedOutNotice() {
  if (!signedOutWhy) return null;
  const dropped = signedOutWhy.reason === 'nas_dropped';
  return h('div.notice.warn.shell-signed-out', { role: 'status' }, icon('triangle-alert'),
    h('div.notice-text', h('strong', 'You were signed out'),
      h('p', dropped
        ? 'The connection to your NAS dropped, so OpenHex signed you out to keep things safe. Sign in again to carry on where you were.'
        : 'Your session ended, perhaps after a long time without use. Sign in again to carry on where you were.')));
}

// The sign-in and two-step pages share one frame: a centred card with the
// logo, a title, the fields and one button, and a quiet line under it.
function loginFrame(form) {
  root.className = 'login-page';
  form.prepend(h('div.login-logo', logoMark()));
  mount(root, h('main.login-wrap',
    form,
    h('p.login-note', 'OpenHex runs on your own network and never contacts an online service.')));
}

function renderLogin() {
  document.title = 'Sign in – OpenHex';
  window.scrollTo(0, 0);
  const lastUser = localGet('openhex.lastUser', '');
  const user = h('input', { name: 'username', autocomplete: 'username', required: true, value: meta.demo ? 'truenas_admin' : (signedOutWhy && lastUser) || '' });
  const pass = h('input', { name: 'password', type: 'password', autocomplete: 'current-password', required: true });
  const servers = meta.servers || [];
  const last = localGet('openhex.server', null) || (() => { try { return localStorage.getItem('openhex.server'); } catch { return null; } })();
  const server = servers.length > 1
    ? h('select', { name: 'server', required: true },
      servers.map((n) => h('option', { value: n, selected: n === last }, n)))
    : null;
  const msg = h('p.error', { role: 'alert' });
  const btn = h('button.primary', { type: 'submit' }, 'Sign in');
  const form = h('form.login-form', { 'aria-labelledby': 'login-title', onsubmit: async (e) => {
    e.preventDefault();
    msg.textContent = '';
    btn.disabled = true;
    try {
      const body = { username: user.value.trim(), password: pass.value };
      if (server) { body.server = server.value; localSet('openhex.server', server.value); }
      const r = await api('POST', '/api/login', body);
      localSet('openhex.lastUser', r.user || body.username);
      if (r.otp_required) return renderOTP(r.user, body.server || '');
      await signedIn(r.user, body.server || '');
    } catch (err) { msg.textContent = err.message; } finally { btn.disabled = false; }
  } },
  h('h1#login-title', 'Sign in'),
  h('p.login-lead', 'Use your TrueNAS account to open OpenHex.'),
  signedOutNotice(),
  meta.demo ? h('p.login-demo', 'This is a demo. Sign in as ', h('code', 'truenas_admin'), ' with the password ', h('code', 'demo'), '.') : null,
  server ? h('label.field', h('span.label', 'NAS'), server) : null,
  h('label.field', h('span.label', 'Username'), user),
  h('label.field', h('span.label', 'Password'), pass),
  msg, btn);
  loginFrame(form);
  (meta.demo || user.value ? pass : user).focus();
}

function renderOTP(username, serverName) {
  document.title = 'Two-step sign-in – OpenHex';
  const code = h('input', { name: 'code', inputmode: 'numeric', autocomplete: 'one-time-code', required: true, pattern: '[0-9]{6,8}' });
  const msg = h('p.error', { role: 'alert' });
  const btn = h('button.primary', { type: 'submit' }, 'Continue');
  const form = h('form.login-form', { 'aria-labelledby': 'login-title', onsubmit: async (e) => {
    e.preventDefault();
    msg.textContent = '';
    btn.disabled = true;
    try {
      await api('POST', '/api/login/otp', { code: code.value });
      await signedIn(username, serverName);
    } catch (err) { msg.textContent = err.message; } finally { btn.disabled = false; }
  } },
  h('h1#login-title', 'Two-step sign-in'),
  h('p.login-lead', `Enter the code from the authenticator app for ${username}.`),
  h('label.field', h('span.label', 'Code'), code), msg,
  btn,
  h('button.link.login-back', { type: 'button', onclick: () => renderLogin() }, 'Sign in as someone else'));
  loginFrame(form);
  code.focus();
}

// Exposed for pages that want to jump elsewhere.
export { go };

start();
