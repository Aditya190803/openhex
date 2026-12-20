// Home page: is everything all right, and what is on the NAS. The reference
// page for DESIGN.md v4. It reads everything from GET /api/home, the apps'
// web addresses from GET /api/apps, starts the "last hour" charts from
// GET /api/home/history and, while the page is visible, adds live numbers
// from GET /api/home/stats every few seconds. Recent activity comes from
// GET /api/activity. Cards can be hidden with Customize (prefs key
// "home.hidden"); each problem shows once: in the attention card, or as a
// note from TrueNAS, never both.
//
// Layout: the NAS's name with its status badge; the attention card; then a
// two-column grid: Storage and System, Apps (both columns), Recent activity
// and Virtual machines, notes and battery backup; About this NAS at the end.
import * as ui from '../ui.js';
import { h, mount, get, post, link, bytes, action, toast, icon, percent, dateTime, card, badge, list, listRow, stat, openMenu } from '../ui.js';
import { activityRow, detailsBox } from './activity.js';
import { appIcon } from './apps/icons.js';
import { encryptionRoots, lockedNotice } from './storage/encryption.js';

const POLL_MS = 4000;
const SPAN_S = 3600; // the charts show the last hour
const APPS_SHOWN = 16; // launcher tiles before "and N more"
let timer = null;

const healthTone = { good: 'ok', attention: 'warn', failing: 'bad' };
const NS = 'http://www.w3.org/2000/svg';

// The home cards, in page order, for Customize: id (the stored pref) and label.
export const CARDS = [
  ['attention', 'Things that need a look'],
  ['alerts', 'Notes from TrueNAS'],
  ['storage', 'Storage'],
  ['stats', 'System'],
  ['apps', 'Apps'],
  ['activity', 'Recent activity'],
  ['vms', 'Virtual machines'],
  ['ups', 'Battery backup'],
  ['about', 'About this NAS'],
];

// Prefs live on the NAS (ui.prefs); this browser's storage is the fallback.
const prefs = {
  get(key, fallback) {
    try { if (ui.prefs && typeof ui.prefs.get === 'function') return ui.prefs.get(key, fallback); } catch { /* fall back */ }
    try { const v = localStorage.getItem('openhex.pref.' + key); return v === null ? fallback : JSON.parse(v); } catch { return fallback; }
  },
  async set(key, value) {
    if (ui.prefs && typeof ui.prefs.set === 'function') { await ui.prefs.set(key, value); return; }
    try { localStorage.setItem('openhex.pref.' + key, JSON.stringify(value)); } catch { /* private mode */ }
  },
};
// "services" was one card for apps and virtual machines before they split.
const hiddenCards = () => {
  const v = prefs.get('home.hidden', []);
  const list = Array.isArray(v) ? v.slice() : [];
  if (list.includes('services')) list.push('apps', 'vms');
  return list.filter((x) => x !== 'services');
};

function svg(tag, attrs, ...kids) {
  const el = document.createElementNS(NS, tag);
  for (const [k, v] of Object.entries(attrs || {})) el.setAttribute(k, v);
  el.append(...kids);
  return el;
}

// A card Customize can hide.
function slot(id, node, cls) {
  if (!node) return null;
  node.dataset.card = id;
  if (cls) node.classList.add(...cls.split(' '));
  return node;
}

function applyHidden(root, hidden = new Set(hiddenCards())) {
  for (const el of root.querySelectorAll('[data-card]')) el.hidden = hidden.has(el.dataset.card);
  // A pair in the grid whose partner is hidden takes the whole row.
  // The right-hand column of small cards counts as hidden when all of them are.
  for (const side of root.querySelectorAll('.home-side')) side.hidden = ![...side.children].some((c) => !c.hidden);
  const grid = root.querySelector('.home-grid');
  if (grid) {
    const shown = [...grid.children].filter((c) => !c.hidden);
    let col = 0;
    for (const c of shown) {
      c.classList.remove('home-alone');
      if (c.classList.contains('span-2')) { col = 0; continue; }
      const next = shown[shown.indexOf(c) + 1];
      if (col === 0 && (!next || next.classList.contains('span-2'))) c.classList.add('home-alone');
      col = col === 0 ? 1 : 0;
    }
  }
}

