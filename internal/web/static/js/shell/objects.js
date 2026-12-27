// OpenHex's own small drawings of the things on a NAS: the box, a drive, a
// folder. Two tones and a light detail, coloured by the --o tokens in app.css
// so they follow light and dark. They stand for real things on the page (this
// drive, that folder); they are never decoration.
const NS = 'http://www.w3.org/2000/svg';

function svg(tag, attrs, ...kids) {
  const el = document.createElementNS(NS, tag);
  for (const [k, v] of Object.entries(attrs)) el.setAttribute(k, v);
  el.append(...kids);
  return el;
}
const rect = (x, y, width, height, rx, fill, more = {}) => svg('rect', { x, y, width, height, rx, fill, ...more });
const art = (size, cls, ...kids) => svg('svg', { width: size, height: size, viewBox: '0 0 48 48', class: `obj ${cls}`, 'aria-hidden': 'true', focusable: 'false' }, ...kids);

// One drive. state: 'ok' in a pool, 'free' not used, 'hot' or 'bad' needs a look.
export function driveArt(size = 48, state = 'ok') {
  const c = { hot: ['var(--o-hot1)', 'var(--o-hot3)'], bad: ['var(--o-bad1)', 'var(--o-bad3)'], free: ['var(--o-off1)', 'var(--o-off3)'] }[state] || ['var(--o1)', 'var(--o3)'];
  return art(size, 'obj-drive', rect(11, 3, 26, 42, 4.5, c[0]), rect(15, 7, 18, 10, 2.5, c[1]),
    ...[22, 27, 32].map((y) => rect(15, y, 18, 2.4, 1.2, '#000', { opacity: '.2' })),
    rect(15, 38.4, 5, 3, 1, state === 'ok' ? 'var(--o-led)' : c[1]));
}

// The box with its drives: one bay per drive, up to six.
export function boxArt(size = 48, drives = 4, state = 'ok') {
  const n = Math.max(1, Math.min(6, drives || 1));
  const w = 37.4 / n;
  const bay = state === 'bad' ? 'var(--o-bad1)' : 'var(--o1)';
  const kids = [rect(2, 3, 44, 40, 6, 'var(--o2)')];
  for (let i = 0; i < n; i++) {
    const x = 5.5 + i * w;
    kids.push(rect(x, 7, w - 1.2, 34, 2.5, bay), rect(x + 2, 9.5, Math.max(1, w - 5.2), 7, 1.5, 'var(--o3)'), rect(x + (w - 1.2) / 2 - 1.3, 34, 2.6, 2.6, 0.8, 'var(--o-led)'));
  }
  kids.push(rect(8, 43, 7, 2.5, 1, 'var(--o2)'), rect(33, 43, 7, 2.5, 1, 'var(--o2)'));
  return art(size, 'obj-box', ...kids);
}

export function folderArt(size = 48, { locked = false } = {}) {
  const kids = [svg('path', { d: 'M4 12a4 4 0 0 1 4-4h10.5a4 4 0 0 1 2.9 1.2L24.5 13H40a4 4 0 0 1 4 4v3H4z', fill: 'var(--o2)' }),
    svg('path', { d: 'M4 18.5h40V37a4 4 0 0 1-4 4H8a4 4 0 0 1-4-4z', fill: 'var(--o1)' })];
  if (locked) kids.push(rect(18, 28, 12, 9, 2, 'var(--o-on)'), svg('path', { d: 'M20.5 28v-2.5a3.5 3.5 0 0 1 7 0V28', fill: 'none', stroke: 'var(--o-on)', 'stroke-width': '2' }));
  else kids.push(rect(9, 33, 14, 3, 1.5, 'var(--o3)'));
  return art(size, 'obj-folder', ...kids);
}

// How full something is, as a ring with its number inside. label is read aloud.
export function ring(percent, { size = 84, label = '' } = {}) {
  const w = size * 0.13; const r = (size - w) / 2; const len = 2 * Math.PI * r; const c = size / 2;
  const p = Math.max(0, Math.min(100, percent || 0));
  const base = { cx: c, cy: c, r, fill: 'none', 'stroke-width': w };
  const t = svg('text', { x: c, y: c, dy: '.36em', 'text-anchor': 'middle', 'font-size': size * 0.24, fill: 'currentColor' });
  t.textContent = p > 0 && p < 1 ? '<1%' : `${Math.round(p)}%`;
  return svg('svg', { width: size, height: size, viewBox: `0 0 ${size} ${size}`, class: 'ring' + (p >= 90 ? ' bad' : p >= 80 ? ' warn' : ''), role: 'img', 'aria-label': label || `${Math.round(p)}% used` },
    svg('circle', { ...base, class: 'ring-track' }),
    svg('circle', { ...base, class: 'ring-fill', 'stroke-dasharray': `${Math.max((len * p) / 100, 0.1).toFixed(2)} ${len.toFixed(2)}`, transform: `rotate(-90 ${c} ${c})` }), t);
}
