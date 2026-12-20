// App pictures. Apps whose brand is in simple-icons (bundled in
// icon-data.js, made by scripts/gen-app-icons.mjs) get their own mark, white
// (or dark on a very light colour) on a flat tile in the brand's colour.
// Other apps get a letter on a calm flat tile, coloured from their name so
// an app always looks the same. Nothing is loaded from the internet.
//
//   appIcon(name, title)                 a 44px tile
//   appIcon(name, title, { size: 'sm' }) sizes: 'xs' 24, 'sm' 32, '' 44, 'lg' 56, 'big' 88
// name is the catalog app name (an installed app's catalog_app) or the
// installed name; title is what people see.
import { marks, apps } from './icon-data.js';

const SVG = 'http://www.w3.org/2000/svg';
const norm = (s) => String(s || '').toLowerCase().normalize('NFKD').replace(/[^a-z0-9]/g, '');

// A second index by squashed name, so "rust-desk" or an app installed as
// "nextcloud2" from the nextcloud catalog entry still find their mark.
const squashed = {};
for (const [n, slug] of Object.entries(apps)) squashed[norm(n)] = slug;

// The brand mark for an app, or null: [colour, path, dark].
export function markOf(name, title) {
  const slug = apps[name] || squashed[norm(name)] || (title ? squashed[norm(title)] : null) || (marks[norm(name)] ? norm(name) : null);
  return slug ? marks[slug] : null;
}

// A hue from the app's name, for letter tiles.
export function hueOf(title) {
  let hash = 0;
  for (const c of String(title || '?').trim()) hash = (hash * 31 + c.charCodeAt(0)) >>> 0;
  return (hash * 47) % 360;
}

export function appIcon(name, title, opts = {}) {
  const size = opts.size || '';
  const label = String(title || name || '?').trim();
  const tile = document.createElement('span');
  tile.className = 'apps-ico' + (size ? ' ' + size : '');
  tile.setAttribute('aria-hidden', 'true');
  const m = markOf(name, title);
  if (m) {
    const [hex, d, dark] = m;
    tile.classList.add('mark');
    if (dark) tile.classList.add('dark');
    tile.style.setProperty('--apps-brand', '#' + hex);
    const svg = document.createElementNS(SVG, 'svg');
    svg.setAttribute('viewBox', '0 0 24 24');
    svg.setAttribute('focusable', 'false');
    const p = document.createElementNS(SVG, 'path');
    p.setAttribute('d', d);
    svg.append(p);
    tile.append(svg);
  } else {
    tile.classList.add('letter');
    tile.style.setProperty('--apps-h', String(hueOf(label)));
    tile.textContent = (label.match(/[\p{L}\p{N}]/u) || ['?'])[0].toUpperCase();
  }
  return tile;
}