// "3 days", "5 hours": the largest whole unit, for the line under the title.
function onFor(sec) {
  const s = Math.max(0, Math.floor(sec || 0));
  const [n, w] = s >= 86400 ? [Math.floor(s / 86400), 'day'] : s >= 3600 ? [Math.floor(s / 3600), 'hour'] : [Math.max(1, Math.floor(s / 60)), 'minute'];
  return `${n} ${w}${n === 1 ? '' : 's'}`;
}
// "3 days, 1 hour" for About.
function uptimeLong(sec) {
  const s = Math.max(0, Math.floor(sec || 0));
  const d = Math.floor(s / 86400); const hr = Math.floor((s % 86400) / 3600); const m = Math.floor((s % 3600) / 60);
  const part = (n, w) => `${n} ${w}${n === 1 ? '' : 's'}`;
  if (d) return hr ? `${part(d, 'day')}, ${part(hr, 'hour')}` : part(d, 'day');
  if (hr) return m ? `${part(hr, 'hour')}, ${part(m, 'minute')}` : part(hr, 'hour');
  return part(m, 'minute');
}
const rate = (n) => (n === null || n === undefined ? '–' : `${bytes(n)}/s`);
const plural = (n, one, many) => `${n} ${n === 1 ? one : many}`;

// "Runs TrueNAS 25.10.9, on for 3 days".
function factsLine(f) {
  const parts = [];
  if (f.version) parts.push(`Runs TrueNAS ${f.version}`);
  if (f.uptime_seconds) parts.push(parts.length ? `on for ${onFor(f.uptime_seconds)}` : `On for ${onFor(f.uptime_seconds)}`);
  return parts.join(', ');
}

// The one status badge beside the NAS's name.
function statusBadge(d) {
  const n = groupAttention(d.attention || []).length;
  if (!n) return badge('ok', 'Healthy');
  const bad = (d.attention || []).some((a) => a.tone === 'bad');
  return badge(bad ? 'bad' : 'warn', n === 1 ? '1 thing needs a look' : `${n} things need a look`);
}

export default {
  path: '/',
  title: 'Home',
  icon: 'house',
  nav: true,
  async render(el, ctx) {
    if (timer) { clearTimeout(timer); timer = null; }
    const [d, history, appsList] = await Promise.all([
      get('/api/home'),
      get(`/api/home/history?minutes=${SPAN_S / 60}`).catch(() => null),
      get('/api/apps').catch(() => null),
    ]);
    const refresh = () => (ctx && ctx.refresh ? ctx.refresh() : this.render(el, ctx));
    const f = d.facts || {};
    const sys = systemCard(d.stats, history);

    const page = h('div.home-page');
    // Locked (encrypted) pools and folders, each with its Unlock button.
    const lockedBox = h('div.home-locked');
    encryptionRoots().then((roots) => mount(lockedBox, roots.filter((r) => r.locked).map((r) => lockedNotice(r, refresh))));
    const panel = customisePanel(page);
    const customise = h('button.home-customise-btn', { type: 'button', 'aria-expanded': 'false', 'aria-controls': 'home-customise',
      onclick: () => {
        const open = panel.hidden;
        panel.hidden = !open;
        customise.setAttribute('aria-expanded', String(open));
        if (open) panel.querySelector('input')?.focus();
      } }, icon('sliders-horizontal'), 'Customize');

    mount(page,
      ui.pageHead({ title: f.hostname || 'Your NAS', badges: [statusBadge(d)], text: factsLine(f) || d.headline, actions: [customise] }),
      panel,
      d.problems && d.problems.length ? ui.notice('warn', `Some details could not be read just now: ${d.problems.join(', ')}. The rest is up to date.`) : null,
      lockedBox,
      slot('attention', attentionCard(d.attention || [], refresh)),
      h('div.grid.stretch.home-grid',
        slot('storage', storageCard(d)),
        slot('stats', sys.el),
        slot('apps', appsCard(d, appsList), 'span-2'),
        slot('activity', activityCard()),
        h('div.home-side',
          slot('vms', vmsCard(d)),
          slot('alerts', notesCard(d.notes || [], refresh)),
          slot('ups', upsCard(d.ups))),
        slot('about', aboutCard(d), 'span-2')));
    applyHidden(page);
    mount(el, page);
    loadActivity(page);

    // Live numbers while the page is visible.
    const tick = async () => {
      timer = null;
      if (!el.isConnected) return;
      if (!document.hidden) {
        try { sys.update(await get('/api/home/stats')); } catch { /* keep the last numbers */ }
      }
      if (el.isConnected) timer = setTimeout(tick, POLL_MS);
    };
    timer = setTimeout(tick, 1500);
  },
};

// ---- customize ----

