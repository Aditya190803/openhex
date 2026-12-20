// Regenerates the bundled app logos: internal/web/static/img/apps/<app>.<svg|webp|png>,
// their index internal/web/static/js/pages/apps/icon-data.js and the licence
// file next to the logos. The logos are the full-colour ones of Dashboard
// Icons (https://github.com/homarr-labs/dashboard-icons, Apache-2.0). OpenHex
// loads nothing from the internet at run time, so they are bundled.
//
//   node scripts/gen-app-icons.mjs --tree tree.json --meta metadata.json --license LICENSE \
//        [--cache /tmp/dash-icons] [--dry] [catalog.json ...]
//
// tree.json is {svg: [...], png: [...], webp: [...]} (the file names in the
// repo's svg/, png/ and webp/ folders), metadata.json is the repo's
// metadata.json (aliases, which format is the original). Files are fetched
// from raw.githubusercontent.com into --cache once and reused.
//
// The app list comes from the stand-in TrueNAS catalog in
// internal/fake/apps_catalog.go, plus any TrueNAS catalog.json files given.
// An app gets a logo when its name or title is an icon's name or alias, or
// through the aliases below. --dry prints every match that is not an exact
// name so they can be checked by eye; names that belong to a different
// product go in `wrong` so they never match.
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const argv = process.argv.slice(2);
const opt = (k, d) => { const i = argv.indexOf(k); if (i < 0) return d; const v = argv[i + 1]; argv.splice(i, 2); return v; };
const flag = (k) => { const i = argv.indexOf(k); if (i < 0) return false; argv.splice(i, 1); return true; };
const treeFile = opt('--tree');
const metaFile = opt('--meta');
const licenseFile = opt('--license');
const cacheDir = opt('--cache', '/tmp/dash-icons');
const dry = flag('--dry');
const catalogs = argv;
if (!treeFile || !metaFile || !licenseFile) {
  console.error('usage: node scripts/gen-app-icons.mjs --tree tree.json --meta metadata.json --license LICENSE [--cache dir] [--dry] [catalog.json ...]');
  process.exit(2);
}
const RAW = 'https://raw.githubusercontent.com/homarr-labs/dashboard-icons/main';
const MAX_SVG = 60 * 1024; // bigger SVGs are mostly embedded bitmaps; use the raster instead
const KEEP_RASTER = 20 * 1024; // rasters under this are kept as they are
const PX = 128; // bigger rasters are shrunk to this

// app name -> icon name, for apps whose name or title is not the icon's.
const aliases = {
  'adguard-home-sync': 'adguard-home',
  aistor: 'minio',
  'anki-sync-server': 'anki',
  'arcane-agent': 'arcane',
  'beszel-hub': 'beszel',
  'beszel-agent': 'beszel',
  bitcoind: 'bitcoin',
  'bitcoind-knots': 'bitcoin',
  'calibre-web-automated': 'calibre-web',
  'cloudflare-mesh': 'cloudflare',
  'cockpit-ws': 'cockpit',
  collabora: 'collabora-online',
  'crafty-4': 'crafty-controller',
  diskoverdata: 'diskover',
  'eclipse-mosquitto': 'mosquitto',
  'element-web': 'element',
  'forgejo-runner': 'forgejo',
  'gaseous-server': 'gaseous',
  'gitea-act-runner': 'gitea',
  'handbrake-web': 'handbrake',
  'ix-app': 'truenas',
  'ix-remote-assist': 'truenas',
  'kerberos-agent': 'kerberos',
  'kiwix-server': 'kiwix',
  'kometa-quickstart': 'kometa',
  'lancache-monolithic': 'lancache',
  'lyrion-music-server': 'lyrion',
  'minecraft-bedrock': 'minecraft',
  'minio-console': 'minio',
  'monero-lws': 'monero',
  'monero-wallet-rpc': 'monero',
  monerod: 'monero',
  'netbird-client': 'netbird',
  'netbird-server': 'netbird',
  newt: 'pangolin', // Pangolin's tunnel client
  'omada-controller': 'omada',
  'onepassword-connect': '1password',
  'onlyoffice-document-server': 'onlyoffice',
  pihole: 'pi-hole',
  'portainer-agent': 'portainer',
  postgres: 'postgresql',
  'pterodactyl-panel': 'pterodactyl',
  'pterodactyl-wings': 'pterodactyl',
  'prusa-connect': 'prusa-research',
  'restic-rest-server': 'restic',
  'rust-desk': 'rustdesk',
  'rust-desk-relay': 'rustdesk',
  'signal-cli-rest-api': 'signal',
  'steam-headless': 'steam',
  'tdarr-node': 'tdarr',
  'terraria-tshock': 'terraria',
  'trilium-notes': 'trilium',
  'twingate-connector': 'twingate',
  'wg-easy': 'wireguard',
};
// Same name, different product: never match these.
const wrong = new Set([
  'lens', // the catalog's Lens is Ondsel's FreeCAD server, not the Kubernetes IDE
  'mediathek-stremio', // a Stremio add-on, not MediathekArr
]);

