// App pictures (DESIGN.md "App icon"): each app's own full-colour logo on a
// white tile with a hairline, so every logo sits on the same shape.
//
//   appIcon(name, title)                 a 40px tile (list rows)
//   appIcon(name, title, { size: 'sm' }) 'xs' 24, 'sm' 32, '' 40, 'lg' 48, 'big' 64,
//                                        or the number of pixels (24, 32, 40, 48, 64)
//
// name is the catalog app name (an installed app's catalog_app) or the
// installed name; title is what people see, and is written beside the tile,
// so the tile itself is hidden from screen readers and its picture has no
// alt text.
//
// Logos come from the bundle in /img/apps (index in icon-data.js, made by
// scripts/gen-app-icons.mjs). An app the bundle lacks asks the server
// (GET /api/apps/icon/<name>), which on a real NAS fetches and caches the
// catalog's own icon; until that picture arrives, and when there is none,
// the tile shows the app's first letter on a tint picked from its name.
import { logos } from './icon-data.js';

const norm = (s) => String(s || '').toLowerCase().normalize('NFKD').replace(/[^a-z0-9]/g, '');

// A second index by squashed name, so "rust-desk" or an app installed as
// "nextcloud2" from the nextcloud catalog entry still find their logo.
const squashed = {};
for (const [n, file] of Object.entries(logos)) squashed[norm(n)] = file;

const SIZES = { xs: 24, sm: 32, '': 40, md: 40, lg: 48, big: 64 };
const TINTS = 8;
const NAME = /^[a-z0-9][a-z0-9._-]{0,63}$/;

// Apps the server had no picture for, so a page with many of them does not
// ask again on every draw.
const missing = new Set();

// The demo's stand-in TrueNAS has no pictures of its own, so the demo never asks.
let askNAS = null;
function nasPictures() {
  if (!askNAS) {
    askNAS = fetch('/api/meta', { credentials: 'same-origin' })
      .then((r) => (r.ok ? r.json() : {}))
      .then((m) => !m.demo)
      .catch(() => false);
  }
  return askNAS;
}

// The bundled logo file for an app, or ''.
export function logoOf(name, title) {
  const n = String(name || '');
  return logos[n] || squashed[norm(n)] || squashed[norm(n).replace(/\d+$/, '')] || (title ? squashed[norm(title)] : '') || '';
}

// Which of the fixed tints a name gets (0..7); the same name always gets the same one.
export function tintOf(key) {
  let hash = 2166136261;
  for (const c of norm(key) || '?') hash = Math.imul(hash ^ c.charCodeAt(0), 16777619) >>> 0;
  return hash % TINTS;
}

function letterOf(label) {
  return (label.match(/[\p{L}\p{N}]/u) || ['?'])[0].toUpperCase();
}

export function appIcon(name, title, opts = {}) {
  const px = typeof opts.size === 'number' ? opts.size : (SIZES[opts.size || ''] || 40);
  const label = String(title || name || '?').trim();
  const tile = document.createElement('span');
  tile.className = `app-icon s${px}`;
  tile.setAttribute('aria-hidden', 'true');
  const img = (src) => {
    const el = document.createElement('img');
    el.alt = '';
    el.loading = 'lazy';
    el.decoding = 'async';
    el.draggable = false;
    el.width = px;
    el.height = px;
    el.src = src;
    return el;
  };
  const letter = () => {
    tile.classList.remove('logo');
    tile.classList.add('letter', `t${tintOf(name || label)}`);
    const l = document.createElement('span');
    l.className = 'app-icon-letter';
    l.textContent = letterOf(label);
    return l;
  };

  const file = logoOf(name, title);
  if (file) {
    tile.classList.add('logo');
    const el = img('/img/apps/' + file);
    el.addEventListener('error', () => tile.replaceChildren(letter()), { once: true });
    tile.append(el);
    return tile;
  }

  // Not bundled: the letter now, the NAS's own picture if it has one.
  tile.append(letter());
  const key = String(name || '').toLowerCase();
  if (NAME.test(key) && !missing.has(key)) {
    nasPictures().then((ok) => {
      if (!ok || missing.has(key)) return;
      const el = img('/api/apps/icon/' + encodeURIComponent(key));
      el.className = 'app-icon-late';
      el.addEventListener('load', () => {
        tile.classList.remove('letter', `t${tintOf(name || label)}`);
        tile.classList.add('logo');
        el.className = '';
        tile.replaceChildren(el);
      }, { once: true });
      el.addEventListener('error', () => { missing.add(key); el.remove(); }, { once: true });
      tile.append(el);
    });
  }
  return tile;
}