function customisePanel(page) {
  const hidden = new Set(hiddenCards());
  const save = async () => {
    const ids = CARDS.map((c) => c[0]).filter((id) => hidden.has(id));
    applyHidden(page, hidden);
    try { await prefs.set('home.hidden', ids); } catch (err) { toast(err.message, 'error'); }
  };
  const rows = CARDS.map(([id, label]) => {
    const input = h('input', { type: 'checkbox', name: `show-${id}`, checked: !hidden.has(id) });
    input.addEventListener('change', () => {
      if (input.checked) hidden.delete(id); else hidden.add(id);
      save();
    });
    return h('label.home-cust-row', input, h('span', label));
  });
  const close = () => {
    panel.hidden = true;
    const b = page.querySelector('.home-customise-btn');
    if (b) { b.setAttribute('aria-expanded', 'false'); b.focus(); }
  };
  const panel = card({ title: 'Show on Home', sub: 'Hidden cards stay hidden in any browser you sign in from.', id: 'home-customise', cls: 'home-customise',
    foot: [
      h('button', { type: 'button', onclick: () => {
        hidden.clear();
        for (const i of panel.querySelectorAll('input[type=checkbox]')) i.checked = true;
        save();
      } }, 'Show all'),
      h('button.primary', { type: 'button', onclick: close }, 'Done')] },
  h('fieldset.home-cust-set', h('legend.sr-only', 'Show on Home'), h('div.home-cust-grid', rows)));
  panel.hidden = true;
  panel.setAttribute('aria-label', 'Customize the home page');
  panel.addEventListener('keydown', (e) => { if (e.key === 'Escape') close(); });
  return panel;
}

// ---- things that need a look ----

async function dismissAlert(id, refresh) {
  await post(`/api/system/alerts/${encodeURIComponent(id)}/dismiss`);
  toast('Alert dismissed. You can bring it back from Activity.', 'ok', { action: { label: 'Undo', run: async () => {
    await post(`/api/system/alerts/${encodeURIComponent(id)}/restore`);
    refresh();
  } } });
  refresh();
}

async function dismissAll(ids, refresh) {
  if (ids.length === 1) return dismissAlert(ids[0], refresh);
  for (const id of ids) await post(`/api/system/alerts/${encodeURIComponent(id)}/dismiss`);
  toast(`${ids.length} alerts dismissed. You can bring them back from Activity.`, 'ok', { action: { label: 'Undo', run: async () => {
    for (const id of ids) await post(`/api/system/alerts/${encodeURIComponent(id)}/restore`);
    refresh();
  } } });
  refresh();
}

// What the fix button says, from where it goes.
function fixLabel(path) {
  const p = String(path || '');
  const tail = decodeURIComponent(p.split('/').filter(Boolean).pop() || '');
  const named = tail && tail.length <= 14 ? ` ${tail}` : '';
  if (p.startsWith('/storage/disks/')) return `Open disk${named}`;
  if (p.startsWith('/storage/pools/')) return `Open pool${named}`;
  if (p.startsWith('/storage')) return 'Open storage';
  if (p.startsWith('/setup')) return 'Set up storage';
  if (p.startsWith('/system/network')) return 'Open network settings';
  if (p.startsWith('/system/updates')) return 'Open updates';
  if (p.startsWith('/system/ups')) return 'Open UPS settings';
  if (p.startsWith('/system/alerts')) return 'Open alerts';
  if (p.startsWith('/system')) return 'Open settings';
  if (p.startsWith('/backup')) return 'Open backups';
  if (p.startsWith('/apps')) return 'Open apps';
  if (p.startsWith('/vms')) return 'Open virtual machines';
  if (p.startsWith('/shares')) return 'Open shared folders';
  if (p.startsWith('/people')) return 'Open people';
  return 'Open';
}

const buttonLink = (href, text, cls = '') => { const a = link(href, text); a.className = 'button small' + (cls ? ' ' + cls : ''); return a; };

// The same problem raised several times (one per folder, say) shows once,
// with a count. A long list shows the first few and a button for the rest.
const ATT_SHOWN = 5;
let attOpen = false;

function groupAttention(items) {
  const groups = new Map();
  for (const a of items) {
    const key = `${a.text}\u0000${a.hint || ''}\u0000${a.link || ''}`;
    if (!groups.has(key)) groups.set(key, { ...a, ids: [], count: 0 });
    const g = groups.get(key);
    g.count++;
    if (a.alert_id) g.ids.push(a.alert_id);
    if (a.tone === 'bad') g.tone = 'bad';
  }
  return [...groups.values()];
}