// ---- the catalog's apps ----
const apps = new Map();
const add = (name, title) => { if (!apps.has(name)) apps.set(name, title || name); };
const goSrc = fs.readFileSync(path.join(root, 'internal/fake/apps_catalog.go'), 'utf8');
const m = goSrc.match(/catalogAppsJSON = `([\s\S]*?)`/);
if (!m) throw new Error('catalogAppsJSON not found in internal/fake/apps_catalog.go');
for (const train of Object.values(JSON.parse(m[1]))) for (const [n, a] of Object.entries(train)) add(n, a.title);
for (const file of catalogs) {
  const cat = JSON.parse(fs.readFileSync(file, 'utf8'));
  for (const [train, list] of Object.entries(cat)) {
    if (train === 'test' || train === 'dev') continue;
    for (const [n, a] of Object.entries(list)) add(n, a.title);
  }
}

// ---- the icons ----
const tree = JSON.parse(fs.readFileSync(treeFile, 'utf8'));
const meta = JSON.parse(fs.readFileSync(metaFile, 'utf8'));
const files = {};
for (const ext of ['svg', 'png', 'webp']) files[ext] = new Set((tree[ext] || []).map((f) => f.replace(new RegExp(`\\.${ext}$`), '')));
const all = new Set([...files.svg, ...files.png, ...files.webp]);
// "-light" and "-dark" files are variants of a base icon; the base is the
// one meant for light backgrounds, and every logo here sits on a white tile.
const isVariant = (n) => /-(light|dark)$/.test(n) && all.has(n.replace(/-(light|dark)$/, ''));
const squash = (s) => String(s).toLowerCase().normalize('NFKD').replace(/[^a-z0-9]/g, '');
const byKey = new Map();
for (const n of all) if (!isVariant(n)) byKey.set(squash(n), n);
for (const [n, info] of Object.entries(meta)) {
  if (!all.has(n)) continue;
  for (const a of info.aliases || []) { const k = squash(a); if (k && !byKey.has(k)) byKey.set(k, n); }
}

const match = (name, title) => {
  if (wrong.has(name)) return null;
  if (aliases[name]) return all.has(aliases[name]) ? [aliases[name], 'alias'] : null;
  if (all.has(name) && !isVariant(name)) return [name, 'exact'];
  for (const k of [squash(name), squash(title)]) if (byKey.has(k)) return [byKey.get(k), 'key'];
  return null;
};

// ---- fetching ----
fs.mkdirSync(cacheDir, { recursive: true });
async function get(dir, file) {
  const local = path.join(cacheDir, dir + '__' + file);
  if (fs.existsSync(local)) return fs.readFileSync(local);
  for (let i = 0; i < 3; i++) {
    try {
      const r = await fetch(`${RAW}/${dir}/${encodeURIComponent(file)}`);
      if (r.status === 404) return null;
      if (!r.ok) throw new Error(`HTTP ${r.status}`);
      const buf = Buffer.from(await r.arrayBuffer());
      fs.writeFileSync(local, buf);
      return buf;
    } catch (e) {
      if (i === 2) { console.warn(`fetch ${dir}/${file}: ${e.message}`); return null; }
    }
  }
  return null;
}

