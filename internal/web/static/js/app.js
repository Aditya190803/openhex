// OpenHex shell: sign-in, navigation and page routing.
import { h, mount, api, get, post, go, link, toast, loading, errorBox } from './ui.js';
import pages from './pages/index.js';
import { icon } from './icons.js';

const root = document.getElementById('app');
let meta = { demo: false, version: '', user: '' };

async function start() {
  try { meta = await get('/api/meta'); } catch (e) { mount(root, errorBox(e, start)); return; }
  window.addEventListener('popstate', render);
  window.addEventListener('openhex:navigate', render);
  window.addEventListener('openhex:signed-out', (e) => {
    if (!meta.user) return;
    meta.user = '';
    toast(e.detail || 'Please sign in again.', 'error');
    render();
  });
  render();
}

function render() {
  root.className = '';
  if (!meta.user) return renderLogin();
  const path = location.pathname.replace(/\/+$/, '') || '/';
  const page = pages.find((p) => p.path === path) ||
    pages.find((p) => p.path !== '/' && path.startsWith(p.path + '/')) ||
    pages.find((p) => p.path === '/');
  const parts = path.slice(page.path.length).split('/').filter(Boolean).map(decodeURIComponent);
  const content = h('main#content', { tabindex: '-1' });
  mount(root, layout(page, content));
  document.title = `${page.title} · OpenHex`;
  mount(content, loading());
  Promise.resolve(page.render(content, { parts, meta, refresh: render }))
    .catch((err) => mount(content, errorBox(err, render)));
}

// Sidebar groups, in order. A page that is in no group goes under the last one.
const GROUPS = [
  ['', ['/']],
  ['Storage', ['/storage', '/shares', '/backup']],
  ['Services', ['/apps', '/vms']],
  ['Manage', ['/people', '/system']],
];

function initials(name) {
  const parts = String(name || '?').replace(/[_.-]+/g, ' ').trim().split(/\s+/);
  return ((parts[0] || '?')[0] + (parts[1] ? parts[1][0] : (parts[0][1] || ''))).toUpperCase();
}

// Theme: follows the system unless the person picks light or dark.
const THEMES = ['system', 'light', 'dark'];
function applyTheme(t) {
  if (t === 'light' || t === 'dark') document.documentElement.dataset.theme = t;
  else delete document.documentElement.dataset.theme;
}
applyTheme(localStorage.getItem('openhex.theme'));
function themeButton() {
  const label = () => ({ system: 'Theme: same as your device', light: 'Theme: light', dark: 'Theme: dark' })[localStorage.getItem('openhex.theme') || 'system'];
  const glyph = () => ({ system: 'laptop', light: 'sun', dark: 'moon' })[localStorage.getItem('openhex.theme') || 'system'];
  const btn = h('button.icon-btn', { type: 'button', title: label(), 'aria-label': label() }, icon(glyph()));
  btn.addEventListener('click', () => {
    const cur = localStorage.getItem('openhex.theme') || 'system';
    const next = THEMES[(THEMES.indexOf(cur) + 1) % THEMES.length];
    if (next === 'system') localStorage.removeItem('openhex.theme'); else localStorage.setItem('openhex.theme', next);
    applyTheme(next);
    btn.replaceChildren(icon(glyph()));
    btn.title = label(); btn.setAttribute('aria-label', label());
  });
  return btn;
}

function mobileWho() {
  const a = link('/people/me', h('span.avatar', initials(meta.user)));
  a.className = 'mobile-who';
  a.setAttribute('aria-label', `Signed in as ${meta.user}`);
  return a;
}

function navLink(p) {
  return h('li', link(p.path, icon(p.icon || 'circle-question-mark'), h('span', p.title)));
}