// One row: a status icon, the problem and what to do, then Dismiss and the fix.
function attentionRow(a, refresh, { note = false } = {}) {
  const tone = note ? 'info' : a.tone === 'bad' ? 'bad' : 'warn';
  const glyph = { info: 'info', warn: 'triangle-alert', bad: 'circle-alert' }[tone];
  const ids = note ? [a.id] : (a.ids || []);
  const go = a.link && !(note && a.link === '/system/alerts') ? buttonLink(a.link, fixLabel(a.link)) : null;
  return h('li.home-att.' + tone,
    h('span.home-att-ico', { 'aria-hidden': 'true' }, icon(glyph)),
    h('div.home-att-body',
      h('p.home-att-text', a.text, a.count > 1 ? h('span.home-att-times', ` (${a.count} times)`) : null),
      a.hint ? h('p.home-att-hint', a.hint) : null,
      detailsBox(a.details && a.details !== a.text ? a.details : '', 'home-details')),
    h('div.home-att-actions',
      ids.length ? h('button.small.ghost', { type: 'button', onclick: action(() => (note ? dismissAlert(a.id, refresh) : dismissAll(ids, refresh))) },
        ids.length > 1 ? 'Dismiss all' : 'Dismiss') : null,
      go));
}

function attentionCard(items, refresh) {
  if (!items.length) return null;
  const groups = groupAttention(items);
  const rows = list(groups.slice(0, ATT_SHOWN).map((a) => attentionRow(a, refresh)), { cls: 'home-att-list' });
  const rest = groups.slice(ATT_SHOWN);
  const more = rest.length ? h('button.link.home-att-more', { type: 'button', 'aria-expanded': 'false', onclick: () => { attOpen = !attOpen; paint(); } }) : null;
  const paint = () => {
    if (!more) return;
    rows.querySelectorAll('.home-att-extra').forEach((li) => li.remove());
    if (attOpen) rest.forEach((a) => { const li = attentionRow(a, refresh); li.classList.add('home-att-extra'); rows.append(li); });
    more.setAttribute('aria-expanded', String(attOpen));
    more.textContent = attOpen ? 'Show fewer' : `Show ${rest.length} more`;
  };
  paint();
  const bad = groups.some((g) => g.tone === 'bad');
  const c = card({ title: groups.length === 1 ? 'One thing needs a look' : `${groups.length} things need a look`,
    sub: 'Each one says what to do about it.', cls: 'home-attention' + (bad ? ' bad' : ' warn'), label: 'Things that need a look',
    actions: [link('/activity/problems', 'All problems')], foot: more ? [more] : null }, rows);
  if (more) c.querySelector('.card-foot').classList.add('start');
  return c;
}

function notesCard(notes, refresh) {
  if (!notes.length) return null;
  return card({ title: 'Notes from TrueNAS', sub: plural(notes.length, 'note', 'notes'), cls: 'home-notes',
    actions: [link('/system/alerts', 'All alerts')] },
  list(notes.slice(0, 3).map((a) => attentionRow(a, refresh, { note: true })), { cls: 'home-att-list' }));
}

// ---- storage ----

