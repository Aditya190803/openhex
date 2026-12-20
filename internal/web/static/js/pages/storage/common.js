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

// Reasons as a short list with a status icon per line, or nothing.
export function reasons(v, cls = '') {
  if (!v || !v.reasons || !v.reasons.length) return null;
  const t = tone(v);
  const ic = t === 'bad' ? 'circle-alert' : t === 'warn' ? 'triangle-alert' : 'info';
  return h('ul.st-reasons.' + (t === 'muted' ? 'ok' : t) + cls, v.reasons.map((r) => h('li', icon(ic), h('span', r))));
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

// A strip of n blocks, one per disk: space for files, then protection.
export function layoutBar(type, n) {
  const p = parityOf(type, n);
  const blocks = Array.from({ length: n }, (_, i) => h('span.st-seg' + (i >= n - p ? '.prot' : '')));
  return h('div.st-segs', { role: 'img', 'aria-label': `${n - p} of ${n} disks hold files, ${p} hold protection` }, blocks);
}

// A ring showing how full something is, with the percentage in the middle.
export function ring(used, total, size = 'md') {
  const p = percent(used, total);
  const t = p >= 90 ? 'bad' : p >= 80 ? 'warn' : 'ok';
  const R = 42; const C = 2 * Math.PI * R;
  const svg = (tag, attrs) => {
    const el = document.createElementNS(NS, tag);
    for (const [k, v] of Object.entries(attrs)) el.setAttribute(k, v);
    return el;
  };
  const s = svg('svg', { viewBox: '0 0 100 100', 'aria-hidden': 'true' });
  s.append(
    svg('circle', { cx: '50', cy: '50', r: String(R), class: 'st-ring-track', fill: 'none', 'stroke-width': '10' }),
    svg('circle', { cx: '50', cy: '50', r: String(R), class: 'st-ring-fill', fill: 'none', 'stroke-width': '10', 'stroke-linecap': 'round',
      'stroke-dasharray': `${Math.max((C * Math.min(p, 100)) / 100, p > 0 ? 2 : 0)} ${C}`, transform: 'rotate(-90 50 50)' }));
  return h('div.st-ring.' + size + '.' + t, { role: 'img', 'aria-label': `${p}% used` }, s,
    h('span.st-ring-label', h('strong', `${p}%`), h('small', 'used')));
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

export function poolSpace(p) {
  return `${bytes(p.used)} used of ${bytes(p.size)}, ${bytes(p.free)} free`;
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
