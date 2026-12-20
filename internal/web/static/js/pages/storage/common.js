// Small helpers shared by the storage pages and the setup wizard.
import { h, pill, bytes, ago, link, icon, percent } from '../../ui.js';

const tones = { good: 'ok', attention: 'warn', failing: 'bad' };
const NS = 'http://www.w3.org/2000/svg';

export function tone(v) {
  return tones[v && v.level] || 'muted';
}

// A pill for a verdict ({level, title}).
export function healthPill(v) {
  return pill((v && v.title) || 'Unknown', tone(v));
}

// Reasons as a short list with a status icon per line, or nothing. Reasons of a
// healthy verdict are notes, not problems, so they read as quiet lines.
export function reasons(v, cls = '') {
  if (!v || !v.reasons || !v.reasons.length) return null;
  const t = tone(v);
  const ic = t === 'bad' ? 'circle-alert' : t === 'warn' ? 'triangle-alert' : 'info';
  return h('ul.st-reasons.' + (t === 'ok' || t === 'muted' ? 'quiet' : t) + cls, v.reasons.map((r) => h('li', icon(ic), h('span', r))));
}

// A size as the shared formatter writes it, with the exact number of bytes on hover.
// shown lets a caller display a value nudged by addUp while the hover keeps the truth.
export function size(n, shown = n) {
  if (n === null || n === undefined || isNaN(n)) return bytes(n);
  return h('span.st-size', { title: `${Math.round(Number(n)).toLocaleString()} bytes` }, bytes(shown));
}

// The unit and display step the shared formatter uses for n, read from what it
// writes (decimal units; 4.4 TB has a step of 0.1 TB, 707 GB a step of 1 GB).
function stepOf(n) {
  let i = 0; let v = Math.abs(n);
  while (v >= 1000 && i < 5) { v /= 1000; i++; }
  const unit = 1000 ** i;
  const num = /^[^\d]*([\d.,\s\u00a0\u202f]+)/.exec(String(bytes(n))) || ['', ''];
  const dec = /[.,](\d+)\s*$/.exec(num[1].trim());
  return { unit, step: unit / 10 ** (dec ? dec[1].length : 0) };
}

// Values to show for parts of a total so that, once rounded for display, they
// add up to the total shown next to them (used + free = total on one card).
// Parts shown more finely than the total (707 GB next to 13.2 TB) are left as
// they are; the rounding difference goes to the biggest part shown at the
// total's precision. Only the shown values change, never by more than the
// rounding of the total.
export function addUp(parts, total) {
  if (!total || parts.some((p) => !(p >= 0))) return parts;
  const { step } = stepOf(total);
  const coarse = parts.map((p) => stepOf(p).step === step);
  const out = parts.map((p, i) => (coarse[i] ? Math.round(p / step) * step : p));
  let big = -1;
  parts.forEach((p, i) => { if (coarse[i] && (big < 0 || p > parts[big])) big = i; });
  if (big < 0) return parts;
  const rest = out.reduce((a, p, i) => (i === big ? a : a + p), 0);
  const want = Math.round((Math.round(total / step) * step - rest) / step) * step;
  if (want > 0 && stepOf(want).step === step) out[big] = want;
  return out;
}

// Used, free and total of something as a small sum: two lines with a swatch
// that matches the ring, a rule, then the total, so the parts visibly add up.
export function spaceSum(used, free, total) {
  const [u, f] = addUp([used, free], total);
  const line = (cls, label, value, shown) => h('div.st-sum-line' + cls,
    h('span.st-swatch' + cls, { 'aria-hidden': 'true' }), h('span.st-sum-k', label), h('strong.st-sum-v', size(value, shown)));
  return h('div.st-space',
    line('.used', 'Used', used, u),
    line('.free', 'Free', free, f),
    h('div.st-sum-line.total', h('span.st-sum-k', 'Total'), h('strong.st-sum-v', size(total))));
}

export function temp(t) {
  return t === null || t === undefined ? '–' : `${Math.round(t)} °C`;
}

