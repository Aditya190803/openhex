// Takes the README screenshots from a running demo:
//   go run ./cmd/openhex --demo --listen 127.0.0.1:8090 &
//   node scripts/screenshots.mjs http://127.0.0.1:8090 docs/screenshots
// Needs puppeteer-core and a Chromium. CHROME=/path/to/chrome picks one;
// otherwise @sparticuz/chromium (an npm package with Chromium inside) is used.
import fs from 'node:fs';
import path from 'node:path';
import puppeteer from 'puppeteer-core';

const base = process.argv[2] || 'http://127.0.0.1:8090';
const out = process.argv[3] || 'docs/screenshots';
fs.mkdirSync(out, { recursive: true });

let executablePath = process.env.CHROME;
let args = [];
if (!executablePath) {
  const chromium = (await import('@sparticuz/chromium')).default;
  executablePath = await chromium.executablePath();
  args = chromium.args;
}
const browser = await puppeteer.launch({ executablePath, args, headless: true, defaultViewport: { width: 1440, height: 900, deviceScaleFactor: 1 } });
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
    if (st.done) { if (st.state !== 'SUCCESS') throw new Error(st.error); return; }
    await sleep(200);
  }
}
async function settle() {
  await page.waitForFunction(() => !document.querySelector('#content .loading, #content [aria-busy="true"]'), { timeout: 15000 }).catch(() => {});
  await sleep(900);
}
async function shot(name, url, { full = false, before } = {}) {
  if (url) {
    await page.goto(base + url, { waitUntil: 'networkidle0' });
    await settle();
  }
  if (before) { await before(); await sleep(700); }
  await page.screenshot({ path: path.join(out, name + '.png'), fullPage: full });
  console.log('✓', name, url || '');
}
async function clickText(sel, text) {
  const ok = await page.evaluate((sel, text) => {
    const el = [...document.querySelectorAll(sel)].find((b) => b.textContent.trim().includes(text));
    if (el) el.click();
    return !!el;
  }, sel, text);
  if (!ok) throw new Error(`no ${sel} with "${text}"`);
}

// Sign-in page, then sign in through the form.
await page.goto(base + '/', { waitUntil: 'networkidle0' });
await sleep(500);
await shot('01-sign-in');
await page.type('input[name=password]', 'demo');
await Promise.all([page.keyboard.press('Enter'), sleep(1500)]);

// First run: no storage yet.
await shot('02-setup-wizard', '/setup');

// Build a realistic box: a pool, apps, folders, undo points.
await job(await api('POST', '/api/storage/pools', { name: 'tank', layout: 'raidz1', disks: ['sda', 'sdb', 'sdc', 'sdd'] }));
await job(await api('POST', '/api/storage/apps-pool', { pool: 'tank' })).catch(() => {});
for (const name of ['Photos', 'Documents']) {
  await api('POST', '/api/shares', { name, pool: 'tank', access: { mode: 'everyone', write: true } }).catch(() => {});
}
await api('PUT', '/api/backup/protection', { folder: 'tank/Photos', preset: 'standard' }).catch(() => {});
for (const app of ['jellyfin', 'immich']) {
  await page.goto(base + '/apps/catalog/' + app, { waitUntil: 'networkidle0' });
  await settle();
  await clickText('button', 'Install');
  for (let i = 0; i < 60; i++) {
    await sleep(500);
    const done = await page.evaluate(() => {
      const b = [...document.querySelectorAll('dialog button, .modal button')].find((x) => x.textContent.includes('I saved them'));
      if (b) { b.click(); return true; }
      return location.pathname.startsWith('/apps/installed/');
    });
    if (done) break;
  }
}
await sleep(2500); // apps move from deploying to running

await page.goto(base + '/', { waitUntil: 'networkidle0' });
await sleep(10000); // let the live charts fill in
await shot('03-home');
await shot('04-storage', '/storage');
await shot('05-disks', '/storage/disks');
await shot('06-shared-folders', '/shares');
await shot('07-file-browser', '/shares/Family/Photos', { before: () => clickText('button', 'Pictures').catch(() => {}) });
await shot('08-people', '/people');
await shot('09-apps', '/apps');
await shot('10-app-catalog', '/apps/catalog');
await shot('11-remote-access', '/apps/remote');
await shot('12-backups', '/backup');
await shot('13-bring-over', '/backup/import');
await shot('14-virtual-machines', '/vms');
await shot('15-new-vm', '/vms/new');
await shot('16-settings', '/system');
await shot('17-network', '/system/network');
await shot('21-activity', '/activity');
await shot('22-search', '/', { before: async () => {
  await page.keyboard.down('Control'); await page.keyboard.press('k'); await page.keyboard.up('Control');
  await sleep(600); await page.keyboard.type('jelly'); await sleep(900);
} });

// Phone size.
await page.setViewport({ width: 390, height: 844, deviceScaleFactor: 2 });
await page.goto(base + '/', { waitUntil: 'networkidle0' });
await sleep(10000);
await shot('18-phone-home');

// Dark theme.
await page.setViewport({ width: 1440, height: 900, deviceScaleFactor: 1 });
await page.emulateMediaFeatures([{ name: 'prefers-color-scheme', value: 'dark' }]);
await page.goto(base + '/', { waitUntil: 'networkidle0' });
await sleep(10000);
await shot('19-home-dark');
await shot('20-app-catalog-dark', '/apps/catalog');

await browser.close();
if (errors.length) {
  console.error('Page errors:\n' + [...new Set(errors)].join('\n'));
  process.exit(1);
}
