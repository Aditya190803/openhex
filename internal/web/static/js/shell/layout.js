// The app frame: a sidebar on wide screens; a top bar, a bottom tab bar and a
// "More" sheet on phones. Built once after sign-in; navigation only swaps the
// content area and marks the current item.
import { h, get, link, go, icon } from '../ui.js';
import { THEMES, currentTheme, setTheme } from './theme.js';
import { showWhatsNew } from './whatsnew.js';

// Sidebar order: the places people go, a hairline, then the admin places.
// A page with nav that is in neither list goes at the end of the first.
const MAIN = ['/', '/storage', '/shares', '/backup', '/apps', '/vms'];
const ADMIN = ['/people', '/system'];
// Shorter names for the sidebar and tab bar than the page titles.
const LABEL = { '/shares': 'Folders', '/vms': 'VMs' };
// Phone tab bar: the main places, then More.
const TABS = ['/', '/storage', '/shares', '/apps'];

// The OpenHex mark: a hexagon with two drive bays, drawn inline in the
// accent colour of the theme in use. The bays are cut out (even-odd fill), so
// they show the surface behind the mark. img/logo.svg is the same shape with
// white bays, for app icons and the browser tab.
const MARK = 'M28 5.2a8 8 0 0 1 8 0l17.4 10a8 8 0 0 1 4 6.9v19.8a8 8 0 0 1-4 6.9L36 58.8a8 8 0 0 1-8 0l-17.4-10a8 8 0 0 1-4-6.9V22.1a8 8 0 0 1 4-6.9z'
  + 'M21 24.5h22a2.5 2.5 0 0 1 2.5 2.5v3a2.5 2.5 0 0 1-2.5 2.5H21a2.5 2.5 0 0 1-2.5-2.5v-3a2.5 2.5 0 0 1 2.5-2.5z'
  + 'M21 35.5h22a2.5 2.5 0 0 1 2.5 2.5v3a2.5 2.5 0 0 1-2.5 2.5H21a2.5 2.5 0 0 1-2.5-2.5v-3a2.5 2.5 0 0 1 2.5-2.5z'
  + 'M38.2 28.5a1.8 1.8 0 1 0 3.6 0a1.8 1.8 0 1 0-3.6 0zM38.2 39.5a1.8 1.8 0 1 0 3.6 0a1.8 1.8 0 1 0-3.6 0z';
export function logoMark() {
  const NS = 'http://www.w3.org/2000/svg';
  const svg = document.createElementNS(NS, 'svg');
  svg.setAttribute('viewBox', '0 0 64 64');
  svg.setAttribute('class', 'logo-mark');
  svg.setAttribute('aria-hidden', 'true');
  svg.setAttribute('focusable', 'false');
  const p = document.createElementNS(NS, 'path');
  p.setAttribute('fill', 'currentColor');
  p.setAttribute('fill-rule', 'evenodd');
  p.setAttribute('d', MARK);
  svg.append(p);
  return svg;
}

export function initials(name) {
  const parts = String(name || '?').replace(/[_.-]+/g, ' ').trim().split(/\s+/);
  return ((parts[0] || '?')[0] + (parts[1] ? parts[1][0] : (parts[0][1] || ''))).toUpperCase();
}

const isMac = /Mac|iPhone|iPad/.test((navigator.userAgentData && navigator.userAgentData.platform) || navigator.platform || '');
export const searchKeys = isMac ? '⌘K' : 'Ctrl K';

let menuOpen = false;
export function popupOpen() { return menuOpen; }

