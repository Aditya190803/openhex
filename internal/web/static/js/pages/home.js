// Home page: how the NAS is doing at a glance. Owned by the system feature.
// It reads everything from GET /api/home, starts the charts from the last
// hour (GET /api/home/history) and, while the page is visible, adds live
// numbers from GET /api/home/stats every few seconds. Recent activity comes
// from GET /api/activity. Cards can be hidden with Customise (prefs key
// "home.hidden"); each problem shows once: under Needs your attention, or as
// a note in Alerts, never both.
import * as ui from '../ui.js';
import { h, mount, get, post, meter, pill, link, bytes, action, toast, icon, percent } from '../ui.js';
import { uptimeText, rate, switchFor } from './system/common.js';
import { activityRow, detailsBox } from './activity.js';

const POLL_MS = 4000;
const SPAN_S = 3600; // the charts show the last hour
let timer = null;

const healthTone = { good: 'ok', attention: 'warn', failing: 'bad' };
const NS = 'http://www.w3.org/2000/svg';

// The home cards, in page order, for Customise.
export const CARDS = [
  ['attention', 'Needs your attention', 'triangle-alert'],
  ['stats', 'Processor, memory and network', 'activity'],
  ['storage', 'Storage', 'database'],
  ['services', 'Apps and virtual machines', 'layers'],
  ['about', 'About this NAS', 'server'],
  ['ups', 'Battery backup (UPS)', 'battery-charging'],
  ['activity', 'Recent activity', 'history'],
  ['alerts', 'Alerts', 'bell'],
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

function greeting() {
  const hr = new Date().getHours();
  return hr < 5 ? 'Good evening' : hr < 12 ? 'Good morning' : hr < 18 ? 'Good afternoon' : 'Good evening';
}

// A card wrapper that Customise can hide.
function slot(id, node) {
  if (!node) return null;
  node.dataset.card = id;
  return node;
}

function applyHidden(root, hidden = new Set(hiddenCards())) {
  for (const el of root.querySelectorAll('[data-card]')) el.hidden = hidden.has(el.dataset.card);
  // Rows and grids with nothing left to show collapse too.
  for (const g of root.querySelectorAll('.home-grid, .home-pair')) {
    g.hidden = ![...g.children].some((c) => !c.hidden);
    g.classList.toggle('single', [...g.children].filter((c) => !c.hidden).length === 1);
  }
  const live = root.querySelector('.home-live');
  if (live) live.hidden = hidden.has('stats');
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
    const live = liveCards(d.stats, history);

    const tone = d.attention.length ? (d.attention.some((a) => a.tone === 'bad') ? 'bad' : 'warn') : 'ok';
    const facts = d.facts || {};
    const sub = [facts.hostname, facts.version ? `TrueNAS ${facts.version}` : null,
      facts.uptime_seconds ? `up ${uptimeText(facts.uptime_seconds)}` : null].filter(Boolean);
    const who = ctx.meta && ctx.meta.user ? `${greeting()}, ${ctx.meta.user}` : greeting();

    const page = h('div.home-page');
    const panel = customisePanel(page);
    const customise = h('button.ghost.home-customise-btn', { type: 'button', 'aria-expanded': 'false', 'aria-controls': 'home-customise',
      onclick: () => {
        const open = panel.hidden;
        panel.hidden = !open;
        customise.setAttribute('aria-expanded', String(open));
        if (open) panel.querySelector('input')?.focus();
      } }, icon('sliders-horizontal'), 'Customize');

    mount(page,
      h('section.home-hero.' + tone,
        h('div.home-hero-icon', icon(tone === 'ok' ? 'shield-check' : 'triangle-alert')),
        h('div.home-hero-text',
          h('p.home-hello', who),
          h('h1', d.headline),
          sub.length ? h('p.home-sub', sub.map((s, i) => [i ? h('span.home-sep', { 'aria-hidden': 'true' }, '·') : null, h('span', s)])) : null),
        h('div.home-hero-actions',
          customise,
          link('/storage', h('span.button', icon('hard-drive'), 'Storage')),
          link('/apps/catalog', h('span.button.primary', icon('plus'), 'Add an app')))),
      panel,
      d.problems.length ? h('div.notice.warn', h('p', `Some details could not be read just now: ${d.problems.join(', ')}. The rest is up to date.`)) : null,
      d.setup_needed ? h('section.card.home-setup',
        h('span.tone-tile.big', icon('sparkles')),
        h('div',
          h('h2', 'Set up your storage'),
          h('p', 'Your NAS has no storage pool yet. A pool joins your disks together so you can keep files, apps and backups on them. It takes a couple of minutes.'),
          link('/setup', h('span.button.primary', 'Set up storage', icon('arrow-right'))))) : null,
      slot('attention', attentionCard(d.attention, tone, refresh)),
      slot('stats', live.el),
      h('div.home-grid',
        slot('storage', storageCard(d)),
        slot('services', servicesCard(d)),
        slot('about', factsCard(d))),
      slot('ups', d.ups ? h('section.card.home-ups',
        h('div.card-head', h('div.card-title', h('span.tone-tile' + (d.ups.tone && d.ups.tone !== 'ok' ? '.' + d.ups.tone : ''), icon('battery-charging')), h('h2', 'Battery backup (UPS)')), pill(d.ups.tone === 'ok' ? 'OK' : 'Check', d.ups.tone)),
        h('p.home-ups-text', d.ups.text), link('/system/ups', 'UPS settings', icon('chevron-right'))) : null),
      h('div.home-pair',
        slot('activity', activityCard()),
        slot('alerts', alertsCard(d.notes || [], d.attention.some((a) => a.alert_id), refresh))));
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

// ---- customise ----

function customisePanel(page) {
  const hidden = new Set(hiddenCards());
  const save = async () => {
    const list = CARDS.map((c) => c[0]).filter((id) => hidden.has(id));
    applyHidden(page, hidden);
    try { await prefs.set('home.hidden', list); } catch (err) { toast(err.message, 'error'); }
  };
  const rows = CARDS.map(([id, label, ic]) => {
    const input = h('input', { type: 'checkbox', name: `show-${id}`, checked: !hidden.has(id), 'aria-label': `Show ${label}` });
    input.addEventListener('change', () => {
      if (input.checked) hidden.delete(id); else hidden.add(id);
      save();
    });
    return h('label.home-cust-row', h('span.home-cust-ico', icon(ic)), h('span.home-cust-label', label), switchFor(input));
  });
  const panel = h('section.card.home-customise#home-customise', { 'aria-label': 'Customize the home page', hidden: true },
    h('div.card-head',
      h('div', h('h2', 'Customize the home page'), h('p.home-cust-sub', 'Choose which cards show. This follows you to any browser you sign in from.')),
      h('div.home-cust-actions',
        h('button.small.ghost', { type: 'button', onclick: () => {
          hidden.clear();
          for (const i of panel.querySelectorAll('input[type=checkbox]')) i.checked = true;
          save();
        } }, icon('rotate-ccw'), 'Show all'),
        h('button.small', { type: 'button', onclick: () => {
          panel.hidden = true;
          const b = page.querySelector('.home-customise-btn');
          if (b) { b.setAttribute('aria-expanded', 'false'); b.focus(); }
        } }, icon('check'), 'Done'))),
    h('div.home-cust-grid', rows));
  return panel;
}

// ---- needs your attention ----

async function dismissAlert(id, refresh) {
  await post(`/api/system/alerts/${encodeURIComponent(id)}/dismiss`);
  toast('Alert dismissed. You can bring it back from Activity.', 'ok', { action: { label: 'Undo', run: async () => {
    await post(`/api/system/alerts/${encodeURIComponent(id)}/restore`);
    refresh();
  } } });
  refresh();
}

// The same problem raised several times (one per folder, say) shows once, with
// a count. A long list shows the worst few and a button for the rest.
const ATT_SHOWN = 6;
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

async function dismissAll(ids, refresh) {
  if (ids.length === 1) return dismissAlert(ids[0], refresh);
  for (const id of ids) await post(`/api/system/alerts/${encodeURIComponent(id)}/dismiss`);
  toast(`${ids.length} alerts dismissed. You can bring them back from Activity.`);
  refresh();
}

function attentionCard(items, tone, refresh) {
  if (!items.length) return null;
  const groups = groupAttention(items);
  const row = (a) => h('li.home-att',
    h('span.home-att-dot.' + a.tone, { 'aria-hidden': 'true' }),
    h('div.home-att-body',
      h('p.home-att-text', a.text, a.count > 1 ? h('span.home-att-times', ` ${a.count} times`) : null),
      a.hint ? h('p.home-att-hint', a.hint) : null,
      detailsBox(a.details, 'home-details')),
    h('div.home-att-actions',
      a.ids.length ? h('button.small.ghost', { type: 'button', onclick: action(() => dismissAll(a.ids, refresh)) }, a.ids.length > 1 ? 'Dismiss all' : 'Dismiss') : null,
      a.link ? link(a.link, h('span.button.small', 'Look', icon('chevron-right'))) : null));
  const list = h('ul.list.home-att-list', groups.slice(0, ATT_SHOWN).map(row));
  const rest = groups.slice(ATT_SHOWN);
  const more = rest.length ? h('button.link.home-att-more', { type: 'button', 'aria-expanded': 'false', onclick: () => {
    attOpen = !attOpen;
    paint();
  } }) : null;
  const paint = () => {
    if (!more) return;
    list.querySelectorAll('.home-att-extra').forEach((li) => li.remove());
    if (attOpen) rest.forEach((a) => { const li = row(a); li.classList.add('home-att-extra'); list.append(li); });
    more.setAttribute('aria-expanded', String(attOpen));
    mount(more, icon(attOpen ? 'chevron-down' : 'chevron-right'), attOpen ? 'Show fewer' : `Show ${rest.length} more`);
  };
  paint();
  return h('section.card.home-attention',
    h('div.card-head',
      h('div.card-title', h('span.tone-tile.' + tone, icon('triangle-alert')), h('h2', 'Needs your attention')),
      h('span.count-badge.' + tone, String(items.length))),
    list, more);
}

// ---- live numbers ----

// A line chart over a fixed time span (the last hour), redrawn on update.
// series: [{ cls, points: [[unixSeconds, value]] }]
function chart(label) {
  const W = 300; const H = 64;
  const grid = svg('g', { class: 'home-chart-grid' },
    svg('line', { x1: '0', x2: String(W), y1: String(H / 2), y2: String(H / 2) }),
    svg('line', { x1: '0', x2: String(W), y1: String(H - 0.5), y2: String(H - 0.5) }));
  const layer = svg('g', {});
  const cursor = svg('line', { class: 'home-chart-cursor', y1: '0', y2: String(H), x1: '-10', x2: '-10' });
  const el = svg('svg', { viewBox: `0 0 ${W} ${H}`, preserveAspectRatio: 'none', class: 'home-chart', role: 'img', 'aria-label': label }, grid, layer, cursor);
  let last = { series: [], max: 1, end: Date.now() / 1000 };
  const draw = (series, max) => {
    const end = Date.now() / 1000; const start = end - SPAN_S;
    const top = Math.max(max || 0, 1, ...series.flatMap((s) => s.points.map((p) => p[1])));
    last = { series, max: top, end };
    const x = (t) => ((t - start) / SPAN_S) * W;
    const y = (v) => H - 2 - (Math.max(0, v) / top) * (H - 6);
    layer.replaceChildren();
    for (const s of series) {
      const pts = s.points.filter((p) => p[0] >= start - 60);
      if (!pts.length) continue;
      const d = pts.map((p, i) => `${i ? 'L' : 'M'}${x(p[0]).toFixed(1)} ${y(p[1]).toFixed(1)}`).join(' ');
      if (s.fill) layer.append(svg('path', { class: 'home-chart-area ' + s.cls, d: `${d} L${x(pts[pts.length - 1][0]).toFixed(1)} ${H} L${x(pts[0][0]).toFixed(1)} ${H} Z` }));
      layer.append(svg('path', { class: 'home-chart-line ' + s.cls, d, fill: 'none', 'vector-effect': 'non-scaling-stroke' }));
    }
  };
  // Pointer: report the nearest point to the caller.
  const at = (clientX) => {
    const r = el.getBoundingClientRect();
    if (!r.width) return null;
    const t = last.end - SPAN_S + ((clientX - r.left) / r.width) * SPAN_S;
    const first = last.series[0];
    if (!first || !first.points.length) return null;
    let best = first.points[0];
    for (const p of first.points) if (Math.abs(p[0] - t) < Math.abs(best[0] - t)) best = p;
    const cx = ((best[0] - (last.end - SPAN_S)) / SPAN_S) * W;
    cursor.setAttribute('x1', cx.toFixed(1)); cursor.setAttribute('x2', cx.toFixed(1));
    return { t: best[0], values: last.series.map((s) => (s.points.find((p) => p[0] === best[0]) || [0, null])[1]) };
  };
  const leave = () => { cursor.setAttribute('x1', '-10'); cursor.setAttribute('x2', '-10'); };
  return { el, draw, at, leave };
}

function liveCards(stats, history) {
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

  const cpuNum = h('div.big-number', '–');
  const cpuNote = h('p.stat-note', '');
  const cpuChart = chart('Processor use over the last hour');
  const memNum = h('div.big-number', '–');
  const memNote = h('p.stat-note', '');
  const memMeter = h('div.home-meter');
  const memChart = chart('Memory in use over the last hour');
  const netIn = h('div.big-number', '–');
  const netOut = h('p.stat-note', '');
  const netChart = chart('Network traffic over the last hour');
  const note = h('span.home-live-note', '');

  const foot = (c, fmtValues) => {
    const left = h('span.home-chart-span', 'Last hour');
    const right = h('span.home-chart-peak', '');
    const el = h('div.home-chart-foot', left, right);
    const wrap = h('div.home-chart-wrap', c.el, el);
    wrap.addEventListener('pointermove', (e) => {
      const p = c.at(e.clientX);
      if (!p) return;
      const when = new Date(p.t * 1000).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
      left.textContent = when;
      right.textContent = fmtValues(p.values);
      wrap.classList.add('pointing');
    });
    wrap.addEventListener('pointerleave', () => { c.leave(); wrap.classList.remove('pointing'); left.textContent = 'Last hour'; render(); });
    return { wrap, right };
  };
  const cpuFoot = foot(cpuChart, ([v]) => (v === null ? '' : `${Math.round(v)}%`));
  const memFoot = foot(memChart, ([v]) => (v === null ? '' : bytes(v)));
  const netFoot = foot(netChart, ([a, b]) => (a === null ? '' : `${rate(a)} in · ${rate(b || 0)} out`));

  const stat = (ic, title, ...kids) => h('div.card.home-stat',
    h('div.stat-head', h('span.tone-tile.home-stat-tile', icon(ic)), h('h3', title)),
    ...kids);
  const el = h('section.home-live',
    h('div.home-section-head', h('h2', 'Right now'), note),
    h('div.home-stats',
      stat('cpu', 'Processor', cpuNum, cpuNote, cpuFoot.wrap),
      stat('memory-stick', 'Memory in use', memNum, memNote, memMeter, memFoot.wrap),
      stat('activity', 'Network', netIn, netOut, netFoot.wrap)));

  const render = () => {
    cpuChart.draw([{ cls: 'cpu', points: hist.cpu, fill: true }], 100);
    memChart.draw([{ cls: 'mem', points: hist.mem, fill: true }], memTotal);
    netChart.draw([{ cls: 'in', points: hist.netIn, fill: true }, { cls: 'out', points: hist.netOut }], 0);
    if (!cpuFoot.wrap.classList.contains('pointing')) cpuFoot.right.textContent = hist.cpu.length ? `Peak ${Math.round(peak(hist.cpu))}%` : '';
    if (!memFoot.wrap.classList.contains('pointing')) memFoot.right.textContent = hist.mem.length ? `Peak ${bytes(peak(hist.mem))}` : '';
    if (!netFoot.wrap.classList.contains('pointing')) netFoot.right.textContent = hist.netIn.length ? `Peak ${rate(peak(hist.netIn))} in` : '';
  };

  const update = (s) => {
    if (!s) { note.textContent = 'Live numbers are not available right now.'; render(); return; }
    const t = s.at ? new Date(s.at).getTime() / 1000 : Date.now() / 1000;
    if (s.mem_total) memTotal = s.mem_total;
    if (s.cpu === null || s.cpu === undefined) {
      cpuNum.textContent = '–'; cpuNote.textContent = '';
    } else {
      cpuNum.textContent = `${Math.round(s.cpu)}%`;
      cpuNote.textContent = s.cpu < 50 ? 'Plenty of room' : s.cpu < 85 ? 'Busy' : 'Very busy';
      push(hist.cpu, t, s.cpu);
    }
    if (s.mem_used !== null && s.mem_used !== undefined && s.mem_total) {
      memNum.textContent = bytes(s.mem_used);
      memNote.textContent = `of ${bytes(s.mem_total)}. ZFS keeps spare memory as a cache, so a high number is normal.`;
      memMeter.replaceChildren(meter(s.mem_used, s.mem_total));
      push(hist.mem, t, s.mem_used);
    } else {
      memNum.textContent = s.mem_total ? bytes(s.mem_total) : '–';
      memNote.textContent = s.mem_total ? 'installed' : '';
      memMeter.replaceChildren();
    }
    if (s.net_in !== null && s.net_in !== undefined) {
      netIn.replaceChildren(h('span.net-arrow', icon('arrow-down')), rate(s.net_in));
      netOut.replaceChildren(h('span.net-up', icon('arrow-up'), `${rate(s.net_out)} going out`));
      push(hist.netIn, t, s.net_in);
      push(hist.netOut, t, s.net_out || 0);
    } else {
      netIn.textContent = '–';
      netOut.textContent = '';
    }
    note.textContent = s.source === 'estimate'
      ? 'TrueNAS reporting is not answering, so the processor number is an estimate.'
      : history && history.source === 'live' ? 'Charts show the last hour and update every few seconds.' : 'Updates every few seconds while this page is open.';
    render();
  };
  update(stats);
  return { el, update };
}

// ---- storage, services, facts ----

// A ring showing how full a pool is.
function ring(used, total, tone) {
  const p = percent(used, total);
  const R = 30; const C = 2 * Math.PI * R;
  return h('div.ring.' + tone,
    svg('svg', { viewBox: '0 0 72 72', 'aria-hidden': 'true' },
      svg('circle', { cx: '36', cy: '36', r: String(R), class: 'ring-track', fill: 'none', 'stroke-width': '7' }),
      svg('circle', { cx: '36', cy: '36', r: String(R), class: 'ring-fill', fill: 'none', 'stroke-width': '7', 'stroke-linecap': 'round',
        'stroke-dasharray': `${(C * Math.min(p, 100)) / 100} ${C}`, transform: 'rotate(-90 36 36)' })),
    h('span.ring-label', `${p}%`));
}

function storageCard(d) {
  const body = [];
  if (!d.pools.length) {
    body.push(h('p.muted.home-none', d.setup_needed ? 'No storage pool yet.' : 'Storage details could not be read.'));
  }
  for (const p of d.pools) {
    const pct = percent(p.used, p.size);
    body.push(h('div.home-pool',
      ring(p.used, p.size, pct >= 90 ? 'bad' : pct >= 80 ? 'warn' : 'ok'),
      h('div.home-pool-text',
        h('div.row.spread', link(`/storage/pools/${encodeURIComponent(p.name)}`, h('strong', p.name)), pill(p.health.title, healthTone[p.health.level] || 'muted')),
        h('div.home-pool-nums', h('strong', bytes(p.free)), h('span.muted', ' free')),
        h('span.muted.home-small', `${bytes(p.used)} used of ${bytes(p.size)}`))));
  }
  if (d.disks) {
    // Warm disks are listed under Needs your attention; here a calm summary.
    const warm = d.disks.warm && d.disks.warm.length;
    const text = warm && d.disks.max_temp !== null && d.disks.max_temp !== undefined
      ? `${d.disks.count} disks. The warmest, ${d.disks.warmest}, is at ${Math.round(d.disks.max_temp)} °C.`
      : d.disks.text;
    body.push(h('div.home-temps.' + (healthTone[d.disks.level] || 'muted'), icon('thermometer'), h('span', text)));
  }
  return h('section.card.home-card',
    h('div.card-head', h('div.card-title', h('span.tone-tile', icon('database')), h('h2', 'Storage')), link('/storage', 'Details', icon('chevron-right'))),
    body);
}

function countTile(c, one, many, ic, path) {
  let big = '–'; let text = 'Could not be read';
  if (c) {
    if (!c.total) { big = '0'; text = `No ${many} yet`; } else { big = `${c.running}/${c.total}`; text = `${c.total === 1 ? one : many} running`; }
  }
  return link(path, h('div.count-tile', icon(ic), h('div', h('div.count-big', big), h('div.count-text', text))));
}

function servicesCard(d) {
  return h('section.card.home-card',
    h('div.card-head', h('div.card-title', h('span.tone-tile', icon('layers')), h('h2', 'Apps and virtual machines'))),
    h('div.count-tiles',
      countTile(d.apps, 'app', 'apps', 'layout-grid', '/apps'),
      countTile(d.vms, 'virtual machine', 'virtual machines', 'monitor', '/vms')),
    d.network.length ? h('div.home-net',
      h('div.row.spread', h('h3', 'Network'), link('/system/network', 'Settings')),
      // Connected ports first; ports with no cable are summed up in one line.
      h('ul.list.home-counts', d.network.filter((n) => n.link).slice(0, 4).map((n) => h('li',
        h('span.dot.ok', { 'aria-hidden': 'true' }),
        h('span.grow', h('strong', n.name), ' ',
          h('span.muted', `${n.speed || 'connected'}${n.addresses.length ? ' · ' + n.addresses.join(', ') : ''}`)))),
        netRest(d.network))) : null);
}

function netRest(ports) {
  const up = ports.filter((n) => n.link);
  const hidden = up.length > 4 ? up.length - 4 : 0;
  const down = ports.filter((n) => !n.link);
  if (!hidden && !down.length) return null;
  const parts = [];
  if (hidden) parts.push(`${hidden} more connected`);
  if (down.length) parts.push(down.length === 1 ? `${down[0].name} not connected` : `${down.length} ports not connected`);
  return h('li', h('span.dot.muted', { 'aria-hidden': 'true' }), h('span.grow.muted', parts.join(' · ')));
}

function factsCard(d) {
  const f = d.facts || {};
  const rows = [
    ['Name', f.hostname],
    ['Address', f.address],
    ['TrueNAS', f.version],
    ['Running for', f.uptime_seconds ? uptimeText(f.uptime_seconds) : null],
    ['Processor', f.cpu ? `${f.cpu}${f.cores ? ` (${f.cores} threads)` : ''}` : null],
    ['Memory', f.memory ? `${bytes(f.memory)}${f.ecc ? ', error-correcting (ECC)' : ''}` : null],
    ['Time zone', f.timezone],
  ].filter((r) => r[1]);
  return h('section.card.home-card',
    h('div.card-head', h('div.card-title', h('span.tone-tile', icon('server')), h('h2', 'About this NAS')), link('/system', 'Settings', icon('chevron-right'))),
    h('dl.kv.home-facts', rows.map(([k, v]) => [h('dt', k), h('dd', v)])));
}

// ---- recent activity and alerts ----

function activityCard() {
  return h('section.card.home-activity',
    h('div.card-head', h('div.card-title', h('span.tone-tile', icon('history')), h('h2', 'Recent activity')), link('/activity', 'All activity', icon('chevron-right'))),
    h('div.home-activity-body', h('ul.home-act-skel', { 'aria-busy': 'true' }, [0, 1, 2].map(() => h('li', h('span'), h('span'))))));
}

async function loadActivity(page) {
  const box = page.querySelector('.home-activity-body');
  if (!box) return;
  let data;
  try { data = await get('/api/activity?limit=20'); } catch {
    mount(box, h('p.muted.home-none', 'Activity could not be read just now.'));
    return;
  }
  // Open alerts already show above (attention or alerts), so not again here.
  const items = (data.items || []).filter((i) => !i.open).slice(0, 5);
  if (!items.length) {
    mount(box, h('p.muted.home-none', 'Nothing has happened yet. Finished tasks and changes show here.'));
    return;
  }
  mount(box,
    h('ul.act-list.act-list-flat.home-act-list', items.map((i) => activityRow(i, { compact: true }))),
    data.unread ? h('p.home-act-unread', h('span.act-new'), link('/activity', `${data.unread} new in Activity`)) : null);
}

function alertsCard(notes, attentionHasAlerts, refresh) {
  return h('section.card.home-alerts',
    h('div.card-head', h('div.card-title', h('span.tone-tile', icon('bell')), h('h2', 'Alerts')), link('/system/alerts', 'All alerts', icon('chevron-right'))),
    notes.length ? h('ul.list.home-notes', notes.slice(0, 5).map((a) => h('li.home-note',
      h('span.home-att-dot.info', { 'aria-hidden': 'true' }),
      h('div.home-att-body',
        h('p.home-att-text', a.text),
        a.hint ? h('p.home-att-hint', a.hint) : null,
        detailsBox(a.details !== a.text ? a.details : '', 'home-details')),
      h('div.home-att-actions',
        h('button.small.ghost', { type: 'button', onclick: action(() => dismissAlert(a.id, refresh)) }, 'Dismiss'),
        a.link ? link(a.link, h('span.button.small', 'Look', icon('chevron-right'))) : null))))
      : h('div.home-clear', icon('circle-check'), h('span', attentionHasAlerts
        ? 'Nothing else to report. Problems are listed under Needs your attention.'
        : 'No alerts. TrueNAS will list problems here as soon as it notices them.')),
    notes.length > 5 ? link('/system/alerts', `And ${notes.length - 5} more`) : null);
}
