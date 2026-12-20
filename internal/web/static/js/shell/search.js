// Search everything: a command palette (Ctrl K / ⌘ K) over pages, settings
// sections, help, and the NAS's own things from the existing list APIs.
import { h, get, go, bytes, pill, localGet, localSet, icon } from '../ui.js';
import { ARTICLES } from './help-content.js';

const enc = encodeURIComponent;
const RECENT_KEY = 'openhex.recent';

// Pages and their parts, with words people may type for them.
const PAGES = [
  { title: 'Home', href: '/', icon: 'house', kw: 'overview dashboard start' },
  { title: 'Storage', href: '/storage', icon: 'hard-drive', kw: 'pools disks space capacity' },
  { title: 'All disks', sub: 'Storage', href: '/storage/disks', icon: 'hard-drive', kw: 'drives health smart temperature' },
  { title: 'Shared folders', href: '/shares', icon: 'folder-open', kw: 'shares smb nfs network files' },
  { title: 'Backups', href: '/backup', icon: 'history', kw: 'backup snapshots protection' },
  { title: 'Undo points', sub: 'Backups', href: '/backup/undo', icon: 'undo-2', kw: 'snapshots rollback restore schedule' },
  { title: 'Back up to a friend’s NAS', sub: 'Backups', href: '/backup/buddy', icon: 'server', kw: 'buddy replication offsite remote' },
  { title: 'Copy to another pool', sub: 'Backups', href: '/backup/local', icon: 'hard-drive', kw: 'local replication usb' },
  { title: 'Get files back', sub: 'Backups', href: '/backup/restore', icon: 'rotate-ccw', kw: 'restore recover' },
  { title: 'Be someone’s backup buddy', sub: 'Backups', href: '/backup/host', icon: 'hand-helping', kw: 'host receive' },
  { title: 'Bring files over', sub: 'Backups', href: '/backup/import', icon: 'folder-input', kw: 'import rsync migrate copy' },
  { title: 'Apps', href: '/apps', icon: 'layout-grid', kw: 'applications docker installed' },
  { title: 'App catalog', sub: 'Apps', href: '/apps/catalog', icon: 'package', kw: 'catalog store install browse' },
  { title: 'Custom app', sub: 'Apps', href: '/apps/custom', icon: 'code', kw: 'docker compose yaml' },
  { title: 'Remote access', sub: 'Apps', href: '/apps/remote', icon: 'globe', kw: 'tailscale wireguard vpn away' },
  { title: 'Virtual machines', href: '/vms', icon: 'monitor', kw: 'vm virtualization containers' },
  { title: 'New virtual machine', sub: 'Virtual machines', href: '/vms/new', icon: 'plus', kw: 'create vm iso' },
  { title: 'People', href: '/people', icon: 'users', kw: 'users accounts' },
  { title: 'Groups', sub: 'People', href: '/people/groups', icon: 'users-round', kw: 'group family' },
  { title: 'My account', sub: 'People', href: '/people/me', icon: 'user', kw: 'password two-step 2fa profile me' },
  { title: 'Activity', href: '/activity', icon: 'bell', kw: 'notifications events history log alerts' },
  { title: 'Settings', href: '/system', icon: 'settings', kw: 'system preferences' },
  { title: 'Help', href: '/help', icon: 'circle-question-mark', kw: 'guide how support docs' },
];

const SETTINGS = [
  { title: 'General', href: '/system/general', icon: 'settings', kw: 'name hostname time zone clock language' },
  { title: 'Network', href: '/system/network', icon: 'network', kw: 'ip address dhcp static ethernet dns gateway' },
  { title: 'Updates', href: '/system/updates', icon: 'refresh-cw', kw: 'upgrade version truenas release' },
  { title: 'Services', href: '/system/services', icon: 'toggle-left', kw: 'smb nfs ssh file sharing on off' },
  { title: 'Battery backup (UPS)', href: '/system/ups', icon: 'battery-charging', kw: 'ups power outage battery' },
  { title: 'Alerts', href: '/system/alerts', icon: 'triangle-alert', kw: 'warnings problems dismiss' },
  { title: 'Email alerts', href: '/system/email', icon: 'mail', kw: 'smtp email notifications' },
  { title: 'Settings backup', href: '/system/backup', icon: 'download', kw: 'config file export save configuration' },
  { title: 'Restart or shut down', href: '/system/power', icon: 'power', kw: 'reboot shutdown power off' },
  { title: 'About this NAS', href: '/system/about', icon: 'info', kw: 'version hardware cpu memory model' },
].map((s) => ({ ...s, sub: 'Settings' }));

