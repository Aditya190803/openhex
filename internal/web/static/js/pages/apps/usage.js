// Live usage per app (CPU, memory, network) from GET /api/apps/usage, which
// OpenHex reads from TrueNAS's app.stats events. Plain numbers in the app list,
// and on an app's own page a chart per measure with labelled values and times.
import { h, get, bytes, num, dateTime, card } from '../../ui.js';

const NS = 'http://www.w3.org/2000/svg';
const svg = (tag, attrs = {}, ...kids) => {
  const el = document.createElementNS(NS, tag);
  for (const [k, v] of Object.entries(attrs)) el.setAttribute(k, v);
  el.append(...kids);
  return el;
};

export const cpuText = (v) => `${num(v, { minimumFractionDigits: 1, maximumFractionDigits: 1 })}%`;
export const memText = (v) => (v ? bytes(v) : '0 MB');
export const rateText = (v) => `${bytes(v || 0)}/s`;

// Recent samples per app, kept across re-renders: name -> [[unix, cpu, mem, in, out]].
const recent = new Map();
const KEEP = 200;
function remember(name, sample) {
  const list = recent.get(name) || [];
  if (!list.length || list[list.length - 1][0] < sample[0]) list.push(sample);
  if (list.length > KEEP) list.splice(0, list.length - KEEP);
  recent.set(name, list);
  return list;
}

// Poll the usage every few seconds while `anchor` is on the page. onData gets
// the reply; it is called right away with what is already known.
export function watchUsage(anchor, onData, { app = null, ms = 2500 } = {}) {
  let first = true;
  let stopped = false;
  const tick = async () => {
    if (stopped || !anchor.isConnected) return;
    if (!document.hidden) {
      try {
        const q = !first ? '' : app ? `?app=${encodeURIComponent(app)}` : '?history=1';
        const r = await get('/api/apps/usage' + q);
        const now = r.updated ? Math.floor(new Date(r.updated).getTime() / 1000) : Math.floor(Date.now() / 1000);
        if (r.histories) for (const [n, hist] of Object.entries(r.histories)) for (const s of hist) remember(n, s);
        if (r.history && app) { recent.set(app, []); for (const s of r.history) remember(app, s); }
        for (const u of r.apps || []) remember(u.name, [now, u.cpu, u.memory, u.net_in, u.net_out]);
        first = false;
        if (anchor.isConnected) onData(r);
        if (r.source === 'unavailable') ms = Math.max(ms, 15000);
      } catch { ms = Math.min(ms * 2, 20000); }
    }
    if (anchor.isConnected) setTimeout(tick, ms);
  };
  setTimeout(tick, 0); // after the caller has put anchor on the page
  return () => { stopped = true; };
}

export const historyOf = (name) => recent.get(name) || [];

// The smallest round number at or above v: 1, 2, 2.5, 5 times a power of ten.
function niceMax(v) {
  if (!(v > 0)) return 1;
  const p = 10 ** Math.floor(Math.log10(v));
  for (const m of [1, 2, 2.5, 5, 10]) if (v <= m * p) return m * p;
  return 10 * p;
}

const WINDOW = 300; // seconds shown: the last five minutes
const W = 600;
const H = 80;

// One measure over the last five minutes, drawn like Home's charts: a stat
// (label, value now, the highest) over a line chart with its scale and times.
function chart(label, fmt, floor) {
  const layer = svg('g', {});
  const grid = svg('g', { class: 'apps-chart-grid' },
    svg('line', { class: 'top', x1: '0', x2: String(W), y1: '0.5', y2: '0.5' }),
    svg('line', { class: 'mid', x1: '0', x2: String(W), y1: String(H / 2), y2: String(H / 2) }),
    svg('line', { class: 'base', x1: '0', x2: String(W), y1: String(H - 0.5), y2: String(H - 0.5) }));
  const plot = svg('svg', { viewBox: `0 0 ${W} ${H}`, preserveAspectRatio: 'none', class: 'apps-chart', role: 'img', 'aria-label': `${label} over the last five minutes` }, grid, layer);
  const top = h('span.apps-chart-top', '');
  const xs = [h('span'), h('span'), h('span', 'Now')];
  const value = h('span.stat-value', '–');
  const sub = h('span.stat-sub', 'Waiting for numbers');
  const el = h('figure.apps-measure', { 'aria-label': label },
    h('figcaption.stat', h('span.stat-label', label), value, sub),
    h('div.apps-chart-box', top, plot, h('div.apps-chart-axis', { 'aria-hidden': 'true' }, xs)));
  return {
    el,
    set(points) {
      // points: [[unix, value], ...], oldest first
      layer.replaceChildren();
      if (!points.length) { value.textContent = '–'; sub.textContent = 'Waiting for numbers'; return; }
      const end = points[points.length - 1][0];
      const start = end - WINDOW;
      const shown = points.filter((p) => p[0] >= start);
      const max = Math.max(...shown.map((p) => p[1]));
      const peak = niceMax(Math.max(floor, max));
      top.textContent = fmt(peak);
      xs[0].textContent = dateTime(start, 'time');
      xs[1].textContent = dateTime(start + WINDOW / 2, 'time');
      value.textContent = fmt(shown[shown.length - 1][1]);
      sub.textContent = shown.length > 3 ? `Highest ${fmt(max)} in 5 minutes` : 'Just started';
      if (shown.length < 2) return;
      const x = (t) => (((t - start) / WINDOW) * W).toFixed(1);
      const y = (v) => (H - 1 - (Math.min(Math.max(0, v), peak) / peak) * (H - 3)).toFixed(1);
      const d = shown.map((p, i) => `${i ? 'L' : 'M'}${x(p[0])} ${y(p[1])}`).join(' ');
      layer.append(
        svg('path', { class: 'apps-chart-area', d: `${d} L${x(shown[shown.length - 1][0])} ${H} L${x(shown[0][0])} ${H} Z` }),
        svg('path', { class: 'apps-chart-line', d, fill: 'none', 'vector-effect': 'non-scaling-stroke' }));
    },
  };
}

// The Usage card on an app's page: CPU, memory and network, each a labelled
// chart of the last five minutes. Its secondary line says where the numbers
// come from, or why there are none.
export function usagePanel(name) {
  const cpu = chart('CPU', cpuText, 1);
  const mem = chart('Memory', (v) => (v ? bytes(v) : '0 MB'), 1e6);
  const net = chart('Network, in and out', rateText, 1e3);
  const el = card({ title: 'Usage', sub: 'Reading live numbers from TrueNAS…', cls: 'apps-usage' },
    h('div.apps-measures', cpu.el, mem.el, net.el));
  const status = el.querySelector('.card-head p');
  const update = (r) => {
    const u = (r.apps || []).find((x) => x.name === name);
    if (r.source === 'unavailable') {
      status.textContent = r.reason || 'TrueNAS is not sending live numbers right now.';
    } else {
      status.textContent = u ? 'The last five minutes, updated every few seconds. CPU is a share of the whole NAS.'
        : 'TrueNAS has not reported numbers for this app yet.';
    }
    if (!u) return;
    const hist = historyOf(name);
    cpu.set(hist.map((s) => [s[0], s[1]]));
    mem.set(hist.map((s) => [s[0], s[2]]));
    net.set(hist.map((s) => [s[0], (s[3] || 0) + (s[4] || 0)]));
  };
  return { el, update };
}