// Same limits the server uses for its verdict: from warm to hot.
const tempLimits = { HDD: [46, 55], SSD: [60, 70] };
export function tempTone(t, type) {
  if (t === null || t === undefined || t <= 0) return 'muted';
  const [warm, hot] = tempLimits[type === 'SSD' ? 'SSD' : 'HDD'];
  return t >= hot ? 'bad' : t >= warm ? 'warn' : 'ok';
}

// Temperature with a thermometer, coloured when warm.
export function tempTag(t, type) {
  return h('span.st-temp.' + tempTone(t, type), icon('thermometer'), temp(t));
}

export function diskKind(type) {
  return type === 'SSD' ? 'SSD' : 'Hard drive';
}

// "4 TB hard drive" style label for a disk.
export function diskLabel(d) {
  return `${bytes(d.size)} ${diskKind(d.type).toLowerCase()}`;
}

// A drive icon in a tile, with a small health dot in its corner.
export function diskIcon(d, big = false) {
  const t = d && d.verdict ? tone(d.verdict) : 'muted';
  return h('span.st-drive' + (big ? '.big' : '') + '.' + t, { 'aria-hidden': 'true' },
    icon(d && d.type === 'SSD' ? 'microchip' : 'hard-drive'), h('span.st-drive-dot'));
}

// A small coloured chip for one disk inside a pool, linking to its page.
export function diskChip(m) {
  const name = m.disk || 'missing disk';
  const t = m.disk ? tone(m.verdict) : 'bad';
  const inner = [
    h('span.st-chip-ico', icon(m.type === 'SSD' ? 'microchip' : 'hard-drive')),
    h('span.st-chip-text', h('strong', name), m.size ? h('small', bytes(m.size)) : null),
    h('span.st-dot.' + t, { 'aria-hidden': 'true' }),
  ];
  const title = m.verdict ? `${name}: ${m.verdict.title}` : name;
  return m.disk ? h('span.st-chip.' + t, { title }, link(`/storage/disks/${encodeURIComponent(m.disk)}`, inner))
    : h('span.st-chip.' + t, { title }, h('span.st-chip-in', inner));
}

// How many disks of a group hold protection rather than files.
export function parityOf(type, n) {
  const t = String(type || '').toUpperCase();
  const m = /^RAIDZ(\d)$/.exec(t);
  if (m) return Math.min(Number(m[1]), n);
  if (t === 'MIRROR') return Math.max(n - 1, 0);
  if (/^DRAID(\d)/.test(t)) return Number(/^DRAID(\d)/.exec(t)[1]);
  return 0;
}

// A strip of blocks, one per disk: space for files, then protection, then spares.
export function layoutBar(type, n, spares = 0) {
  const p = parityOf(type, n);
  const blocks = Array.from({ length: n }, (_, i) => h('span.st-seg' + (i >= n - p ? '.prot' : '')));
  for (let i = 0; i < spares; i++) blocks.push(h('span.st-seg.spare'));
  const words = [`${n - p} of ${n} disks hold files`, `${p} hold protection`];
  if (spares) words.push(`${spares} spare${spares === 1 ? '' : 's'}`);
  return h('div.st-segs', { role: 'img', 'aria-label': words.join(', ') }, blocks);
}

// The key to the block strip: only the kinds of block that are shown.
export function layoutKey({ prot = true, spare = false } = {}) {
  const item = (cls, text) => h('span', h('span.st-key' + cls, { 'aria-hidden': 'true' }), text);
  return h('div.st-legend', item('', 'Holds files'), prot ? item('.prot', 'Holds protection') : null, spare ? item('.spare', 'Spare') : null);
}