function storageCard(d) {
  const pools = d.pools || [];
  const actions = [link('/storage', 'Manage')];
  const disks = d.disks;
  let diskLine = null;
  if (disks) {
    // Warm disks are listed with the problems; here a calm summary.
    const warm = disks.warm && disks.warm.length && disks.max_temp !== null && disks.max_temp !== undefined;
    const tone = healthTone[disks.level];
    diskLine = [
      h('span.home-foot-text', icon('hard-drive'),
        h('span', warm ? `${plural(disks.count, 'disk', 'disks')}. The warmest, ${disks.warmest}, is at ${Math.round(disks.max_temp)} °C.` : disks.text)),
      tone && tone !== 'ok' ? badge(tone, tone === 'bad' ? 'Too hot' : 'Warm') : null,
      link('/storage/disks', 'Disks'),
    ];
  }
  if (!pools.length) {
    const body = ui.empty({ icon: 'database', title: d.setup_needed ? 'No storage pool yet' : 'Pools could not be read' },
      d.setup_needed ? 'A pool joins your disks so you can keep files, apps and backups on them. It takes a couple of minutes.'
        : 'Storage details could not be read just now. They will show here when TrueNAS answers.',
      d.setup_needed ? buttonLink('/setup', 'Set up storage', 'primary') : null);
    return card({ title: 'Storage', sub: d.setup_needed ? 'No pool yet' : 'Pools could not be read', actions, cls: 'home-storage', foot: diskLine }, body);
  }
  const size = pools.reduce((s, p) => s + (p.size || 0), 0);
  const free = pools.reduce((s, p) => s + (p.free || 0), 0);
  const used = pools.reduce((s, p) => s + (p.used || 0), 0);
  const top = h('div.home-storage-top',
    stat({ label: 'Free space', value: bytes(free).replace(/ (\S+)$/, ''), unit: `${bytes(free).split(' ').pop()} free`,
      sub: pools.length === 1 ? `of ${bytes(size)} in ${pools[0].name}` : `of ${bytes(size)} across ${pools.length} pools` }),
    h('span.home-storage-pct', `${percent(used, size)}% used`));
  const poolRows = pools.map((p) => h('li.home-pool',
    h('div.home-pool-top',
      link(`/storage/pools/${encodeURIComponent(p.name)}`, p.name),
      badge(healthTone[p.health && p.health.level] || 'neutral', (p.health && p.health.title) || p.status || 'Unknown')),
    ui.meterRow(p.used, p.size, { label: h('span', h('strong', bytes(p.used)), ` of ${bytes(p.size)} used`), right: h('span', `${bytes(p.free)} free`) })));
  const sub = [plural(pools.length, 'pool', 'pools'), disks ? plural(disks.count, 'disk', 'disks') : null].filter(Boolean).join(', ');
  return card({ title: 'Storage', sub, actions, cls: 'home-storage', foot: diskLine }, top, list(poolRows, { cls: 'home-pools' }));
}

// ---- system: processor and memory over the last hour ----

// A small line chart over the last hour with a scale and time labels. The SVG
// stretches to its box; labels are HTML so they never stretch.
function chart(label) {
  const W = 600; const H = 64;
  const ticks = svg('g', {});
  const grid = svg('g', { class: 'home-chart-grid' }, ticks,
    svg('line', { class: 'top', x1: '0', x2: String(W), y1: '0.5', y2: '0.5' }),
    svg('line', { class: 'mid', x1: '0', x2: String(W), y1: String(H / 2), y2: String(H / 2) }),
    svg('line', { class: 'base', x1: '0', x2: String(W), y1: String(H - 0.5), y2: String(H - 0.5) }));
  const layer = svg('g', {});
  const cursor = svg('line', { class: 'home-chart-cursor', y1: '0', y2: String(H), x1: '-10', x2: '-10' });
  const el = svg('svg', { viewBox: `0 0 ${W} ${H}`, preserveAspectRatio: 'none', class: 'home-chart', role: 'img', 'aria-label': label }, grid, layer, cursor);
  let last = { points: [], end: Date.now() / 1000 };
  const draw = (points, top, end) => {
    const start = end - SPAN_S;
    last = { points, end };
    const x = (t) => ((t - start) / SPAN_S) * W;
    const y = (v) => H - 1 - (Math.min(Math.max(0, v), top) / top) * (H - 3);
    ticks.replaceChildren(...quarterHours(end).map((t) => svg('line', { class: 'v', x1: x(t).toFixed(1), x2: x(t).toFixed(1), y1: '0', y2: String(H) })));
    layer.replaceChildren();
    const pts = points.filter((p) => p[0] >= start - 60);
    if (!pts.length) return;
    const d = pts.map((p, i) => `${i ? 'L' : 'M'}${x(p[0]).toFixed(1)} ${y(p[1]).toFixed(1)}`).join(' ');
    layer.append(
      svg('path', { class: 'home-chart-area', d: `${d} L${x(pts[pts.length - 1][0]).toFixed(1)} ${H} L${x(pts[0][0]).toFixed(1)} ${H} Z` }),
      svg('path', { class: 'home-chart-line', d, fill: 'none', 'vector-effect': 'non-scaling-stroke' }));
  };
  // The value nearest to time t, and the cursor drawn there.
  const at = (t) => {
    const cx = ((t - (last.end - SPAN_S)) / SPAN_S) * W;
    cursor.setAttribute('x1', cx.toFixed(1)); cursor.setAttribute('x2', cx.toFixed(1));
    let best = null;
    for (const p of last.points) if (!best || Math.abs(p[0] - t) < Math.abs(best[0] - t)) best = p;
    return best && Math.abs(best[0] - t) < 300 ? best[1] : null;
  };
  const leave = () => { cursor.setAttribute('x1', '-10'); cursor.setAttribute('x2', '-10'); };
  return { el, draw, at, leave };
}

