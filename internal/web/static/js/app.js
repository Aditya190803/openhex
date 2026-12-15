// OpenHex shell: sign-in, navigation and page routing.
import { h, mount, api, get, post, go, link, toast, loading, errorBox } from './ui.js';
import pages from './pages/index.js';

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

function layout(current, content) {
  const nav = h('nav.sidebar', { 'aria-label': 'Main' },
    h('div.brand', h('img', { src: '/img/logo.svg', alt: '' }), h('span', 'OpenHex')),
    h('ul', pages.filter((p) => p.nav !== false).map((p) =>
      h('li', link(p.path, h('span.icon', { 'aria-hidden': 'true' }, p.icon || '•'), p.title)))),
    h('div.who',
      meta.server ? h('div.nas', h('span.muted', 'Managing '), h('strong', meta.server)) : null,
      h('span.muted', 'Signed in as '), link('/people/me', h('strong', meta.user)),
      h('button.link', { type: 'button', onclick: signOut }, (meta.servers || []).length > 1 ? 'Sign out or switch NAS' : 'Sign out')));
  for (const a of nav.querySelectorAll('a')) {
    if (a.getAttribute('href') === current.path) a.setAttribute('aria-current', 'page');
  }
  return h('div.shell',
    meta.demo ? h('div.demo-banner', 'Demo mode: you are using a stand-in TrueNAS. Nothing here touches real disks.') : null,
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
  const btn = h('button.primary', { type: 'submit' }, 'Sign in');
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
  server ? h('label.field', h('span.label', 'NAS'), server) : null,
  h('label.field', h('span.label', 'Username'), user),
  h('label.field', h('span.label', 'Password'), pass),
  meta.demo ? h('p.hint', 'Demo: the password is ', h('code', 'demo'), '.') : null,
  msg, btn);
  mount(root, form);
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
  h('h1', 'Two-step sign-in'),
  h('p.muted', 'Enter the code from your authenticator app.'),
  h('label.field', h('span.label', 'Code'), code), msg,
  h('button.primary', { type: 'submit' }, 'Continue'));
  mount(root, form);
  code.focus();
}

// Exposed for pages that want to jump elsewhere.
export { go };

start();
