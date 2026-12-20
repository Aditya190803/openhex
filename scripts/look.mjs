// Design check: screenshots of chosen pages in light and dark, wide and phone.
//   go run ./cmd/openhex --demo --listen 127.0.0.1:8091 &
//   node scripts/look.mjs http://127.0.0.1:8091 /tmp/look [--seed] [--apps] /storage /storage/disks ...
// --seed makes a pool, folders and undo points first; --apps also installs
// Jellyfin and Immich (slow). Each path gives <name>-light.png, <name>-dark.png
// and <name>-phone.png (full page). Page errors are printed and fail the run.
import fs from 'node:fs';
import path from 'node:path';
import puppeteer from 'puppeteer-core';

const args = process.argv.slice(2);
const base = args.shift();
const out = args.shift();
const seed = args.includes('--seed') || args.includes('--apps');
const apps = args.includes('--apps');
const paths = args.filter((a) => !a.startsWith('--'));
fs.mkdirSync(out, { recursive: true });

let executablePath = process.env.CHROME;
let launchArgs = [];
if (!executablePath) {
  const chromium = (await import('@sparticuz/chromium')).default;
  executablePath = await chromium.executablePath();
  launchArgs = chromium.args;
}
const browser = await puppeteer.launch({ executablePath, args: launchArgs, headless: true, defaultViewport: { width: 1440, height: 900 } });
const page = await browser.newPage();
const errors = [];
page.on('pageerror', (e) => errors.push(e.message));
page.on('console', (m) => { if (m.type() === 'error') errors.push(m.text()); });
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
async function api(method, url, body) {
  return page.evaluate(async (method, url, body) => {
    const r = await fetch(url, { method, headers: { 'X-OpenHex': '1', 'Content-Type': 'application/json' }, body: body ? JSON.stringify(body) : undefined });
    const j = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(`${method} ${url}: ${r.status} ${j.error || ''}`);
    return j;
  }, method, url, body);
}
async function job(reply) {
  for (let i = 0; i < 200 && reply && reply.job; i++) {
    const st = await api('GET', `/api/jobs/${reply.job}`);
    if (st.done) return;
    await sleep(200);
  }
}
async function settle() {
  await page.waitForFunction(() => !document.querySelector('#content .loading'), { timeout: 15000 }).catch(() => {});
  await sleep(800);
}

await page.goto(base + '/', { waitUntil: 'networkidle0' });
const signedIn = await page.evaluate(() => !document.querySelector('input[name=password]'));
if (!signedIn) {
  await page.type('input[name=password]', 'demo');
  await Promise.all([page.keyboard.press('Enter'), sleep(1500)]);
}
if (seed) {
  const pools = await api('GET', '/api/storage/pools').catch(() => ({}));
  const have = JSON.stringify(pools).includes('"tank"');
  if (!have) {
    await job(await api('POST', '/api/storage/pools', { name: 'tank', layout: 'raidz1', disks: ['sda', 'sdb', 'sdc', 'sdd'] }));
    await job(await api('POST', '/api/storage/apps-pool', { pool: 'tank' })).catch(() => {});
    for (const name of ['Photos', 'Documents']) {
      await api('POST', '/api/shares', { name, pool: 'tank', access: { mode: 'everyone', write: true } }).catch(() => {});
    }
    await api('PUT', '/api/backup/protection', { folder: 'tank/Photos', preset: 'standard' }).catch(() => {});
  }
}
if (apps) {
  for (const app of ['jellyfin', 'immich']) {
    await page.goto(base + '/apps/catalog/' + app, { waitUntil: 'networkidle0' });
    await settle();
    await page.evaluate(() => { const b = [...document.querySelectorAll('button')].find((x) => x.textContent.trim().includes('Install')); if (b) b.click(); });
    for (let i = 0; i < 60; i++) {
      await sleep(500);
      const done = await page.evaluate(() => {
        const b = [...document.querySelectorAll('dialog button')].find((x) => x.textContent.includes('I saved them'));
        if (b) { b.click(); return true; }
        return location.pathname.startsWith('/apps/installed/');
      });
      if (done) break;
    }
  }
  await sleep(2500);
}

for (const p of paths) {
  const name = p.replace(/^\//, '').replace(/[^a-z0-9]+/gi, '_') || 'home';
  for (const [mode, theme, vp] of [['light', 'light', { width: 1440, height: 900 }], ['dark', 'dark', { width: 1440, height: 900 }], ['phone', 'light', { width: 390, height: 844, deviceScaleFactor: 1 }]]) {
    await page.setViewport(vp);
    await page.emulateMediaFeatures([{ name: 'prefers-color-scheme', value: theme }]);
    await page.goto(base + p, { waitUntil: 'networkidle0' });
    await settle();
    await page.screenshot({ path: path.join(out, `${name}-${mode}.png`), fullPage: true });
  }
  console.log('✓', p);
}
await browser.close();
if (errors.length) { console.error('Page errors:\n' + [...new Set(errors)].join('\n')); process.exit(1); }
