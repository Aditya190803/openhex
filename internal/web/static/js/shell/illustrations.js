// Small, calm line illustrations for empty states. Flat shapes in neutral
// tones (colours come from the CSS classes ill-*, so both themes work), with
// the empty state's own icon in a round badge. Drawn for OpenHex.
import { icon } from '../icons.js';

const NS = 'http://www.w3.org/2000/svg';

function el(tag, attrs, ...kids) {
  const e = document.createElementNS(NS, tag);
  for (const [k, v] of Object.entries(attrs || {})) e.setAttribute(k, v);
  for (const k of kids) if (k) e.append(k);
  return e;
}
const rect = (x, y, w, h, r, cls) => el('rect', { x, y, width: w, height: h, rx: r, class: cls });
const line = (x, y, w, cls = 'ill-text') => rect(x, y, w, 4, 2, cls);
const circle = (cx, cy, r, cls) => el('circle', { cx, cy, r, class: cls });
const path = (d, cls) => el('path', { d, class: cls });

// Each scene fits a 160 x 104 box and leaves the lower right for the badge.
const SCENES = {
  stack: () => [
    rect(44, 14, 76, 56, 8, 'ill-card ill-back'),
    rect(36, 22, 84, 60, 9, 'ill-card'),
    line(48, 36, 40), line(48, 46, 58, 'ill-text ill-soft'), line(48, 56, 30, 'ill-text ill-soft'),
  ],
  folder: () => [
    rect(46, 16, 54, 44, 5, 'ill-card ill-back'), line(54, 26, 28, 'ill-text ill-soft'), line(54, 34, 36, 'ill-text ill-soft'),
    path('M28 34a6 6 0 0 1 6-6h22l8 8h52a6 6 0 0 1 6 6v38a6 6 0 0 1-6 6H34a6 6 0 0 1-6-6z', 'ill-card'),
    line(40, 72, 30, 'ill-text ill-soft'),
  ],
  drives: () => [0, 1, 2].map((i) => el('g', {},
    rect(34, 14 + i * 24, 88, 20, 6, 'ill-card'),
    line(44, 22 + i * 24, 34, 'ill-text ill-soft'),
    circle(110, 24 + i * 24, 2.6, i === 2 ? 'ill-led ill-off' : 'ill-led'))),
  apps: () => [
    rect(28, 12, 100, 74, 9, 'ill-card'),
    path('M28 30h100', 'ill-rule'),
    circle(38, 21, 2.4, 'ill-dot'), circle(46, 21, 2.4, 'ill-dot'), circle(54, 21, 2.4, 'ill-dot'),
    ...[0, 1, 2].flatMap((c) => [0, 1].map((r) => rect(40 + c * 28, 38 + r * 22, 20, 16, 4,
      c === 1 && r === 1 ? 'ill-slot' : 'ill-tile'))),
  ],
  people: () => [
    rect(26, 16, 104, 68, 10, 'ill-card'),
    circle(60, 40, 9, 'ill-tile'), path('M44 70a16 13 0 0 1 32 0z', 'ill-tile'),
    circle(96, 40, 9, 'ill-tile ill-soft-fill'), path('M80 70a16 13 0 0 1 32 0z', 'ill-tile ill-soft-fill'),
  ],
  backup: () => [
    rect(48, 12, 70, 50, 8, 'ill-card ill-back'),
    rect(40, 20, 78, 54, 8, 'ill-card'),
    path('M64 47a15 15 0 1 0 4.4-10.6', 'ill-stroke'), path('M64 33v6h6', 'ill-stroke'),
    path('M79 40v8l5 3', 'ill-stroke'),
  ],
  search: () => [
    rect(30, 14, 84, 66, 9, 'ill-card'),
    line(42, 28, 44), line(42, 38, 56, 'ill-text ill-soft'), line(42, 48, 36, 'ill-text ill-soft'), line(42, 58, 50, 'ill-text ill-soft'),
    circle(98, 56, 15, 'ill-lens'), path('M109 67l12 12', 'ill-stroke ill-thick'),
  ],
  screen: () => [
    rect(30, 12, 96, 62, 8, 'ill-card'),
    rect(38, 20, 80, 46, 4, 'ill-tile ill-soft-fill'),
    path('M70 74v10M86 74v10M60 86h36', 'ill-stroke'),
  ],
  bell: () => [
    rect(30, 22, 96, 22, 7, 'ill-card ill-back'),
    rect(26, 32, 104, 26, 8, 'ill-card'), circle(40, 45, 4, 'ill-dot'), line(50, 43, 50, 'ill-text ill-soft'),
    rect(30, 64, 96, 18, 7, 'ill-card ill-back'),
  ],
};

const BY_ICON = {
  folder: 'folder', 'folder-open': 'folder', 'folder-plus': 'folder', 'folder-lock': 'folder', file: 'folder', 'file-text': 'folder',
  image: 'folder', 'file-image': 'folder', 'folder-sync': 'folder', 'folder-input': 'folder', 'folder-output': 'folder',
  'hard-drive': 'drives', database: 'drives', layers: 'drives', server: 'drives', 'disc-3': 'drives', 'hard-drive-download': 'drives',
  'hard-drive-upload': 'drives', usb: 'drives',
  'layout-grid': 'apps', package: 'apps', 'package-plus': 'apps', boxes: 'apps', box: 'apps', container: 'apps', puzzle: 'apps', 'grid-2x2': 'apps',
  users: 'people', user: 'people', 'user-plus': 'people', 'users-round': 'people', 'user-round': 'people', 'user-cog': 'people', key: 'people', 'key-round': 'people',
  history: 'backup', 'undo-2': 'backup', 'undo-dot': 'backup', 'rotate-ccw': 'backup', 'cloud-upload': 'backup', cloud: 'backup', 'calendar-clock': 'backup', clock: 'backup',
  search: 'search', 'scan-search': 'search', filter: 'search', 'book-open': 'search', 'circle-question-mark': 'search',
  monitor: 'screen', 'monitor-play': 'screen', 'square-terminal': 'screen', terminal: 'screen', laptop: 'screen',
  bell: 'bell', 'bell-off': 'bell', activity: 'bell', 'triangle-alert': 'bell', 'list-checks': 'bell', list: 'bell',
};

// illustration('folder-open') -> <svg class="ill"> for an empty state.
export function illustration(name) {
  const scene = SCENES[BY_ICON[name] || 'stack']();
  const badge = el('g', { class: 'ill-badge' }, circle(122, 76, 17, 'ill-badge-bg'));
  const ic = icon(name || 'sparkles');
  for (const [k, v] of Object.entries({ x: 112, y: 66, width: 20, height: 20 })) ic.setAttribute(k, v);
  badge.append(ic);
  return el('svg', { viewBox: '0 0 160 104', class: 'ill', 'aria-hidden': 'true', focusable: 'false' },
    el('ellipse', { cx: 80, cy: 96, rx: 58, ry: 4, class: 'ill-ground' }), ...scene, badge);
}