const HELP = ARTICLES.map((a) => ({ title: a.title, sub: 'Help', href: `/help/${a.id}`, icon: 'book-open', kw: `${a.summary} ${a.keywords}` }));

// A status word shows on a result only when something needs a look.
const needsLook = (st, level) => (st && ['warn', 'bad'].includes(level) ? { text: st, tone: level } : null);
const plural = (n, one, many) => `${n} ${n === 1 ? one : many}`;
const kinds = { buddy: 'Backup to a friend’s NAS', local: 'Copy to another pool', restore: 'Getting files back' };

// The NAS's own things. Each source maps a list API reply to results.
const SOURCES = [
  { group: 'Pools', url: '/api/storage/pools', map: (d) => (Array.isArray(d) ? d : []).map((p) => ({
    title: p.name, sub: `Pool with ${bytes(p.free)} free`,
    icon: 'database', href: `/storage/pools/${enc(p.name)}`, kw: 'pool', status: needsLook(p.health && p.health.title, p.health && p.health.level) })) },
  { group: 'Disks', url: '/api/storage/disks', map: (d) => (Array.isArray(d) ? d : []).map((x) => ({
    title: x.name, sub: [`${bytes(x.size)} ${x.type === 'SSD' ? 'SSD' : 'hard drive'}`, x.model, x.pool ? `in ${x.pool}` : 'not in a pool'].filter(Boolean).join(', '),
    icon: 'hard-drive', href: `/storage/disks/${enc(x.name)}`, kw: `disk ${x.serial || ''} ${x.model || ''}`, status: needsLook(x.verdict && x.verdict.title, x.verdict && x.verdict.level) })) },
  { group: 'Shared folders', url: '/api/shares', map: (d) => ((d && d.shares) || []).map((s) => ({
    title: s.name, sub: s.dataset || s.path || 'Shared folder', icon: 'folder-open', href: `/shares/${enc(s.name)}`, kw: `share folder ${s.description || ''}` })) },
  { group: 'People', url: '/api/people', map: (d) => [
    ...((d && d.people) || []).map((p) => ({ title: p.full_name || p.username, sub: [p.username, p.admin ? 'administrator' : '', p.locked ? 'locked' : ''].filter(Boolean).join(', '),
      icon: 'user', href: `/people/person/${enc(p.username)}`, kw: `person user ${p.username} ${p.email || ''}` })),
    ...((d && d.groups) || []).map((g) => ({ title: g.name, sub: `Group of ${plural((g.members || []).length, 'person', 'people')}`,
      icon: 'users-round', href: '/people/groups', kw: 'group' })),
  ] },
  { group: 'Apps', url: '/api/apps', map: (d) => ((d && d.apps) || []).map((a) => ({
    title: a.title || a.name, sub: a.status && a.status.text && !['warn', 'bad'].includes(a.status.tone) ? `Installed app, ${a.status.text.toLowerCase()}` : 'Installed app', icon: 'layout-grid',
    app: a.name, href: `/apps/installed/${enc(a.name)}`, kw: `app ${a.name}`, status: needsLook(a.status && a.status.text, a.status && a.status.tone) })) },
  { group: 'App catalog', url: '/api/apps/catalog', limit: 4, map: (d) => ((d && d.apps) || []).filter((a) => !a.installed).map((a) => ({
    title: a.title || a.name, sub: a.description || 'From the catalog', icon: 'package', app: a.name, href: `/apps/catalog/${enc(a.name)}`,
    kw: `${a.name} ${(a.tags || []).join(' ')} ${(a.categories || []).join(' ')}`, boost: a.popular ? 5 : 0 })) },
  { group: 'Virtual machines', url: '/api/vms', map: (d) => [
    ...((d && d.vms) || []).map((v) => ({ title: v.name, sub: `Virtual machine, ${String(v.state_text || v.state || '').toLowerCase()}`.replace(/, $/, ''), icon: 'monitor', href: `/vms/${v.id}`,
      kw: `vm ${v.description || ''}` })),
    ...((d && d.containers) || []).map((c) => ({ title: c.name, sub: 'Container', icon: 'container', href: '/vms', kw: 'container' })),
  ] },
  { group: 'Backup plans', url: '/api/backup/plans', map: (d) => ((d && d.plans) || []).map((p) => ({
    title: p.name || (p.folders || []).join(', '), sub: kinds[p.kind] || 'Backup plan',
    icon: 'history', href: `/backup/${p.kind === 'local' ? 'local' : p.kind === 'restore' ? 'restore' : 'buddy'}`, kw: `backup plan ${(p.folders || []).join(' ')} ${p.target || ''}`,
    status: needsLook(p.health && p.health.title, p.health && p.health.level) })) },
];

