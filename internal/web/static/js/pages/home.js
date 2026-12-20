// Home page: is everything all right, and what is on the NAS. Owned by the
// system feature. It reads everything from GET /api/home, starts the "Last
// hour" charts from GET /api/home/history and, while the page is visible,
// adds live numbers from GET /api/home/stats every few seconds. Recent
// activity comes from GET /api/activity. Sections can be hidden with
// Customize (prefs key "home.hidden"); each problem shows once: under the
// problems at the top, or as a note from TrueNAS, never both.
//
// Order: the status sentence as the title, the problems with their fixes,
// notes, storage, battery backup, apps and virtual machines, the last hour,
// recent activity and a "Details" disclosure about the NAS.
import * as ui from '../ui.js';
import { h, mount, get, post, meter, pill, link, bytes, action, toast, icon, percent, dateTime } from '../ui.js';
import { uptimeText, rate } from './system/common.js';
import { activityRow, detailsBox } from './activity.js';
import { appIcon } from './apps/icons.js';

const POLL_MS = 4000;
const SPAN_S = 3600; // the charts show the last hour
const RUN_SHOWN = 8; // apps and machines listed before "more in Apps"
let timer = null;

const healthTone = { good: 'ok', attention: 'warn', failing: 'bad' };
const NS = 'http://www.w3.org/2000/svg';