// Keeps only drawing: no scripts, event handlers, outside links, comments or
// editor metadata. The logos are only ever shown with <img>, which runs
// nothing, but the file can also be opened on its own.
function cleanSVG(buf) {
  let s = buf.toString('utf8');
  if (!/<svg[\s>]/i.test(s)) return null;
  s = s.replace(/<\?xml[\s\S]*?\?>/g, '').replace(/<!DOCTYPE[\s\S]*?>/gi, '').replace(/<!--[\s\S]*?-->/g, '')
    .replace(/<metadata[\s\S]*?<\/metadata>/gi, '')
    .replace(/<sodipodi:namedview\b[^>]*\/>/gi, '').replace(/<sodipodi:namedview\b[\s\S]*?<\/sodipodi:namedview>/gi, '');
  if (/<script|<foreignObject|\son[a-z]+\s*=|javascript:/i.test(s)) return null;
  if (!/<\/svg>\s*$/i.test(s)) return null;
  // Links outside the file (images, fonts, styles) would not load in <img> anyway.
  if (/(?:xlink:)?href\s*=\s*["'](?!#|data:image\/(?:png|jpeg|webp);)/i.test(s)) return null;
  if (/@import|url\(\s*["']?(?!#)/i.test(s)) return null;
  s = s.replace(/>\s+</g, '><').replace(/\s{2,}/g, ' ').trim();
  return Buffer.from(s);
}

// Headless Chromium, for shrinking rasters and for checking that a logo
// draws and shows up on a white tile.
let browser = null;
let page = null;
async function chrome() {
  if (page) return page;
  const puppeteer = (await import('puppeteer-core')).default;
  let executablePath = process.env.CHROME;
  let args = [];
  if (!executablePath) {
    const chromium = (await import('@sparticuz/chromium')).default;
    executablePath = await chromium.executablePath();
    args = chromium.args;
  }
  browser = await puppeteer.launch({ executablePath, args, headless: true });
  page = await browser.newPage();
  return page;
}

// Draws an image on white at px (longer side); returns {ink, out} where ink
// is the share of pixels that are visibly not white (0 when it does not
// draw at all) and out is a webp of it when asked for.
async function draw(buf, type, px, encode) {
  const p = await chrome();
  const url = `data:${type};base64,${buf.toString('base64')}`;
  return p.evaluate(async (url, px, encode) => {
    const img = new Image();
    img.src = url;
    try { await img.decode(); } catch { return { ink: 0 }; }
    const w0 = img.naturalWidth || 512;
    const h0 = img.naturalHeight || 512;
    const k = px / Math.max(w0, h0);
    const w = Math.max(1, Math.round(w0 * k));
    const h = Math.max(1, Math.round(h0 * k));
    const c = document.createElement('canvas');
    c.width = w; c.height = h;
    const g = c.getContext('2d');
    g.imageSmoothingQuality = 'high';
    g.drawImage(img, 0, 0, w, h);
    const out = encode ? c.toDataURL('image/webp', 0.9).split(',')[1] : null;
    const d = g.getImageData(0, 0, w, h).data;
    let ink = 0;
    for (let i = 0; i < d.length; i += 4) {
      const a = d[i + 3] / 255;
      const lo = Math.min(d[i], d[i + 1], d[i + 2]) * a + 255 * (1 - a);
      if (255 - lo > 96) ink++; // clearly visible on white
    }
    return { ink: ink / (w * h), out };
  }, url, px, encode);
}

const MIN_INK = 0.04; // a logo with less shows as (nearly) nothing on white
const MIME = { svg: 'image/svg+xml', png: 'image/png', webp: 'image/webp' };

// The files to try for one icon name, best first: [ext, bytes] each.
async function versions(icon) {
  const out = [];
  let bigSVG = null;
  if (files.svg.has(icon)) {
    const raw = await get('svg', icon + '.svg');
    const cleaned = raw ? cleanSVG(raw) : null;
    if (cleaned && cleaned.length <= MAX_SVG) out.push(['svg', cleaned]);
    else if (cleaned) bigSVG = cleaned;
  }
  for (const ext of ['webp', 'png']) {
    if (!files[ext].has(icon)) continue;
    const buf = await get(ext, `${icon}.${ext}`);
    if (!buf) continue;
    if (buf.length <= KEEP_RASTER) out.push([ext, buf]);
    else {
      const r = await draw(buf, MIME[ext], PX, true);
      if (r.out) out.push(['webp', Buffer.from(r.out, 'base64')]);
    }
    break;
  }
  if (bigSVG) out.push(['svg', bigSVG]); // a big SVG beats no logo
  return out;
}

// The best file for an icon: the first version that draws and shows clearly
// on a white tile, trying the dark variant (for light backgrounds) when the
// base is too light; else the one with the most ink.
async function pick(icon) {
  let best = null;
  const colors = (meta[icon] && meta[icon].colors) || {};
  const dark = [colors.dark, icon + '-dark'].find((n) => n && n !== icon && all.has(n));
  for (const name of [icon, dark].filter(Boolean)) {
    if (name !== icon && !all.has(name)) continue;
    for (const v of await versions(name)) {
      const { ink } = await draw(v[1], MIME[v[0]], 64, false);
      if (ink >= MIN_INK) return v;
      if (ink > 0 && (!best || ink > best.ink)) best = { v, ink };
    }
  }
  return best ? best.v : null;
}

// ---- matching ----
const matched = [];
const review = [];
for (const [name, title] of [...apps].sort((a, b) => a[0].localeCompare(b[0]))) {
  const hit = match(name, title);
  if (!hit) continue;
  matched.push([name, hit[0]]);
  if (hit[1] !== 'exact') review.push(`${name.padEnd(30)} ${String(title).padEnd(30)} -> ${hit[0]} (${hit[1]})`);
}
for (const a of Object.keys(aliases)) if (!all.has(aliases[a])) console.warn(`alias ${a} -> ${aliases[a]}: no such icon`);
if (dry) {
  console.log(review.join('\n'));
  console.log(`${matched.length} of ${apps.size} apps match (${review.length} not by exact name)`);
  process.exit(0);
}

// ---- output ----
const outDir = path.join(root, 'internal/web/static/img/apps');
fs.mkdirSync(outDir, { recursive: true });
for (const f of fs.readdirSync(outDir)) if (/\.(svg|png|webp)$/.test(f)) fs.rmSync(path.join(outDir, f));
const index = {};
const byIcon = new Map();
let total = 0;
for (const [name, icon] of matched) {
  if (!byIcon.has(icon)) byIcon.set(icon, await pick(icon));
  const got = byIcon.get(icon);
  if (!got) { console.warn(`${name}: no usable file for ${icon}`); continue; }
  const [ext, buf] = got;
  fs.writeFileSync(path.join(outDir, `${name}.${ext}`), buf);
  index[name] = `${name}.${ext}`;
  total += buf.length;
}
if (browser) await browser.close();
for (const [name] of matched) if (!index[name]) console.warn(`${name}: no logo that draws`);
fs.writeFileSync(path.join(outDir, 'LICENSE-dashboard-icons.txt'),
  'The app logos in this folder come from Dashboard Icons\n' +
  '(https://github.com/homarr-labs/dashboard-icons), under the Apache License 2.0\n' +
  'below. SVGs were cleaned of comments and metadata; large bitmaps were\n' +
  `shrunk to ${PX}px webp. Brand names and logos belong to their owners; they\n` +
  'only show which app is which.\n\n' + fs.readFileSync(licenseFile, 'utf8'));

const out = path.join(root, 'internal/web/static/js/pages/apps/icon-data.js');
const body = [
  '// Generated by scripts/gen-app-icons.mjs from Dashboard Icons (Apache-2.0,',
  '// https://github.com/homarr-labs/dashboard-icons). DO NOT EDIT.',
  '// Brand names and logos belong to their owners; they only show which app is which.',
  '// catalog app name -> file in /img/apps/.',
  'export const logos = {',
  ...Object.entries(index).map(([n, f]) => `${JSON.stringify(n)}:${JSON.stringify(f)},`),
  '};',
  '',
].join('\n');
fs.writeFileSync(out, body);
const kinds = Object.values(index).reduce((a, f) => { const e = f.split('.').pop(); a[e] = (a[e] || 0) + 1; return a; }, {});
console.log(`${Object.keys(index).length} of ${apps.size} apps have a logo (${JSON.stringify(kinds)}), ` +
  `${(total / 1024 / 1024).toFixed(2)} MB of logos + ${(body.length / 1024).toFixed(0)} KB index`);