// Data is fetched when the palette opens and kept for a minute.
let cache = { at: 0, groups: {}, pending: null };
function loadSources(onPart) {
  if (Date.now() - cache.at < 60000 && !cache.pending) return Promise.resolve();
  if (cache.pending) return cache.pending;
  cache.at = Date.now();
  cache.pending = Promise.all(SOURCES.map(async (s) => {
    try { cache.groups[s.group] = s.map(await get(s.url)); } catch { cache.groups[s.group] = cache.groups[s.group] || []; }
    onPart();
  })).finally(() => { cache.pending = null; });
  return cache.pending;
}
window.addEventListener('openhex:changed', () => { cache.at = 0; });

const norm = (s) => String(s || '').toLowerCase().normalize('NFD').replace(/[\u0300-\u036f]/g, '');

const escRe = (w) => w.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
const wordStart = (text, w) => new RegExp(`(^|[\\s\\-_/.(,@])${escRe(w)}`).test(text);

// Higher is better; 0 means no match. Every word typed must match somewhere.
function score(item, words) {
  const t = norm(item.title);
  const rest = norm(`${item.sub || ''} ${item.kw || ''}`);
  let total = 0;
  for (const w of words) {
    let s = 0;
    if (t === w) s = 100;
    else if (t.startsWith(w)) s = 80;
    else if (wordStart(t, w)) s = 60;
    else if (t.includes(w)) s = 40;
    // Short words match titles only; longer ones also the description and keywords.
    else if (w.length >= 3 && wordStart(rest, w)) s = 15;
    if (!s) return 0;
    total += s;
  }
  return total + (item.boost || 0);
}

function rank(list, words, limit) {
  return list.map((it) => [score(it, words), it]).filter(([s]) => s > 0)
    .sort((a, b) => b[0] - a[0] || a[1].title.localeCompare(b[1].title)).slice(0, limit).map(([, it]) => it);
}

function highlight(text, words) {
  const t = String(text);
  const n = norm(t);
  let best = null;
  for (const w of words) { const i = n.indexOf(w); if (i >= 0 && (!best || w.length > best[1])) best = [i, w.length]; }
  if (!best) return t;
  return [t.slice(0, best[0]), h('mark', t.slice(best[0], best[0] + best[1])), t.slice(best[0] + best[1])];
}

// Older versions kept "A · B" lines; show them as "A, B".
function recent() {
  return (localGet(RECENT_KEY, []) || []).filter((r) => r && r.href && r.title).slice(0, 6)
    .map((r) => ({ ...r, sub: String(r.sub || '').replace(/ · /g, ', ') }));
}
function remember(it) {
  const list = recent().filter((r) => r.href !== it.href);
  list.unshift({ title: it.title, sub: it.sub || '', href: it.href, icon: it.icon });
  localSet(RECENT_KEY, list.slice(0, 6));
}

let openDialog = null;
// App marks come from the apps area, loaded the first time search opens.
let appIcon = null;
let appIconLoad = null;
export function searchOpen() { return !!openDialog; }