// A round top for a chart's scale: 1, 2 or 5 times a power of ten.
function niceTop(v) {
  if (!(v > 0)) return 1;
  const p = 10 ** Math.floor(Math.log10(v));
  for (const m of [1, 2, 5, 10]) if (v <= m * p) return m * p;
  return 10 * p;
}

const clock = (t) => dateTime(t * 1000, 'time');

// The quarter hours (7:00, 7:15, ...) inside the hour that ends at end.
function quarterHours(end) {
  const out = [];
  const q = 900;
  for (let t = Math.ceil((end - SPAN_S) / q) * q; t < end; t += q) out.push(t);
  return out;
}

function systemCard(stats, history) {
  const hist = { cpu: [], mem: [] };
  let memTotal = (stats && stats.mem_total) || (history && history.mem_total) || 0;
  if (history && history.source === 'live') {
    hist.cpu = (history.cpu || []).slice();
    hist.mem = (history.mem || []).slice();
  }
  const push = (arr, t, v) => {
    if (v === null || v === undefined || isNaN(v)) return;
    if (arr.length && t - arr[arr.length - 1][0] < 2) return;
    arr.push([t, Number(v)]);
    const cut = t - SPAN_S - 60;
    while (arr.length && arr[0][0] < cut) arr.shift();
  };
  const peak = (arr) => arr.reduce((m, p) => Math.max(m, p[1]), 0);
  let now = { cpu: null, mem: null, netIn: null, netOut: null };
  let end = Date.now() / 1000;

  // One half: a stat (label, value, a note) over its chart, its scale and time labels.
  const half = (name, chartLabel) => {
    const value = h('span.stat-value', '–');
    const note = h('span.stat-sub', '');
    const top = h('span.home-chart-top', '');
    const c = chart(chartLabel);
    const axis = h('div.home-chart-axis', { 'aria-hidden': 'true' });
    const el = h('div.home-sys-half',
      h('div.stat', h('span.stat-label', name), value, note),
      h('div.home-chart-box', top, c.el, axis));
    return { el, value, note, top, c, axis };
  };
  const cpu = half('Processor', 'Processor use over the last hour');
  const mem = half('Memory', 'Memory in use over the last hour');
  const halves = [cpu, mem];
  const netIn = h('span.home-net-val', '–');
  const netOut = h('span.home-net-val', '–');
  const source = h('span.home-sys-source', '');

  // Time labels: an hour ago, half an hour ago, now.
  const paintAxis = () => {
    for (const x of halves) {
      x.axis.replaceChildren(h('span', clock(end - SPAN_S)), h('span', clock(end - SPAN_S / 2)), h('span', 'Now'));
    }
  };

  const fill = (c, m, when) => {
    cpu.value.textContent = c === null ? '–' : `${Math.round(c)}%`;
    mem.value.replaceChildren(m === null ? '–' : bytes(m));
    if (when) {
      cpu.note.textContent = `At ${clock(when)}`;
      mem.note.textContent = `At ${clock(when)}`;
    } else {
      cpu.note.textContent = hist.cpu.length ? `Peak ${Math.round(peak(hist.cpu))}% in the last hour` : 'In use now';
      mem.note.textContent = memTotal ? `In use of ${bytes(memTotal)}; spare memory is cache` : 'In use now';
    }
  };

  let pointing = null;
  const render = () => {
    end = Date.now() / 1000;
    const memTop = memTotal || niceTop(peak(hist.mem));
    cpu.c.draw(hist.cpu, 100, end);
    mem.c.draw(hist.mem, memTop, end);
    cpu.top.textContent = '100%';
    mem.top.textContent = bytes(memTop);
    paintAxis();
    if (pointing === null) fill(now.cpu, now.mem);
    netIn.textContent = rate(now.netIn);
    netOut.textContent = rate(now.netOut);
  };

  const body = h('div.home-sys', halves.map((x) => x.el));
  // Pointing at either chart reads both at that time.
  body.addEventListener('pointermove', (e) => {
    const box = e.target.closest && e.target.closest('.home-chart-box');
    if (!box) return;
    const r = box.querySelector('svg').getBoundingClientRect();
    if (!r.width) return;
    const fr = Math.min(1, Math.max(0, (e.clientX - r.left) / r.width));
    const t = end - SPAN_S + fr * SPAN_S;
    pointing = t;
    fill(cpu.c.at(t), mem.c.at(t), t);
    body.classList.add('pointing');
  });
  body.addEventListener('pointerleave', () => {
    pointing = null;
    for (const x of halves) x.c.leave();
    body.classList.remove('pointing');
    fill(now.cpu, now.mem);
  });

  const update = (s) => {
    if (!s) { source.textContent = 'Live numbers are not available right now.'; render(); return; }
    const t = s.at ? new Date(s.at).getTime() / 1000 : Date.now() / 1000;
    if (s.mem_total) memTotal = s.mem_total;
    const has = (v) => v !== null && v !== undefined;
    now = {
      cpu: has(s.cpu) ? s.cpu : null,
      mem: has(s.mem_used) ? s.mem_used : null,
      netIn: has(s.net_in) ? s.net_in : null,
      netOut: has(s.net_in) ? (s.net_out || 0) : null,
    };
    push(hist.cpu, t, now.cpu);
    push(hist.mem, t, now.mem);
    source.textContent = s.source === 'estimate' ? 'TrueNAS reporting is not answering, so the processor number is an estimate.' : '';
    render();
  };
  update(stats);
  const el = card({ title: 'System', sub: 'The last hour. Point at a chart to read an earlier time.', cls: 'home-system',
    actions: [link('/system/about', 'Details')],
    foot: [h('span.home-foot-text', icon('network'), h('span', 'Network')),
      h('span.home-net', h('span.home-net-key.in', { 'aria-hidden': 'true' }), netIn, h('span.home-net-dir', 'in')),
      h('span.home-net', h('span.home-net-key.out', { 'aria-hidden': 'true' }), netOut, h('span.home-net-dir', 'out')),
      source] }, body);
  el.querySelector('.card-foot').classList.add('start');
  return { el, update };
}

