// The app frame: sidebar on wide screens; a top bar, a bottom tab bar and a
// "More" sheet on phones. Built once after sign-in; navigation only swaps the
// content area and marks the current item.
import { h, get, link, go, icon } from '../ui.js';
import { THEMES, currentTheme, setTheme } from './theme.js';
import { showWhatsNew } from './whatsnew.js';

// Sidebar groups, in order. A page that is in no group goes under the last one.
const GROUPS = [
  ['', ['/']],
  ['Storage', ['/storage', '/shares', '/backup']],
  ['Services', ['/apps', '/vms']],
  ['Manage', ['/people', '/system']],
];
// Phone tab bar: the main sections, then More.
const TABS = [['/', 'Home'], ['/storage', 'Storage'], ['/shares', 'Folders'], ['/apps', 'Apps']];

export function initials(name) {
  const parts = String(name || '?').replace(/[_.-]+/g, ' ').trim().split(/\s+/);
  return ((parts[0] || '?')[0] + (parts[1] ? parts[1][0] : (parts[0][1] || ''))).toUpperCase();
}

const isMac = /Mac|iPhone|iPad/.test((navigator.userAgentData && navigator.userAgentData.platform) || navigator.platform || '');
export const searchKeys = isMac ? '⌘ K' : 'Ctrl K';

let menuOpen = false;
export function popupOpen() { return menuOpen; }