// A ring showing how full something is, with the percentage in the middle.
// The arc has square ends and a small minimum length, so a nearly empty pool
// shows a short clean sliver instead of a round blob.
export function ring(used, total, size = 'md') {
  const exact = total ? (used / total) * 100 : 0;
  const p = percent(used, total);
  const t = p >= 90 ? 'bad' : p >= 80 ? 'warn' : 'ok';
  const R = 44; const C = 2 * Math.PI * R;
  const svg = (tag, attrs) => {
    const el = document.createElementNS(NS, tag);
    for (const [k, v] of Object.entries(attrs)) el.setAttribute(k, v);
    return el;
  };
  const arc = exact > 0 ? Math.max((C * Math.min(exact, 100)) / 100, C * 0.012) : 0;
  const s = svg('svg', { viewBox: '0 0 100 100', 'aria-hidden': 'true' });
  s.append(svg('circle', { cx: '50', cy: '50', r: String(R), class: 'st-ring-track', fill: 'none', 'stroke-width': '8' }));
  if (arc) {
    s.append(svg('circle', { cx: '50', cy: '50', r: String(R), class: 'st-ring-fill', fill: 'none', 'stroke-width': '8', 'stroke-linecap': 'butt',
      'stroke-dasharray': `${arc.toFixed(2)} ${C.toFixed(2)}`, transform: 'rotate(-90 50 50)' }));
  }
  const label = exact > 0 && exact < 1 ? '<1%' : `${p}%`;
  return h('div.st-ring.' + size + '.' + t, { role: 'img', 'aria-label': `${label} used` }, s,
    h('span.st-ring-label', h('strong', label), h('small', 'used')));
}

// A stat block: big number, muted label.
export function stat(value, label, extra = '') {
  return h('div.st-stat' + extra, h('div.st-stat-num', value), h('div.st-stat-label', label));
}

export const dayNames = { 1: 'Mondays', 2: 'Tuesdays', 3: 'Wednesdays', 4: 'Thursdays', 5: 'Fridays', 6: 'Saturdays', 7: 'Sundays', 0: 'Sundays', '*': 'every day' };

export function scheduleText(s) {
  if (!s) return 'No automatic check is set up.';
  if (!s.enabled) return 'Automatic checks are turned off.';
  const hour = `${String(s.hour || '00').padStart(2, '0')}:${String(s.minute || '00').padStart(2, '0')}`;
  const day = dayNames[s.day] || `day ${s.day}`;
  return `TrueNAS looks ${day === 'every day' ? 'every day' : 'on ' + day} at ${hour} and runs a check when the last one is more than ${s.every_days} days old.`;
}

// One line about the latest integrity check of a pool.
export function checkText(p) {
  const s = p.scan;
  if (s && s.running) {
    const pct = Math.round(s.percent || 0);
    return s.kind === 'repair' ? `A replacement disk is being filled in: ${pct}% done.` : `Checking now: ${pct}% done.`;
  }
  if (p.last_check) {
    const found = s && s.kind === 'check' && s.errors ? `found ${s.errors} problem${s.errors === 1 ? '' : 's'}` : 'no problems found';
    return `Last checked ${ago(p.last_check)}, ${found}.`;
  }
  if (s && s.canceled) return 'The last check was stopped before it finished.';
  return 'Not checked yet.';
}

// The tone of the latest check: ok when it ran clean, warn when it found something.
export function checkTone(p) {
  const s = p.scan;
  if (s && s.running) return 'accent';
  if (p.last_check) return s && s.kind === 'check' && s.errors ? 'warn' : 'ok';
  return 'muted';
}

// "1 more disk can fail" in plain words.
export function canFailText(n, more = true) {
  if (!n) return more ? 'No disk can fail' : 'No protection';
  return `${n}${more ? ' more' : ''} disk${n === 1 ? '' : 's'} can fail`;
}

// A chevron link at the end of a row.
export function goLink(path, label) {
  const a = link(path, icon('chevron-right'));
  a.className = 'st-row-go';
  a.setAttribute('aria-label', label);
  return a;
}

// "← Storage" style link back to the page above.
export function backLink(path, label) {
  const a = link(path, icon('arrow-left'), label);
  a.className = 'back-link';
  return a;
}
