// Live usage per app (CPU, memory, network) from GET /api/apps/usage, which
// OpenHex reads from TrueNAS's app.stats events. Small numbers with a line on
// the app cards, and a chart on an app's own page.
import { h, get, bytes, num, icon } from '../../ui.js';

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
const KEEP = 40;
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

// A small line chart. set(values, max) redraws it; values are drawn from
// left to right, newest last, scaled to max (or the largest value).
export function lineChart(cls = '', { w = 120, h: ht = 32, keep = KEEP, min = keep } = {}) {
  const base = svg('line', { x1: '0', x2: String(w), y1: String(ht - .5), y2: String(ht - .5), class: 'apps-chart-base' });
  const line = svg('path', { fill: 'none', class: 'apps-chart-line', 'vector-effect': 'non-scaling-stroke' });
  const el = svg('svg', { viewBox: `0 0 ${w} ${ht}`, preserveAspectRatio: 'none', class: 'apps-chart ' + cls, 'aria-hidden': 'true' }, base, line);
  return {
    el,
    set(values, max) {
      const vs = values.slice(-keep);
      if (vs.length < 2) { line.setAttribute('d', ''); return; }
      const top = Math.max(max || 0, ...vs, 1e-9) * 1.12;
      // Spread few points over the width until there are `min` of them.
      const step = w / (Math.max(vs.length, Math.min(min, keep)) - 1);
      const x0 = w - (vs.length - 1) * step;
      line.setAttribute('d', vs.map((v, i) => `${i ? 'L' : 'M'}${(x0 + i * step).toFixed(1)},${(ht - 1.5 - (v / top) * (ht - 4)).toFixed(1)}`).join(''));
    },
  };
}

// CPU and memory of one app for its card: two numbers, each with a small line.
export function usageStrip(name) {
  const cpuVal = h('strong.apps-use-val', '–');
  const memVal = h('strong.apps-use-val', '–');
  const cpuLine = lineChart('', { w: 96, h: 22, keep: 30, min: 8 });
  const memLine = lineChart('', { w: 96, h: 22, keep: 30, min: 8 });
  const cell = (ic, label, val, chart) => h('div.apps-use',
    h('div.apps-use-top', h('span.apps-use-label', icon(ic), label), val), chart.el);
  const el = h('div.apps-usage', { 'aria-label': 'Live usage' },
    cell('cpu', 'CPU', cpuVal, cpuLine), cell('memory-stick', 'Memory', memVal, memLine));
  const update = (u) => {
    if (!u) { cpuVal.textContent = '–'; memVal.textContent = '–'; return; }
    cpuVal.textContent = cpuText(u.cpu);
    memVal.textContent = memText(u.memory);
    const hist = historyOf(name);
    cpuLine.set(hist.map((s) => s[1]), 2);
    memLine.set(hist.map((s) => s[2]));
  };
  return { el, update };
}

// The "Live usage" card body on an app's page: current CPU, memory and
// network with a chart of the last few minutes each.
export function usagePanel(name) {
  const mk = (ic, label, sub) => {
    const val = h('div.apps-live-val', '–');
    const note = h('div.apps-live-note', sub);
    const chart = lineChart('', { w: 300, h: 72, keep: 150, min: 12 });
    return { val, note, chart, el: h('div.apps-live', h('div.apps-live-label', icon(ic), label), val, note, chart.el) };
  };
  const cpu = mk('cpu', 'CPU', 'of the whole NAS');
  const mem = mk('memory-stick', 'Memory', 'in use now');
  const net = mk('network', 'Network', 'in and out');
  const status = h('p.hint.apps-live-status', 'Reading live numbers from TrueNAS…');
  const el = h('div.apps-live-body', h('div.apps-live-grid', cpu.el, mem.el, net.el), status);
  const update = (r) => {
    const u = (r.apps || []).find((x) => x.name === name);
    if (r.source === 'unavailable') {
      status.textContent = r.reason || 'TrueNAS is not sending live numbers right now.';
      status.classList.add('warn');
    } else {
      status.classList.remove('warn');
      status.textContent = u ? 'Updated every few seconds. The charts show the last five minutes.' : 'TrueNAS has not reported numbers for this app yet.';
    }
    if (!u) return;
    const hist = historyOf(name);
    cpu.val.textContent = cpuText(u.cpu);
    mem.val.textContent = memText(u.memory);
    net.val.textContent = rateText((u.net_in || 0) + (u.net_out || 0));
    net.note.textContent = `${rateText(u.net_in)} in · ${rateText(u.net_out)} out`;
    const peak = Math.max(0, ...hist.map((s) => s[1]));
    cpu.note.textContent = hist.length > 3 ? `of the whole NAS · peak ${cpuText(peak)}` : 'of the whole NAS';
    cpu.chart.set(hist.map((s) => s[1]), 2);
    mem.chart.set(hist.map((s) => s[2]));
    net.chart.set(hist.map((s) => (s[3] || 0) + (s[4] || 0)));
  };
  return { el, update };
}