// ---- apps: a launcher ----

// The app's own web page, when it is running and has one.
function portalOf(app) {
  if (!app || app.state !== 'RUNNING') return null;
  const p = (app.portals || []).find((x) => x && /^https?:\/\//.test(x.url || ''));
  return p ? p.url : null;
}

function appTile(it, app) {
  const title = (it.title || (app && app.title) || it.name);
  const page = it.link || `/apps/installed/${encodeURIComponent(it.name)}`;
  const url = portalOf(app);
  const running = it.tone === 'ok' || (app && app.state === 'RUNNING');
  const pic = appIcon(it.catalog_app || (app && app.catalog_app) || it.name, title, { size: 'lg' });
  const kids = [pic, h('span.home-app-name', title),
    running ? null : h('span.home-app-state', badge(it.tone || 'neutral', it.text || 'Unknown'))];
  let tile;
  if (url) tile = h('a.home-app', { href: url, target: '_blank', rel: 'noopener noreferrer', title: `Open ${title}` }, kids);
  else { tile = link(page, kids); tile.className = 'home-app'; tile.title = `${title}: app page`; }
  const more = h('button.home-app-more.ghost.icon-btn.small', { type: 'button', 'aria-haspopup': 'menu', 'aria-expanded': 'false', 'aria-label': `More for ${title}`, 'data-tip': 'More' },
    icon('ellipsis'));
  more.addEventListener('click', (e) => {
    e.preventDefault();
    e.stopPropagation();
    openMenu(more, [
      url ? { label: `Open ${title}`, icon: 'external-link', href: url, external: true } : null,
      { label: 'App page', icon: 'layout-grid', href: page },
    ]);
  });
  return h('li.home-app-cell', tile, more);
}

function appsCard(d, appsList) {
  const items = ((d.apps && d.apps.items) || []).filter((i) => i.kind !== 'vm');
  const byName = new Map(((appsList && appsList.apps) || []).map((a) => [a.name, a]));
  const c = d.apps;
  const sub = !c ? 'Apps could not be read just now' : !c.total ? 'Nothing installed yet'
    : c.total === 1 ? (c.running ? '1 app, running' : '1 app, not running') : `${c.running} of ${c.total} running`;
  const actions = [link('/apps', 'Manage'), link('/apps/catalog', 'Browse apps')];
  if (!items.length) {
    return card({ title: 'Apps', sub, actions: [link('/apps/catalog', 'Browse apps')], cls: 'home-apps' },
      ui.empty({ icon: 'layout-grid', title: 'No apps yet' }, 'Apps add a media server, a photo library and more to your NAS.',
        buttonLink('/apps/catalog', 'Browse apps')));
  }
  // Problems first, then running, then the rest, by name within each.
  const rank = { bad: 0, warn: 1, ok: 2, info: 2 };
  const sorted = items.slice().sort((a, b) => (rank[a.tone] ?? 3) - (rank[b.tone] ?? 3)
    || String(a.title || a.name).localeCompare(String(b.title || b.name)));
  const rest = sorted.length - APPS_SHOWN;
  return card({ title: 'Apps', sub, actions, cls: 'home-apps',
    foot: rest > 0 ? [h('span.grow', `And ${plural(rest, 'more app', 'more apps')}.`), buttonLink('/apps', 'See all apps')] : null },
  h('ul.home-launcher', sorted.slice(0, APPS_SHOWN).map((it) => appTile(it, byName.get(it.name)))));
}

// ---- virtual machines and battery backup ----

function vmsCard(d) {
  const items = ((d.vms && d.vms.items) || []);
  if (!items.length) return null;
  const c = d.vms;
  const sub = c.total === 1 ? (c.running ? '1 machine, running' : '1 machine, turned off') : `${c.running} of ${c.total} running`;
  return card({ title: 'Virtual machines', sub, actions: [link('/vms', 'All machines')], cls: 'home-vms' },
    list(items.slice(0, 5).map((v) => listRow({ href: v.link || '/vms', media: 'monitor', title: v.name, sub: 'Virtual machine',
      side: badge(v.tone || 'neutral', v.text || 'Unknown') }))));
}

function upsCard(u) {
  if (!u) return null;
  const tone = u.tone && u.tone !== 'muted' ? u.tone : 'neutral';
  return card({ title: 'Battery backup', sub: 'UPS', actions: [link('/system/ups', 'Settings')], cls: 'home-ups' },
    list([listRow({ media: 'battery-charging', title: u.text, side: badge(tone, tone === 'ok' ? 'Ready' : tone === 'neutral' ? 'Unknown' : 'Needs a look') })]));
}

// ---- recent activity ----

function activityCard() {
  return card({ title: 'Recent activity', sub: 'Newest first', cls: 'home-activity', actions: [h('span.home-unread'), link('/activity', 'All activity')] },
    h('ul.list.home-act-skel', { 'aria-busy': 'true' }, [0, 1, 2, 3].map(() => h('li', h('span.sk.sk-dot'), h('span.sk.home-sk-a'), h('span.sk.home-sk-b')))));
}

async function loadActivity(page) {
  const box = page.querySelector('.home-act-skel');
  if (!box) return;
  let data;
  try { data = await get('/api/activity?limit=20'); } catch {
    box.replaceWith(h('div.card-body', h('p.muted', 'Activity could not be read just now.')));
    return;
  }
  // Open alerts already show above (attention or notes), so not again here.
  const items = (data.items || []).filter((i) => !i.open).slice(0, 6);
  const unread = page.querySelector('.home-unread');
  if (unread && data.unread) unread.replaceWith(badge('accent', `${data.unread} new`));
  const sub = page.querySelector('.home-activity .card-head p');
  if (sub) sub.textContent = data.unread ? `${plural(data.unread, 'thing', 'things')} new since you last looked` : 'You have seen everything';
  if (!items.length) {
    box.replaceWith(h('div.card-body', ui.empty({ icon: 'bell', title: 'Nothing yet' }, 'Finished tasks and changes show here.')));
    return;
  }
  box.replaceWith(h('ul.list.act-list.home-act-list', items.map((i) => activityRow(i, { compact: true }))));
}

// ---- about this NAS ----

function aboutCard(d) {
  const f = d.facts || {};
  const ports = (d.network || []).map((n) => h('span.home-port',
    h('span.dot.' + (n.link ? 'ok' : 'neutral'), { 'aria-hidden': 'true' }),
    n.link ? `${n.name}, connected${n.speed ? ` at ${n.speed}` : ''}${n.addresses.length ? `, ${n.addresses.join(', ')}` : ''}` : `${n.name}, not connected`));
  const rows = [
    ['Address', f.address ? h('span.mono', f.address) : null],
    ['TrueNAS', f.version],
    ['Running for', f.uptime_seconds ? uptimeLong(f.uptime_seconds) : null],
    ['Model', [f.manufacturer, f.product].filter(Boolean).join(' ') || null],
    ['Processor', f.cpu ? `${f.cpu}${f.cores ? ` (${f.cores} threads)` : ''}` : null],
    ['Memory', f.memory ? `${bytes(f.memory)}${f.ecc ? ', error-correcting (ECC)' : ''}` : null],
    ['Network', ports.length ? ports : null],
    ['Time zone', f.timezone],
  ].filter((r) => r[1]);
  if (!rows.length) return null;
  return card({ title: 'About this NAS', cls: 'home-about', actions: [link('/system', 'Settings')] }, ui.kvList(rows));
}