function layout(current, content) {
  const shown = pages.filter((p) => p.nav !== false);
  const used = new Set();
  const groups = GROUPS.map(([label, paths], i) => {
    const items = shown.filter((p) => paths.includes(p.path) || (i === GROUPS.length - 1 && !GROUPS.some((g) => g[1].includes(p.path))));
    items.sort((a, b) => paths.indexOf(a.path) - paths.indexOf(b.path));
    items.forEach((p) => used.add(p));
    if (!items.length) return null;
    return h('div.nav-group', label ? h('div.nav-label', label) : null, h('ul', items.map(navLink)));
  });
  const many = (meta.servers || []).length > 1;
  const nav = h('nav.sidebar', { 'aria-label': 'Main' },
    h('div.brand', h('img', { src: '/img/logo.svg', alt: '' }), h('span', 'OpenHex'),
      mobileWho()),
    h('div.nav-groups', groups),
    h('div.who',
      meta.server ? h('div.who-nas', icon('server'), h('span', h('span.muted', 'Managing '), h('strong', meta.server)), h('span.live', { title: 'Connected' })) : null,
      h('div.who-card',
        h('span.avatar', initials(meta.user)),
        h('div.who-text', h('span', 'Signed in as'), link('/people/me', meta.user))),
      h('div.who-actions',
        h('button.small', { type: 'button', onclick: signOut }, icon('log-out'), many ? 'Sign out or switch NAS' : 'Sign out'),
        themeButton())));
  for (const a of nav.querySelectorAll('ul a')) {
    if (a.getAttribute('href') === current.path) a.setAttribute('aria-current', 'page');
  }
  return h('div.shell' + (meta.demo ? '.demo' : ''),
    meta.demo ? h('div.demo-banner', icon('sparkles'), 'Demo mode: you are using a stand-in TrueNAS. Nothing here touches real disks.') : null,
    h('div.frame', nav, content));
}

async function signOut() {
  await post('/api/logout').catch(() => {});
  meta.user = '';
  history.replaceState({}, '', '/');
  render();
}

function renderLogin() {
  root.className = 'login-page';
  const user = h('input', { name: 'username', autocomplete: 'username', required: true, value: meta.demo ? 'truenas_admin' : '' });
  const pass = h('input', { name: 'password', type: 'password', autocomplete: 'current-password', required: true });
  const servers = meta.servers || [];
  const last = localStorage.getItem('openhex.server');
  const server = servers.length > 1
    ? h('select', { name: 'server', required: true },
      servers.map((n) => h('option', { value: n, selected: n === last }, n)))
    : null;
  const msg = h('p.error', { role: 'alert' });
  const btn = h('button.primary', { type: 'submit' }, 'Sign in', icon('arrow-right'));
  const form = h('form.card.login', { onsubmit: async (e) => {
    e.preventDefault();
    msg.textContent = '';
    btn.disabled = true;
    try {
      const body = { username: user.value.trim(), password: pass.value };
      if (server) { body.server = server.value; localStorage.setItem('openhex.server', server.value); }
      const r = await api('POST', '/api/login', body);
      if (r.otp_required) return renderOTP(r.user, body.server || '');
      meta.user = r.user;
      meta.server = body.server || '';
      render();
    } catch (err) { msg.textContent = err.message; } finally { btn.disabled = false; }
  } },
  h('div.brand.big', h('img', { src: '/img/logo.svg', alt: '' }), h('h1', 'OpenHex')),
  h('p.muted', 'Sign in with your TrueNAS account. OpenHex runs on your own network and never contacts any online service.'),
  meta.demo ? h('div.demo-hint', icon('sparkles'), h('span', 'Demo: sign in as ', h('code', 'truenas_admin'), ' with the password ', h('code', 'demo'), '.')) : null,
  server ? h('label.field', h('span.label', 'NAS'), server) : null,
  h('label.field', h('span.label', 'Username'), user),
  h('label.field', h('span.label', 'Password'), pass),
  msg, btn);
  mount(root, h('div.login-wrap', form, loginFoot()));
  (meta.demo ? pass : user).focus();
}

function renderOTP(username, serverName) {
  const code = h('input', { name: 'code', inputmode: 'numeric', autocomplete: 'one-time-code', required: true, pattern: '[0-9]{6,8}' });
  const msg = h('p.error', { role: 'alert' });
  const form = h('form.card.login', { onsubmit: async (e) => {
    e.preventDefault();
    try {
      await api('POST', '/api/login/otp', { code: code.value });
      meta.user = username;
      meta.server = serverName;
      render();
    } catch (err) { msg.textContent = err.message; }
  } },
  h('div.brand.big', h('img', { src: '/img/logo.svg', alt: '' }), h('h1', 'Two-step sign-in')),
  h('p.muted', 'Enter the code from your authenticator app.'),
  h('label.field', h('span.label', 'Code'), code), msg,
  h('button.primary', { type: 'submit' }, 'Continue'));
  mount(root, h('div.login-wrap', form, loginFoot()));
  code.focus();
}

function loginFoot() {
  return h('div.login-foot',
    h('span', icon('shield-check'), 'Stays on your network'),
    h('span', icon('cloud-off'), 'No cloud account'),
    h('span', icon('badge-check'), 'Open source'));
}

// Exposed for pages that want to jump elsewhere.
export { go };

start();