export function buildShell({ meta, pages, onSignOut, onSearch, onSkip }) {
  const shown = pages.filter((p) => p.nav !== false);
  const byPath = (path) => shown.find((p) => p.path === path) || pages.find((p) => p.path === path);
  const label = (p) => LABEL[p.path] || p.title;
  const many = (meta.servers || []).length > 1;
  const signOutLabel = many ? 'Sign out or switch NAS' : 'Sign out';
  const nasName = h('span.shell-nas-name', meta.server || 'Your NAS');
  const nasState = h('span.shell-nas-state', 'Connected');
  const bells = [];
  const counts = [];

  const mainPaths = [...MAIN.filter((p) => byPath(p) && byPath(p).nav !== false),
    ...shown.map((p) => p.path).filter((p) => !MAIN.includes(p) && !ADMIN.includes(p))];
  const adminPaths = ADMIN.filter((p) => byPath(p) && byPath(p).nav !== false);

  const navLink = (p, text = label(p)) => {
    const a = link(p.path, icon(p.icon || 'circle-question-mark'), h('span', text));
    a.dataset.nav = p.path;
    return a;
  };
  const navList = (paths, name) => h('ul.shell-nav', { 'aria-label': name }, paths.map((path) => h('li', navLink(byPath(path)))));

  const bell = (cls) => {
    const count = h('span.shell-bell-count', { hidden: true });
    const b = link('/activity', icon('bell'), count);
    b.className = 'shell-bell' + (cls ? ' ' + cls : '');
    b.dataset.nav = '/activity';
    b.setAttribute('aria-label', 'Activity');
    b.title = 'Activity';
    bells.push(b); counts.push(count);
    return b;
  };

  const brand = () => h('a.brand', { href: '/', onclick: (e) => { e.preventDefault(); go('/'); } },
    logoMark(), h('span', 'OpenHex'));

  const searchBtn = h('button.shell-search', { type: 'button', onclick: onSearch, 'aria-keyshortcuts': isMac ? 'Meta+K' : 'Control+K' },
    icon('search'), h('span', 'Search'), h('kbd', searchKeys));

  const meBtn = h('button.shell-me', { type: 'button', 'aria-haspopup': 'menu', 'aria-expanded': 'false', 'aria-label': `Account: ${meta.user}` },
    h('span.avatar', { 'aria-hidden': 'true' }, initials(meta.user)),
    h('span.shell-me-name', meta.user),
    icon('ellipsis'));

  const sidebar = h('nav.sidebar', { 'aria-label': 'Main' },
    h('div.shell-top', brand(), bell('')),
    searchBtn,
    h('div.shell-navs', navList(mainPaths, 'Places'), adminPaths.length ? navList(adminPaths, 'Manage') : null),
    h('div.shell-foot',
      h('div.shell-nas', h('span.shell-nas-ico', { 'aria-hidden': 'true' }, icon('server')),
        h('span.shell-nas-text', nasName, h('span.shell-nas-state-row', h('span.shell-nas-dot', { 'aria-hidden': 'true' }), nasState))),
      meBtn));

  // Phone: top bar and bottom tabs.
  const meSmall = h('button.shell-me-small', { type: 'button', 'aria-haspopup': 'menu', 'aria-expanded': 'false', 'aria-label': `Account: ${meta.user}` },
    h('span.avatar', { 'aria-hidden': 'true' }, initials(meta.user)));
  const topbar = h('header.shell-topbar',
    brand(),
    h('div.shell-topbar-actions',
      h('button.shell-topbar-btn', { type: 'button', 'aria-label': 'Search', onclick: onSearch }, icon('search')),
      bell('shell-topbar-btn'), meSmall));
  const moreBtn = h('button.shell-tab', { type: 'button', 'aria-haspopup': 'dialog' }, icon('ellipsis'), h('span', 'More'));
  const tabbar = h('nav.shell-tabbar', { 'aria-label': 'Main' },
    TABS.map((path) => {
      const p = byPath(path);
      if (!p) return null;
      const a = navLink(p);
      a.classList.add('shell-tab');
      return a;
    }),
    moreBtn);
  const morePaths = [...mainPaths, ...adminPaths].filter((p) => !TABS.includes(p));

  moreBtn.addEventListener('click', () => openMore());
  function openMore() {
    const close = () => { dlg.close(); dlg.remove(); };
    const item = (path, text, ic) => {
      const a = link(path, icon(ic), h('span', text), icon('chevron-right'));
      a.addEventListener('click', close);
      if (current === path || (path !== '/' && current.startsWith(path + '/'))) a.setAttribute('aria-current', 'page');
      return h('li', a);
    };
    const dlg = h('dialog.shell-sheet', { 'aria-labelledby': 'shell-sheet-title' },
      h('div.shell-sheet-head', h('h2#shell-sheet-title', 'More'),
        h('button.shell-topbar-btn', { type: 'button', 'aria-label': 'Close', onclick: close }, icon('x'))),
      h('nav', { 'aria-label': 'More places' },
        h('ul.shell-sheet-list', morePaths.map((p) => { const pg = byPath(p); return item(p, label(pg), pg.icon); })),
        h('ul.shell-sheet-list', item('/activity', 'Activity', 'bell'), item('/help', 'Help', 'circle-question-mark'))));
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
    t.label));
    const mi = (text, fn, ic) => h('button.shell-menu-item', { type: 'button', role: 'menuitem', onclick: () => { close(); fn(); } }, ic ? icon(ic) : null, h('span', text));
    const menu = h('div.shell-menu', { role: 'menu', 'aria-label': 'Account' },
      h('div.shell-menu-who', h('span.avatar', { 'aria-hidden': 'true' }, initials(meta.user)),
        h('span.shell-menu-who-text', h('strong', meta.user), h('span', `Signed in to ${meta.server || nasName.textContent || 'your NAS'}`))),
      mi('My account', () => go('/people/me'), 'user'),
      h('div.shell-menu-theme', h('span', { id: 'shell-theme-label' }, 'Theme'),
        h('div.shell-theme', { role: 'group', 'aria-labelledby': 'shell-theme-label' }, themeBtns)),
      h('div.shell-menu-sep', { role: 'separator' }),
      mi('Help', () => go('/help'), 'circle-question-mark'),
      mi('What’s new', showWhatsNew, 'sparkles'),
      h('div.shell-menu-sep', { role: 'separator' }),
      mi(signOutLabel, onSignOut, 'log-out'));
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

  const demo = meta.demo ? h('div.demo-banner', { role: 'note' },
    h('span.long', 'Demo mode. This is a stand-in TrueNAS; nothing here touches real disks.'),
    h('span.short', 'Demo mode: no real disks')) : null;

  const connText = h('span', 'Lost connection to your NAS. Trying again…');
  const connBtn = h('button.small', { type: 'button' }, 'Try now');
  const conn = h('div.shell-conn', { role: 'status', hidden: true }, h('span.dot.warn', { 'aria-hidden': 'true' }), connText, connBtn);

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
      const off = state === 'offline';
      conn.hidden = !off;
      sidebar.querySelector('.shell-nas').classList.toggle('offline', off);
      nasState.textContent = off ? 'Reconnecting…' : 'Connected';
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
      bells.forEach((b) => { const t = n ? `Activity, ${n} unread` : 'Activity'; b.setAttribute('aria-label', t); b.title = t; });
    } catch { /* the bell just shows no count */ }
    unreadTimer = setTimeout(refreshUnread, 30000);
  }
  refreshUnread();
  window.addEventListener('openhex:changed', () => { if (root.isConnected) setTimeout(refreshUnread, 1500); });

  // The NAS's own name when OpenHex manages only one box.
  if (!meta.server) get('/api/home').then((d) => api.setNasName(d && d.facts && d.facts.hostname)).catch(() => {});

  return api;
}