export function openSearch() {
  if (openDialog) { openDialog.querySelector('input').focus(); return; }
  if (!appIconLoad) appIconLoad = import('../pages/apps/icons.js').then((m) => { appIcon = m.appIcon || null; }).catch(() => {});
  const input = h('input.shell-pal-input', { type: 'search', role: 'combobox', 'aria-expanded': 'true', 'aria-controls': 'shell-pal-list',
    'aria-autocomplete': 'list', 'aria-label': 'Search OpenHex', placeholder: 'Search pages, settings, folders and apps', autocomplete: 'off', spellcheck: 'false' });
  const list = h('div.shell-pal-list#shell-pal-list', { role: 'listbox', 'aria-label': 'Results' });
  const status = h('div.shell-pal-status', { role: 'status', 'aria-live': 'polite' });
  const esc = h('button.shell-pal-esc', { type: 'button', 'aria-label': 'Close search' }, icon('x'));
  const dlg = h('dialog.shell-pal', { 'aria-label': 'Search' },
    h('div.shell-pal-bar', icon('search'), input, esc), list,
    h('div.shell-pal-foot', status, h('span.shell-pal-keys', 'Arrow keys to move, Enter to open, Esc to close')));
  let items = [];
  let active = 0;
  let loadingData = true;

  const close = () => { if (!openDialog) return; openDialog = null; dlg.close(); dlg.remove(); };
  const choose = (it) => { if (!it) return; remember(it); close(); go(it.href); };
  const setActive = (i) => {
    if (!items.length) { input.removeAttribute('aria-activedescendant'); return; }
    active = (i + items.length) % items.length;
    list.querySelectorAll('[role=option]').forEach((o, n) => o.setAttribute('aria-selected', String(n === active)));
    const opt = list.querySelector(`#shell-opt-${active}`);
    if (opt) { input.setAttribute('aria-activedescendant', opt.id); opt.scrollIntoView({ block: 'nearest' }); }
  };

  const draw = () => {
    const q = norm(input.value.trim());
    const words = q.split(/\s+/).filter(Boolean);
    let groups;
    if (!words.length) {
      const r = recent();
      groups = [r.length ? ['Recent', r] : null, ['Go to', PAGES.filter((p) => !p.sub)]].filter(Boolean);
    } else {
      groups = [
        ['Pages', rank(PAGES, words, 5)],
        ['Settings', rank(SETTINGS, words, 4)],
        ...SOURCES.map((s) => [s.group, rank(cache.groups[s.group] || [], words, s.limit || 5)]),
        ['Help', rank(HELP, words, 3)],
      ].filter(([, its]) => its.length);
    }
    items = [];
    const nodes = groups.map(([name, its], g) => h('div.shell-pal-group', { role: 'group', 'aria-labelledby': `shell-grp-${g}` },
      h('div.shell-pal-label', { id: `shell-grp-${g}` }, name),
      its.map((it) => {
        const n = items.length;
        items.push(it);
        return h('div.shell-pal-opt', { role: 'option', id: `shell-opt-${n}`, 'aria-selected': 'false',
          onclick: () => choose(it), onmousemove: () => { if (active !== n) setActive(n); } },
        it.app && appIcon ? h('span.shell-pal-ico.app', appIcon(it.app, it.title)) : h('span.shell-pal-ico', icon(it.icon || 'circle-dot')),
        h('span.shell-pal-text', h('span.shell-pal-title', highlight(it.title, words)), it.sub ? h('span.shell-pal-sub', it.sub) : null),
        it.status ? pill(it.status.text, it.status.tone) : null);
      })));
    list.replaceChildren(...nodes);
    if (!items.length) {
      list.append(h('div.shell-pal-none', h('strong', `Nothing found for “${input.value.trim()}”`),
        h('p', loadingData ? 'Still looking through your NAS…' : 'Try another word, or look in Help.')));
    }
    status.textContent = loadingData && words.length ? 'Looking through your NAS…' : words.length ? `${items.length} ${items.length === 1 ? 'result' : 'results'}` : '';
    setActive(0);
  };

  input.addEventListener('input', draw);
  input.addEventListener('keydown', (e) => {
    if (e.key === 'ArrowDown') { e.preventDefault(); setActive(active + 1); }
    else if (e.key === 'ArrowUp') { e.preventDefault(); setActive(active - 1); }
    else if (e.key === 'Home' && e.ctrlKey) { e.preventDefault(); setActive(0); }
    else if (e.key === 'End' && e.ctrlKey) { e.preventDefault(); setActive(items.length - 1); }
    else if (e.key === 'Enter') { e.preventDefault(); choose(items[active]); }
  });
  esc.addEventListener('click', close);
  dlg.addEventListener('close', () => { if (openDialog) { openDialog = null; dlg.remove(); } });
  dlg.addEventListener('click', (e) => { if (e.target === dlg) close(); }); // a click on the backdrop
  document.body.append(dlg);
  dlg.showModal();
  openDialog = dlg;
  input.focus();
  draw();
  appIconLoad.then(() => { if (openDialog === dlg && input.value.trim()) draw(); });
  loadSources(() => { if (openDialog === dlg && input.value.trim()) draw(); }).then(() => { loadingData = false; if (openDialog === dlg) draw(); });
}
