// Live usage per app (CPU, memory, network) from GET /api/apps/usage, which
// OpenHex reads from TrueNAS's app.stats events. Plain numbers in the app list,
// and on an app's own page a chart per measure with labelled values and times.
import { h, get, bytes, num, dateTime } from '../../ui.js';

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
const H = 120;

// One measure over the last five minutes: values on the left, times below.
function chart(label, fmt, floor) {
  const line = svg('path', { class: 'apps-chart-line', fill: 'none', 'vector-effect': 'non-scaling-stroke' });
  const grid = [0, .5, 1].map((f) => svg('line', { x1: '0', x2: String(W), y1: String(H - f * H), y2: String(H - f * H),
    class: f === 0 ? 'apps-chart-base' : 'apps-chart-grid', 'vector-effect': 'non-scaling-stroke' }));
  const plot = svg('svg', { viewBox: `0 -2 ${W} ${H + 4}`, preserveAspectRatio: 'none', class: 'apps-chart', 'aria-hidden': 'true' }, ...grid, line);
  const yTop = h('span');
  const yMid = h('span');
  const yZero = h('span', '0');
  const xs = [h('span'), h('span'), h('span')];
  const now = h('strong.apps-measure-now', '–');
  const peak = h('span.apps-measure-peak');
  const fig = h('figure.apps-measure', { 'aria-label': label },
    h('figcaption', h('h3', label), h('p.apps-measure-val', now, peak)),
    h('div.apps-chart-box',
      h('div.apps-chart-y', yTop, yMid, yZero),
      plot,
      h('div.apps-chart-x', xs)));
  return {
    el: fig,
    set(points) {
      // points: [[unix, value], ...], oldest first
      if (!points.length) { now.textContent = '–'; peak.textContent = ''; line.setAttribute('d', ''); return; }
      const end = points[points.length - 1][0];
      const start = end - WINDOW;
      const shown = points.filter((p) => p[0] >= start);
      const top = niceMax(Math.max(floor, ...shown.map((p) => p[1])));
      yTop.textContent = fmt(top);
      yMid.textContent = fmt(top / 2);
      xs[0].textContent = dateTime(start, 'time');
      xs[1].textContent = dateTime(start + WINDOW / 2, 'time');
      xs[2].textContent = dateTime(end, 'time');
      now.textContent = fmt(shown[shown.length - 1][1]);
      const max = Math.max(...shown.map((p) => p[1]));
      peak.textContent = shown.length > 3 ? ` now, highest ${fmt(max)}` : ' now';
      line.setAttribute('d', shown.length < 2 ? '' : shown.map((p, i) =>
        `${i ? 'L' : 'M'}${(((p[0] - start) / WINDOW) * W).toFixed(1)},${(H - (p[1] / top) * H).toFixed(1)}`).join(''));
    },
  };
}

// The usage section body on an app's page: CPU, memory and network, each a
// labelled chart of the last five minutes, and a line on where the numbers come from.
export function usagePanel(name) {
  const cpu = chart('CPU', cpuText, 1);
  const mem = chart('Memory', (v) => (v ? bytes(v) : '0'), 1e6);
  const net = chart('Network, in and out', rateText, 1e3);
  const status = h('p.hint.apps-usage-status', 'Reading live numbers from TrueNAS…');
  const el = h('div.apps-usage', h('div.card.apps-measures', cpu.el, mem.el, net.el), status);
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