// The home sections, in page order, for Customize: id (the stored pref) and label.
export const CARDS = [
  ['attention', 'Problems that need your attention'],
  ['alerts', 'Notes from TrueNAS'],
  ['storage', 'Storage'],
  ['ups', 'Battery backup'],
  ['services', 'Apps and virtual machines'],
  ['stats', 'Last hour'],
  ['activity', 'Recent activity'],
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
const hiddenCards = () => { const v = prefs.get('home.hidden', []); return Array.isArray(v) ? v : []; };

function svg(tag, attrs, ...kids) {
  const el = document.createElementNS(NS, tag);
  for (const [k, v] of Object.entries(attrs || {})) el.setAttribute(k, v);
  el.append(...kids);
  return el;
}

// A section Customize can hide.
function slot(id, node) {
  if (!node) return null;
  node.dataset.card = id;
  return node;
}

function applyHidden(root, hidden = new Set(hiddenCards())) {
  for (const el of root.querySelectorAll('[data-card]')) el.hidden = hidden.has(el.dataset.card);
}

// A section heading with an optional link on the right.
function sectionHead(title, ...right) {
  return h('div.home-sec-head', h('h2', title), right.filter(Boolean).length ? h('div.home-sec-links', right) : null);
}

// One plain sentence of facts under the title.
function factsLine(f) {
  const name = f.hostname || 'This NAS';
  const parts = [];
  if (f.version) parts.push(`runs TrueNAS ${f.version}`);
  if (f.uptime_seconds) parts.push(`has been on for ${uptimeText(f.uptime_seconds)}`);
  if (!parts.length) return f.hostname ? `${name}.` : '';
  return `${name} ${parts.join(' and ')}.`;
}

export default {
  path: '/',
  title: 'Home',
  icon: 'house',
  nav: true,
  async render(el, ctx) {
    if (timer) { clearTimeout(timer); timer = null; }
    const [d, history] = await Promise.all([
      get('/api/home'),
      get(`/api/home/history?minutes=${SPAN_S / 60}`).catch(() => null),
    ]);
    const refresh = () => this.render(el, ctx);
    const live = lastHour(d.stats, history);

    const page = h('div.home-page');
    const panel = customisePanel(page);
    const customise = h('button.home-customise-btn', { type: 'button', 'aria-expanded': 'false', 'aria-controls': 'home-customise',
      onclick: () => {
        const open = panel.hidden;
        panel.hidden = !open;
        customise.setAttribute('aria-expanded', String(open));
        if (open) panel.querySelector('input')?.focus();
      } }, 'Customize');

    mount(page,
      ui.pageHead({ title: d.headline, text: factsLine(d.facts || {}), actions: [customise] }),
      panel,
      d.problems.length ? h('div.notice.warn', h('p', `Some details could not be read just now: ${d.problems.join(', ')}. The rest is up to date.`)) : null,
      d.setup_needed ? h('section.home-setup',
        h('h2', 'Set up your storage'),
        h('p', 'Your NAS has no storage pool yet. A pool joins your disks together so you can keep files, apps and backups on them. It takes a couple of minutes.'),
        link('/setup', h('span.button.primary', 'Set up storage'))) : null,
      slot('attention', problems(d.attention, refresh)),
      slot('alerts', notesSection(d.notes || [], refresh)),
      slot('storage', storageSection(d)),
      slot('ups', upsSection(d.ups)),
      slot('services', runningSection(d)),
      slot('stats', live.el),
      slot('activity', activitySection()),
      slot('about', aboutSection(d)));
    applyHidden(page);
    mount(el, page);
    loadActivity(page);

    // Live numbers while the page is visible.
    const tick = async () => {
      timer = null;
      if (!el.isConnected) return;
      if (!document.hidden) {
        try { live.update(await get('/api/home/stats')); } catch { /* keep the last numbers */ }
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
    const list = CARDS.map((c) => c[0]).filter((id) => hidden.has(id));
    applyHidden(page, hidden);
    try { await prefs.set('home.hidden', list); } catch (err) { toast(err.message, 'error'); }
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
  const panel = h('section.card.home-customise#home-customise', { 'aria-label': 'Customize the home page', hidden: true },
    h('fieldset.home-cust-set',
      h('legend', 'Show on Home'),
      h('p.home-cust-help', 'Hidden sections stay hidden in any browser you sign in from.'),
      h('div.home-cust-grid', rows)),
    h('div.home-cust-actions',
      h('button', { type: 'button', onclick: () => {
        hidden.clear();
        for (const i of panel.querySelectorAll('input[type=checkbox]')) i.checked = true;
        save();
      } }, 'Show all'),
      h('button.primary', { type: 'button', onclick: close }, 'Done')));
  panel.addEventListener('keydown', (e) => { if (e.key === 'Escape') close(); });
  return panel;
}

// ---- problems and notes ----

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
  toast(`${ids.length} alerts dismissed. You can bring them back from Activity.`);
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
  }
  return [...groups.values()];
}

function problemRow(a, refresh) {
  return h('li.home-prob',
    h('span.dot.' + (a.tone === 'bad' ? 'bad' : 'warn'), { 'aria-hidden': 'true' }),
    h('div.home-prob-body',
      h('p.home-prob-text', a.text, a.count > 1 ? h('span.home-prob-times', ` (${a.count} times)`) : null),
      a.hint ? h('p.home-prob-hint', a.hint) : null,
      detailsBox(a.details, 'home-details')),
    h('div.home-prob-actions',
      a.ids && a.ids.length ? h('button.small.ghost', { type: 'button', onclick: action(() => dismissAll(a.ids, refresh)) }, a.ids.length > 1 ? 'Dismiss all' : 'Dismiss') : null,
      a.link ? link(a.link, h('span.button.small', fixLabel(a.link))) : null));
}

function problems(items, refresh) {
  if (!items.length) return null;
  const tone = items.some((a) => a.tone === 'bad') ? 'bad' : 'warn';
  const groups = groupAttention(items);
  const list = h('ul.home-prob-list', groups.slice(0, ATT_SHOWN).map((a) => problemRow(a, refresh)));
  const rest = groups.slice(ATT_SHOWN);
  const more = rest.length ? h('button.link.home-prob-more', { type: 'button', 'aria-expanded': 'false', onclick: () => { attOpen = !attOpen; paint(); } }) : null;
  const paint = () => {
    if (!more) return;
    list.querySelectorAll('.home-prob-extra').forEach((li) => li.remove());
    if (attOpen) rest.forEach((a) => { const li = problemRow(a, refresh); li.classList.add('home-prob-extra'); list.append(li); });
    more.setAttribute('aria-expanded', String(attOpen));
    more.textContent = attOpen ? 'Show fewer' : `Show ${rest.length} more`;
  };
  paint();
  return h('section.home-problems.' + tone, { 'aria-label': 'Problems that need your attention' }, list, more);
}

function notesSection(notes, refresh) {
  if (!notes.length) return null;
  const row = (a) => h('li.home-note',
    h('div.home-prob-body',
      h('p.home-prob-text', a.text),
      a.hint ? h('p.home-prob-hint', a.hint) : null,
      detailsBox(a.details !== a.text ? a.details : '', 'home-details')),
    h('div.home-prob-actions',
      h('button.small.ghost', { type: 'button', onclick: action(() => dismissAlert(a.id, refresh)) }, 'Dismiss'),
      // The heading already links to Alerts.
      a.link && a.link !== '/system/alerts' ? link(a.link, h('span.button.small', fixLabel(a.link))) : null));
  return h('section.home-section',
    sectionHead('Notes from TrueNAS', link('/system/alerts', notes.length > 3 ? `All ${notes.length} alerts` : 'All alerts')),
    h('ul.list.card.home-list', notes.slice(0, 3).map(row)));
}

// ---- storage ----

function storageSection(d) {
  const rows = d.pools.map((p) => {
    const pct = percent(p.used, p.size);
    return h('li.home-pool',
      h('div.home-pool-top',
        link(`/storage/pools/${encodeURIComponent(p.name)}`, h('strong', p.name)),
        pill(p.health.title, healthTone[p.health.level] || 'muted')),
      meter(p.used, p.size),
      h('p.home-pool-words',
        h('span', `${bytes(p.used)} used (${pct}%)`),
        h('span', `${bytes(p.free)} free of ${bytes(p.size)}`)));
  });
  if (d.disks) {
    // Warm disks are listed with the problems; here a calm summary.
    const warm = d.disks.warm && d.disks.warm.length;
    const text = warm && d.disks.max_temp !== null && d.disks.max_temp !== undefined
      ? `${d.disks.count} disks. The warmest, ${d.disks.warmest}, is at ${Math.round(d.disks.max_temp)} °C.`
      : d.disks.text;
    const tone = healthTone[d.disks.level];
    rows.push(h('li.home-disks',
      tone && tone !== 'ok' ? h('span.dot.' + tone, { 'aria-hidden': 'true' }) : null,
      h('span.grow', text),
      link('/storage/disks', 'Disks')));
  }
  let body;
  if (!d.pools.length && !d.disks) body = h('p.muted', d.setup_needed ? 'No storage pool yet.' : 'Storage details could not be read just now.');
  else body = h('ul.list.card.home-list', d.pools.length ? null : h('li.muted', d.setup_needed ? 'No storage pool yet.' : 'Pool details could not be read just now.'), rows);
  return h('section.home-section', sectionHead('Storage', link('/storage', 'Manage storage')), body);
}

function upsSection(u) {
  if (!u) return null;
  const tone = u.tone && u.tone !== 'ok' && u.tone !== 'muted' ? u.tone : null;
  return h('section.home-section',
    sectionHead('Battery backup', link('/system/ups', 'UPS settings')),
    h('p.home-ups', tone ? h('span.dot.' + tone, { 'aria-hidden': 'true' }) : null, h('span', u.text)));
}

// ---- apps and virtual machines ----

function countWords(c, one, many) {
  if (!c) return `${many[0].toUpperCase() + many.slice(1)} could not be read`;
  if (!c.total) return `no ${many}`;
  if (c.total === 1) return c.running ? `1 ${one}, running` : `1 ${one}, not running`;
  return `${c.running} of ${c.total} ${many} running`;
}

function runRow(it) {
  const pic = it.kind === 'app'
    ? appIcon(it.catalog_app || it.name, it.title || it.name, { size: 'sm' })
    : h('span.home-run-ico', { 'aria-hidden': 'true' }, icon(it.kind === 'vm' ? 'monitor' : 'box'));
  const kind = it.kind === 'app' ? 'App' : it.kind === 'vm' ? 'Virtual machine' : 'Container';
  const title = (it.kind === 'app' && it.title) || it.name;
  const other = title.toLowerCase() !== String(it.name).toLowerCase();
  const a = link(it.link || '/apps',
    pic,
    h('span.home-run-name', h('span.home-run-title', title), h('span.home-run-kind', other ? `${kind}, installed as ${it.name}` : kind)),
    pill(it.text || 'Unknown', it.tone || 'muted'),
    h('span.home-chev', { 'aria-hidden': 'true' }, icon('chevron-right')));
  a.className = 'home-run';
  return h('li', a);
}

function runningSection(d) {
  const items = [...((d.apps && d.apps.items) || []), ...((d.vms && d.vms.items) || [])];
  const sentence = `${countWords(d.apps, 'app', 'apps')}; ${countWords(d.vms, 'virtual machine', 'virtual machines')}.`;
  const head = sectionHead('Apps and virtual machines', link('/apps', 'Apps'), link('/vms', 'Virtual machines'));
  if (!items.length) {
    return h('section.home-section', head,
      ui.empty('Nothing installed yet', 'Apps add things like a media server or photo library to your NAS. Virtual machines run a whole other computer on it.',
        link('/apps/catalog', h('span.button', 'Browse apps'))));
  }
  // Problems first, then running, then the rest; by name within each.
  const rank = { bad: 0, warn: 1, ok: 2, info: 2 };
  const sorted = items.slice().sort((a, b) => (rank[a.tone] ?? 3) - (rank[b.tone] ?? 3));
  const rest = sorted.length - RUN_SHOWN;
  return h('section.home-section',
    head,
    h('p.home-sec-text', sentence[0].toUpperCase() + sentence.slice(1)),
    h('ul.card.home-run-list', sorted.slice(0, RUN_SHOWN).map(runRow)),
    rest > 0 ? h('p.home-more', `And ${rest} more in `, link('/apps', 'Apps'), ' and ', link('/vms', 'Virtual machines'), '.') : null);
}

// ---- the last hour ----

// A line chart over the last hour. The SVG stretches to its box; labels are
// HTML beside it so they never stretch. series: [{ cls, points: [[t, v]] }]
function chart(label) {
  const W = 600; const H = 80;
  const ticks = svg('g', {});
  const grid = svg('g', { class: 'home-chart-grid' }, ticks,
    svg('line', { class: 'top', x1: '0', x2: String(W), y1: '0.5', y2: '0.5' }),
    svg('line', { class: 'base', x1: '0', x2: String(W), y1: String(H - 0.5), y2: String(H - 0.5) }));
  const layer = svg('g', {});
  const cursor = svg('line', { class: 'home-chart-cursor', y1: '0', y2: String(H), x1: '-10', x2: '-10' });
  const el = svg('svg', { viewBox: `0 0 ${W} ${H}`, preserveAspectRatio: 'none', class: 'home-chart', role: 'img', 'aria-label': label }, grid, layer, cursor);
  let last = { series: [], end: Date.now() / 1000 };
  const draw = (series, top, end) => {
    const start = end - SPAN_S;
    last = { series, end };
    const x = (t) => ((t - start) / SPAN_S) * W;
    const y = (v) => H - 1 - (Math.min(Math.max(0, v), top) / top) * (H - 4);
    ticks.replaceChildren(...quarterHours(end).map((t) => svg('line', { class: 'v', x1: x(t).toFixed(1), x2: x(t).toFixed(1), y1: '0', y2: String(H) })));
    layer.replaceChildren();
    for (const s of series) {
      const pts = s.points.filter((p) => p[0] >= start - 60);
      if (!pts.length) continue;
      const d = pts.map((p, i) => `${i ? 'L' : 'M'}${x(p[0]).toFixed(1)} ${y(p[1]).toFixed(1)}`).join(' ');
      if (s.fill) layer.append(svg('path', { class: 'home-chart-area ' + s.cls, d: `${d} L${x(pts[pts.length - 1][0]).toFixed(1)} ${H} L${x(pts[0][0]).toFixed(1)} ${H} Z` }));
      layer.append(svg('path', { class: 'home-chart-line ' + s.cls, d, fill: 'none', 'vector-effect': 'non-scaling-stroke' }));
    }
  };
  // The values nearest to time t, and the cursor drawn there.
  const at = (t) => {
    const cx = ((t - (last.end - SPAN_S)) / SPAN_S) * W;
    cursor.setAttribute('x1', cx.toFixed(1)); cursor.setAttribute('x2', cx.toFixed(1));
    return last.series.map((s) => {
      let best = null;
      for (const p of s.points) if (!best || Math.abs(p[0] - t) < Math.abs(best[0] - t)) best = p;
      return best && Math.abs(best[0] - t) < 300 ? best[1] : null;
    });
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

function lastHour(stats, history) {
  const hist = { cpu: [], mem: [], netIn: [], netOut: [] };
  let memTotal = (stats && stats.mem_total) || (history && history.mem_total) || 0;
  if (history && history.source === 'live') {
    hist.cpu = history.cpu.slice();
    hist.mem = history.mem.slice();
    hist.netIn = history.net_in.slice();
    hist.netOut = history.net_out.slice();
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

  // One row: the name, the current value and a note on the left; the chart
  // with its scale on the right.
  const row = (name, chartLabel) => {
    const value = h('p.home-lh-value', '–');
    const note = h('p.home-lh-note', '');
    const top = h('span.home-lh-top', '');
    const c = chart(chartLabel);
    const el = h('div.home-lh-row',
      h('div.home-lh-label', h('h3', name), value, note),
      h('div.home-lh-plot', top, c.el));
    return { el, value, note, top, c };
  };
  const cpu = row('Processor', 'Processor use over the last hour');
  const mem = row('Memory in use', 'Memory in use over the last hour');
  const net = row('Network', 'Network traffic over the last hour, in and out');
  const netIn = h('span', '–');
  const netOut = h('span', '–');
  net.value.replaceChildren(
    h('span.home-lh-series', h('span.home-key.in', { 'aria-hidden': 'true' }), netIn),
    h('span.home-lh-series', h('span.home-key.out', { 'aria-hidden': 'true' }), netOut));
  const rows = [cpu, mem, net];

  const axis = h('div.home-lh-axis', { 'aria-hidden': 'true' });
  const note = h('p.home-sec-text', '');
  const plots = h('div.home-lh', rows.map((r) => r.el), h('div.home-lh-row.home-lh-axisrow', h('div'), axis));

  let end = Date.now() / 1000;
  // Labels at the quarter hours, and Now at the right edge. A label too
  // close to an edge is left out so none overlap.
  const paintAxis = () => {
    const spans = quarterHours(end)
      .map((t) => ({ t, f: (t - (end - SPAN_S)) / SPAN_S }))
      .filter((q) => q.f > 0.06 && q.f < 0.86)
      .map((q, i) => {
        const s = h('span' + (i % 2 ? '.odd' : ''), clock(q.t));
        s.style.left = `${(q.f * 100).toFixed(2)}%`;
        return s;
      });
    axis.replaceChildren(...spans, h('span.now', 'Now'));
  };

  const fill = (vals, when) => {
    const [c, m, i, o] = vals;
    cpu.value.textContent = c === null ? '–' : `${Math.round(c)}%`;
    mem.value.textContent = m === null ? '–' : memTotal ? `${bytes(m)} of ${bytes(memTotal)}` : bytes(m);
    netIn.textContent = i === null ? '–' : `${rate(i)} in`;
    netOut.textContent = o === null ? '–' : `${rate(o)} out`;
    if (when) {
      for (const r of rows) r.note.textContent = `At ${clock(when)}`;
    } else {
      cpu.note.textContent = hist.cpu.length ? `Peak ${Math.round(peak(hist.cpu))}% this hour` : '';
      mem.note.textContent = 'Spare memory is used as a cache, so a high number is normal.';
      net.note.textContent = hist.netIn.length ? `Peak ${rate(peak(hist.netIn))} coming in this hour` : '';
    }
  };

  let pointing = null;
  const render = () => {
    end = Date.now() / 1000;
    const netTop = niceTop(Math.max(peak(hist.netIn), peak(hist.netOut)));
    const memTop = memTotal || niceTop(peak(hist.mem));
    cpu.c.draw([{ cls: 'cpu', points: hist.cpu, fill: true }], 100, end);
    mem.c.draw([{ cls: 'mem', points: hist.mem, fill: true }], memTop, end);
    net.c.draw([{ cls: 'in', points: hist.netIn, fill: true }, { cls: 'out', points: hist.netOut }], netTop, end);
    cpu.top.textContent = '100%';
    mem.top.textContent = bytes(memTop);
    net.top.textContent = rate(netTop);
    paintAxis();
    if (pointing === null) fill([now.cpu, now.mem, now.netIn, now.netOut]);
  };

  // Pointing at any chart reads all three at that time.
  plots.addEventListener('pointermove', (e) => {
    const box = e.target.closest && e.target.closest('.home-lh-plot');
    if (!box) return;
    const r = box.querySelector('svg').getBoundingClientRect();
    if (!r.width) return;
    const f = Math.min(1, Math.max(0, (e.clientX - r.left) / r.width));
    const t = end - SPAN_S + f * SPAN_S;
    pointing = t;
    const [c] = cpu.c.at(t); const [m] = mem.c.at(t); const [i, o] = net.c.at(t);
    fill([c, m, i, o], t);
    plots.classList.add('pointing');
  });
  plots.addEventListener('pointerleave', () => {
    pointing = null;
    for (const r of rows) r.c.leave();
    plots.classList.remove('pointing');
    fill([now.cpu, now.mem, now.netIn, now.netOut]);
  });

  const update = (s) => {
    if (!s) { note.textContent = 'Live numbers are not available right now.'; render(); return; }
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
    push(hist.netIn, t, now.netIn);
    push(hist.netOut, t, now.netOut);
    note.textContent = s.source === 'estimate'
      ? 'TrueNAS reporting is not answering, so the processor number is an estimate.'
      : 'Point at a chart to read an earlier time. Updates every few seconds.';
    render();
  };
  update(stats);
  const el = h('section.home-section.home-last-hour',
    sectionHead('Last hour'),
    note,
    h('div.card.home-lh-card', plots));
  return { el, update };
}

// ---- recent activity ----

function activitySection() {
  return h('section.home-section',
    sectionHead('Recent activity', h('span.home-unread'), link('/activity', 'All activity')),
    h('div.home-activity-body', h('ul.card.home-act-skel', { 'aria-busy': 'true' }, [0, 1, 2].map(() => h('li', h('span'), h('span'))))));
}

async function loadActivity(page) {
  const box = page.querySelector('.home-activity-body');
  if (!box) return;
  let data;
  try { data = await get('/api/activity?limit=20'); } catch {
    mount(box, h('p.muted', 'Activity could not be read just now.'));
    return;
  }
  // Open alerts already show above (problems or notes), so not again here.
  const items = (data.items || []).filter((i) => !i.open).slice(0, 5);
  const unread = page.querySelector('.home-unread');
  if (unread) unread.textContent = data.unread ? `${data.unread} new` : '';
  if (!items.length) {
    mount(box, h('p.muted', 'Nothing has happened yet. Finished tasks and changes show here.'));
    return;
  }
  mount(box, h('ul.card.act-list.home-act-list', items.map((i) => activityRow(i, { compact: true }))));
}

// ---- about this NAS ----

function aboutSection(d) {
  const f = d.facts || {};
  const ports = (d.network || []).map((n) => (n.link
    ? `${n.name}: connected${n.speed ? ` at ${n.speed}` : ''}${n.addresses.length ? `, ${n.addresses.join(', ')}` : ''}`
    : `${n.name}: not connected`));
  const rows = [
    ['Name', f.hostname],
    ['Address', f.address],
    ['TrueNAS', f.version],
    ['Running for', f.uptime_seconds ? uptimeText(f.uptime_seconds) : null],
    ['Model', [f.manufacturer, f.product].filter(Boolean).join(' ') || null],
    ['Processor', f.cpu ? `${f.cpu}${f.cores ? ` (${f.cores} threads)` : ''}` : null],
    ['Memory', f.memory ? `${bytes(f.memory)}${f.ecc ? ', error-correcting (ECC)' : ''}` : null],
    ['Network', ports.length ? ports.map((p) => h('span.home-port', p)) : null],
    ['Time zone', f.timezone],
  ].filter((r) => r[1]);
  if (!rows.length) return null;
  return h('details.home-about',
    h('summary', 'About this NAS'),
    h('dl.kv.home-facts', rows.map(([k, v]) => [h('dt', k), h('dd', v)])),
    h('p.home-about-link', link('/system', 'Change these in Settings')));
}