export function buildShell({ meta, pages, onSignOut, onSearch, onSkip }) {
  const shown = pages.filter((p) => p.nav !== false);
  const many = (meta.servers || []).length > 1;
  const signOutLabel = many ? 'Sign out or switch NAS' : 'Sign out';
  const nasName = h('strong.shell-nas-name', meta.server || 'Your NAS');
  const nasState = h('span.shell-nas-state', 'Connected');
  const nasDot = h('span.dot.ok');
  const bells = [];
  const counts = [];

  const navLink = (p, label = p.title) => {
    const a = link(p.path, icon(p.icon || 'circle-question-mark'), h('span', label));
    a.dataset.nav = p.path;
    return a;
  };

  const groups = GROUPS.map(([label, paths], i) => {
    const items = shown.filter((p) => paths.includes(p.path) || (i === GROUPS.length - 1 && !GROUPS.some((g) => g[1].includes(p.path))));
    items.sort((a, b) => paths.indexOf(a.path) - paths.indexOf(b.path));
    if (!items.length) return null;
    return h('div.nav-group', label ? h('div.nav-label', { 'aria-hidden': 'true' }, label) : null,
      h('ul', { 'aria-label': label || 'Home' }, items.map((p) => h('li', navLink(p)))));
  });

  const bell = (cls) => {
    const count = h('span.shell-bell-count', { hidden: true });
    const b = link('/activity', icon('bell'), count);
    b.className = 'icon-btn ghost shell-bell ' + cls;
    b.dataset.nav = '/activity';
    b.setAttribute('aria-label', 'Activity');
    bells.push(b); counts.push(count);
    return b;
  };

  const searchBtn = h('button.shell-search', { type: 'button', onclick: onSearch, 'aria-keyshortcuts': isMac ? 'Meta+K' : 'Control+K' },
    icon('search'), h('span', 'Search'), h('kbd', searchKeys));

  const meBtn = h('button.shell-me', { type: 'button', 'aria-haspopup': 'menu', 'aria-expanded': 'false' },
    h('span.avatar', initials(meta.user)),
    h('span.shell-me-text', h('strong', meta.user), h('span', 'Account and theme')),
    icon('ellipsis-vertical'));

  const sidebar = h('nav.sidebar', { 'aria-label': 'Main' },
    h('div.brand', h('img', { src: '/img/logo.svg', alt: '' }), h('span', 'OpenHex')),
    searchBtn,
    h('div.nav-groups', groups),
    h('div.shell-foot',
      h('div.shell-nas', h('span.tone-tile.shell-nas-ico', icon('server')),
        h('div.shell-nas-text', nasName, h('span.shell-nas-line', nasDot, nasState)), bell('')),
      meBtn));

  // Phone: top bar and bottom tabs.
  const meSmall = h('button.shell-me-small', { type: 'button', 'aria-haspopup': 'menu', 'aria-expanded': 'false', 'aria-label': `Account: ${meta.user}` },
    h('span.avatar', initials(meta.user)));
  const topbar = h('header.shell-topbar',
    h('a.brand', { href: '/', onclick: (e) => { e.preventDefault(); go('/'); } }, h('img', { src: '/img/logo.svg', alt: '' }), h('span', 'OpenHex')),
    h('div.shell-topbar-actions',
      h('button.icon-btn.ghost', { type: 'button', 'aria-label': 'Search', onclick: onSearch }, icon('search')),
      bell('small'), meSmall));
  const byPath = (path) => shown.find((p) => p.path === path) || pages.find((p) => p.path === path);
  const moreBtn = h('button.shell-tab', { type: 'button', 'aria-haspopup': 'dialog' }, icon('ellipsis'), h('span', 'More'));
  const tabbar = h('nav.shell-tabbar', { 'aria-label': 'Main' },
    TABS.map(([path, label]) => byPath(path) ? (() => { const a = navLink(byPath(path), label); a.classList.add('shell-tab'); return a; })() : null),
    moreBtn);
  const order = GROUPS.flatMap(([, paths]) => paths);
  const rank = (p) => (order.includes(p) ? order.indexOf(p) : order.length);
  const morePaths = shown.map((p) => p.path).filter((p) => !TABS.some(([t]) => t === p)).sort((a, b) => rank(a) - rank(b));

  moreBtn.addEventListener('click', () => openMore());
  function openMore() {
    const close = () => { dlg.close(); dlg.remove(); };
    const item = (path, label, ic) => {
      const a = link(path, h('span.tone-tile', icon(ic)), h('span', label), icon('chevron-right'));
      a.addEventListener('click', close);
      if (current === path || (path !== '/' && current.startsWith(path + '/'))) a.setAttribute('aria-current', 'page');
      return a;
    };
    const dlg = h('dialog.shell-sheet', { 'aria-label': 'More' },
      h('div.shell-sheet-grip', { 'aria-hidden': 'true' }),
      h('div.shell-sheet-head', h('h2', 'More'), h('button.icon-btn.ghost', { type: 'button', 'aria-label': 'Close', onclick: close }, icon('x'))),
      h('nav.shell-sheet-list', { 'aria-label': 'More sections' },
        morePaths.map((p) => { const pg = byPath(p); return item(p, pg.title, pg.icon); }),
        item('/activity', 'Activity', 'bell'),
        item('/help', 'Help', 'circle-question-mark')),
      h('button.shell-sheet-search', { type: 'button', onclick: () => { close(); onSearch(); } }, icon('search'), 'Search everything'));
    dlg.addEventListener('click', (e) => { if (e.target === dlg) close(); });
    dlg.addEventListener('close', () => dlg.remove());
    document.body.append(dlg);
    dlg.showModal();
  }

  // The person menu: account, theme, help, what's new, sign out.
  function openMenu(anchor) {
    if (menuOpen) return;
    menuOpen = true;
    const themeBtns = THEMES.map((t) => h('button.shell-theme-opt', { type: 'button', role: 'menuitemradio', 'aria-checked': String(currentTheme() === t.id), title: t.long,
      onclick: async () => { await setTheme(t.id); for (const b of themeBtns) b.setAttribute('aria-checked', String(b === themeBtns[THEMES.indexOf(t)])); } },
    icon(t.icon), h('span', t.label)));
    const mi = (ic, label, fn) => h('button.shell-menu-item', { type: 'button', role: 'menuitem', onclick: () => { close(); fn(); } }, icon(ic), h('span', label));
    const menu = h('div.shell-menu', { role: 'menu', 'aria-label': 'Account' },
      h('div.shell-menu-who', h('span.avatar', initials(meta.user)), h('div', h('strong', meta.user), h('span.muted', `Signed in to ${meta.server || 'your NAS'}`))),
      mi('user', 'My account', () => go('/people/me')),
      h('div.shell-menu-theme', h('span.shell-menu-label', { id: 'shell-theme-label' }, 'Theme'),
        h('div.shell-theme', { role: 'group', 'aria-labelledby': 'shell-theme-label' }, themeBtns)),
      h('div.shell-menu-sep', { role: 'separator' }),
      mi('circle-question-mark', 'Help', () => go('/help')),
      mi('sparkles', 'What’s new', showWhatsNew),
      h('div.shell-menu-sep', { role: 'separator' }),
      mi('log-out', signOutLabel, onSignOut));
    const phone = anchor === meSmall;
    menu.classList.toggle('below', phone);
    (phone ? topbar : sidebar.querySelector('.shell-foot')).append(menu);
    anchor.setAttribute('aria-expanded', 'true');
    const focusables = () => [...menu.querySelectorAll('button')];
    focusables()[0].focus();
    function close() {
      if (!menuOpen) return;
      menuOpen = false;
      menu.remove();
      anchor.setAttribute('aria-expanded', 'false');
      document.removeEventListener('pointerdown', outside, true);
      document.removeEventListener('keydown', keys, true);
    }
    function outside(e) { if (!menu.contains(e.target) && !anchor.contains(e.target)) close(); }
    function keys(e) {
      const f = focusables();
      const i = f.indexOf(document.activeElement);
      if (e.key === 'Escape') { e.preventDefault(); close(); anchor.focus(); }
      else if (e.key === 'ArrowDown') { e.preventDefault(); f[(i + 1) % f.length].focus(); }
      else if (e.key === 'ArrowUp') { e.preventDefault(); f[(i - 1 + f.length) % f.length].focus(); }
      else if (e.key === 'Tab') close();
    }
    setTimeout(() => {
      document.addEventListener('pointerdown', outside, true);
      document.addEventListener('keydown', keys, true);
    });
  }
  meBtn.addEventListener('click', () => openMenu(meBtn));
  meSmall.addEventListener('click', () => openMenu(meSmall));

  const demo = meta.demo ? h('div.demo-banner', { role: 'note' }, icon('sparkles'),
    h('span.long', 'Demo mode: you are using a stand-in TrueNAS. Nothing here touches real disks.'),
    h('span.short', 'Demo mode · a stand-in TrueNAS, no real disks')) : null;

  const connText = h('span', 'Lost connection to your NAS, trying again…');
  const connBtn = h('button.small', { type: 'button' }, icon('refresh-cw'), 'Try now');
  const conn = h('div.shell-conn', { role: 'status', hidden: true }, icon('wifi-off'), connText, connBtn);

  const skip = h('a.skip-link', { href: '#content', onclick: (e) => { e.preventDefault(); onSkip(); } }, 'Skip to content');
  const content = h('main#content', { tabindex: '-1' });
  const frame = h('div.frame', sidebar, content);
  const root = h('div.shell' + (meta.demo ? '.demo' : ''), skip, demo, topbar, conn, frame, tabbar);

  let current = '/';
  let unreadTimer = null;
  let stopped = false;
  const api = {
    root, frame,
    get content() { return frame.querySelector(':scope > main') || content; },
    setCurrent(path, page) {
      current = path;
      for (const a of root.querySelectorAll('[data-nav]')) {
        const p = a.dataset.nav;
        const on = p === page.path || p === path;
        if (on) a.setAttribute('aria-current', 'page'); else a.removeAttribute('aria-current');
      }
      const inMore = morePaths.includes(page.path) || page.nav === false;
      moreBtn.classList.toggle('current', inMore && page.path !== '/activity');
      if (path === '/activity') refreshUnread();
    },
    setConnection(state, { onRetry } = {}) {
      conn.hidden = state !== 'offline';
      nasDot.className = 'dot ' + (state === 'offline' ? 'warn' : 'ok');
      nasState.textContent = state === 'offline' ? 'Reconnecting…' : 'Connected';
      connBtn.onclick = onRetry || null;
    },
    setNasName(name) { if (!meta.server && name) nasName.textContent = name; },
    stop() { stopped = true; clearTimeout(unreadTimer); },
  };

  // The bell: unread activity, read every 30 seconds.
  async function refreshUnread() {
    clearTimeout(unreadTimer);
    if (stopped) return;
    try {
      const s = await get('/api/activity/summary');
      const n = Number((s && s.unread) || 0);
      counts.forEach((c) => { c.hidden = !n; c.textContent = n > 99 ? '99+' : String(n); });
      bells.forEach((b) => b.setAttribute('aria-label', n ? `Activity, ${n} unread` : 'Activity'));
    } catch { /* the bell just shows no count */ }
    unreadTimer = setTimeout(refreshUnread, 30000);
  }
  refreshUnread();
  window.addEventListener('openhex:changed', () => { if (root.isConnected) setTimeout(refreshUnread, 1500); });

  // The NAS's own name when OpenHex manages only one box.
  if (!meta.server) get('/api/home').then((d) => api.setNasName(d && d.facts && d.facts.hostname)).catch(() => {});

  return api;
}
