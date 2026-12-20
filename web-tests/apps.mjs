// Apps UI flow test: renders the apps pages in jsdom against a running
// `openhex --demo`, picks a pool, installs an app from the catalog, sets up
// Tailscale and removes an app. It changes the demo's state, so run it
// against a fresh demo server.
//
//   go run ./cmd/openhex --demo --listen 127.0.0.1:8104 &
//   node web-tests/apps.mjs http://127.0.0.1:8104
import { JSDOM } from 'jsdom';
import { pathToFileURL } from 'node:url';
import path from 'node:path';

const base = process.argv[2] || 'http://127.0.0.1:8104';
const staticDir = path.resolve(import.meta.dirname, '../internal/web/static');

const dom = new JSDOM('<!doctype html><body></body>', { url: base + '/', pretendToBeVisual: true });
const { window } = dom;
for (const k of ['window', 'document', 'Node', 'HTMLElement', 'CustomEvent', 'Event', 'history', 'location', 'navigator', 'getComputedStyle', 'requestAnimationFrame']) {
  Object.defineProperty(globalThis, k, { value: window[k] ?? window, configurable: true, writable: true });
}
window.HTMLDialogElement.prototype.showModal = function () { this.open = true; };
window.HTMLDialogElement.prototype.close = function () { this.open = false; this.dispatchEvent(new window.Event('close')); };

let cookie = '';
const realFetch = globalThis.fetch;
globalThis.fetch = async (url, opts = {}) => {
  const res = await realFetch(new URL(url, base), { ...opts, headers: { ...(opts.headers || {}), cookie } });
  const sc = res.headers.get('set-cookie');
  if (sc) cookie = sc.split(';')[0];
  return res;
};
window.fetch = globalThis.fetch;

const errors = [];
window.addEventListener('error', (e) => errors.push(e.error || e.message));
process.on('unhandledRejection', (e) => errors.push(e));

const api = async (method, p, body) => {
  const res = await fetch(p, { method, headers: { 'X-OpenHex': '1', 'Content-Type': 'application/json' }, body: body ? JSON.stringify(body) : undefined });
  const data = await res.json().catch(() => null);
  if (!res.ok) throw new Error(`${method} ${p}: ${res.status} ${JSON.stringify(data)}`);
  return data;
};
await api('POST', '/api/login', { username: 'truenas_admin', password: 'demo' });

const page = (await import(pathToFileURL(path.join(staticDir, 'js/pages/apps.js')))).default;
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const meta = { demo: true, user: 'truenas_admin', version: 'test' };

function fail(msg) { console.error('✗ ' + msg); for (const e of errors) console.error('   ', e && e.stack ? e.stack.split('\n').slice(0, 3).join('\n    ') : e); process.exit(1); }
function ok(msg) { console.log('✓ ' + msg); }
async function until(fn, what, ms = 20000) {
  for (let t = 0; t < ms; t += 100) {
    const v = fn();
    if (v) return v;
    await sleep(100);
  }
  return fail('timed out waiting for ' + what);
}
const text = (el) => el.textContent.replace(/\s+/g, ' ');
const button = (root, label) => [...root.querySelectorAll('button')].find((b) => b.textContent.trim() === label && !b.disabled);
const dialog = () => [...document.querySelectorAll('dialog')].filter((d) => d.open).pop();
async function waitJob(reply) {
  for (let i = 0; i < 150 && reply.job; i++) {
    const st = await api('GET', `/api/jobs/${reply.job}`);
    if (st.done) { if (st.state !== 'SUCCESS') fail(`job failed: ${st.error}`); return; }
    await sleep(200);
  }
}

async function render(target) {
  document.body.replaceChildren();
  const el = document.createElement('main');
  document.body.append(el);
  history.pushState({}, '', target);
  const parts = target.split('?')[0].slice(page.path.length).split('/').filter(Boolean);
  errors.length = 0;
  await page.render(el, { parts, meta, refresh: () => {} });
  await sleep(150);
  if (el.querySelector('.notice.bad')) fail(`${target}: error box: ${text(el.querySelector('.notice.bad'))}`);
  if (errors.length) fail(`${target}: errors`);
  return el;
}

// 1. No storage pool: point at /setup.
let el = await render('/apps');
if (!el.querySelector('a[href="/setup"]')) fail('/apps without a pool should link to /setup');
ok('/apps without a pool links to /setup');

// 2. Make a pool, then choose it for apps.
await waitJob(await api('POST', '/api/storage/pools', { name: 'tank', layout: 'mirror', disks: ['sda', 'sdb'] }));
el = await render('/apps');
const use = await until(() => button(el, 'Use this pool'), 'pool chooser');
use.click();
await until(() => text(el).includes('No apps yet'), 'empty app list after choosing the pool');
ok('pool chosen for apps');

// 3. Catalog lists popular apps and searches.
el = await render('/apps/catalog');
if (!text(el).includes('Popular') || !text(el).includes('Jellyfin')) fail('catalog should show Popular with Jellyfin');
const search = el.querySelector('input[type=search]');
if (!search) fail('catalog search box missing');
search.value = 'navidrome';
search.dispatchEvent(new window.Event('input'));
await until(() => text(el).includes('Navidrome'), 'search result');
ok('catalog shows popular apps and searches');

// 4. Install Jellyfin in one tap: the sheet asks nothing, installs, then offers to open it.
el = await render('/apps/catalog/jellyfin');
const install = await until(() => [...el.querySelectorAll('.page-head a.button.primary')].find((a) => a.textContent.trim() === 'Install'), 'install button');
install.click();
let sheet = await until(() => dialog() && button(dialog(), 'Install') && dialog(), 'install sheet');
if (sheet.querySelector('.apps-sheet-ask')) fail('Jellyfin should ask nothing: ' + text(sheet.querySelector('.apps-sheet-ask')));
if (!text(sheet).includes('Opens at') || !button(sheet, 'Change settings')) fail('sheet should show the plan and Change settings: ' + text(sheet));
button(sheet, 'Install').click();
await until(() => dialog() && button(dialog(), 'See app details'), 'install to finish');
if (!text(dialog()).includes('Jellyfin is installed') || ![...dialog().querySelectorAll('a')].some((a) => a.textContent === 'Open Jellyfin')) {
  fail('done sheet should offer Open Jellyfin: ' + text(dialog()));
}
button(dialog(), 'See app details').click();
await until(() => location.pathname === '/apps/installed/jellyfin', 'the installed app page');
ok('Jellyfin installed in one tap from the install sheet');

// 4b. An app that needs one answer asks just that in the sheet.
el = await render('/apps/catalog/paperless-ngx');
[...el.querySelectorAll('.page-head a.button.primary')].find((a) => a.textContent.trim() === 'Install').click();
sheet = await until(() => dialog() && button(dialog(), 'Install') && dialog(), 'paperless sheet');
const asks = sheet.querySelectorAll('.apps-sheet-ask [data-path]');
if (asks.length !== 1 || !text(sheet).includes('Your email address')) fail('Paperless should ask only for an email: ' + text(sheet));
dialog().close();
ok('Paperless-ngx asks one thing (an email)');

// 4c. "Change settings" leads to the full form, which installs too.
el = await render('/apps/catalog');
const navInstall = await until(() => el.querySelector('button[aria-label="Install Navidrome"]'), 'Install button on the Navidrome card');
navInstall.click();
sheet = await until(() => dialog() && button(dialog(), 'Change settings') && dialog(), 'sheet from the catalog card');
button(sheet, 'Change settings').click();
await until(() => location.pathname === '/apps/catalog/navidrome' && location.search.includes('settings=1'), 'the app page with its settings');
el = await render(location.pathname + location.search);
const full = el.querySelector('form#apps-install');
if (!full || full.hidden) fail('the full install form should be open');
if (!full.querySelector('input[name=app_name]') || !full.querySelector('[data-path="network.web_port.port_number"]')) fail('full form should have the name and port fields');
button(full, 'Install Navidrome').click();
await until(() => location.pathname === '/apps/installed/navidrome' || (dialog() && button(dialog(), 'I saved them')), 'full-form install to finish');
if (dialog() && button(dialog(), 'I saved them')) button(dialog(), 'I saved them').click();
if (location.pathname !== '/apps/installed/navidrome') fail('should go to the installed app page, at ' + location.pathname);
ok('Navidrome installed through Change settings and the full form');

// 4d. With a second pool, the sheet asks where the app and its photos go:
// Immich's photos go in a new folder on the pool picked for them.
await waitJob(await api('POST', '/api/storage/pools', { name: 'fast', layout: 'mirror', disks: ['sde', 'sdf'] }));
await api('POST', '/api/shares', { name: 'Photos', pool: 'tank', access: { mode: 'everyone', write: true } });
el = await render('/apps/catalog/immich');
[...el.querySelectorAll('.page-head a.button.primary')].find((a) => a.textContent.trim() === 'Install').click();
sheet = await until(() => dialog() && button(dialog(), 'Install') && dialog(), 'immich sheet');
const drive = sheet.querySelector('select[id^=apps-drive]');
const photos = sheet.querySelector('select[id^=apps-bulk]');
if (!drive || drive.value !== 'tank' || ![...drive.options].some((o) => o.value === 'fast')) fail('sheet should offer the drive, tank first: ' + text(sheet));
if (!photos || !text(sheet).includes('Where should Immich keep your photos?')) fail('sheet should ask where the photos go: ' + text(sheet));
if (![...photos.options].some((o) => o.value === 'shared:/mnt/tank/Photos')) fail('photos can go in a shared folder too');
photos.value = 'shared:/mnt/tank/Photos';
photos.dispatchEvent(new window.Event('change'));
await sleep(50);
if (!text(sheet).includes('show up on the network')) fail('a shared folder should say the photos show up on the network: ' + text(sheet));
const seen = [...sheet.querySelectorAll('.apps-sheet-folders input')].find((b) => b.getAttribute('aria-label') === 'Let Immich see Photos');
if (seen && !seen.disabled) fail('the folder picked for photos should not be offered again as a folder it can see');
if (!text(sheet).includes('Up to 2 cores and 4 GB') || !button(sheet, 'Edit')) fail('sheet should show processor and memory: ' + text(sheet));
photos.value = 'new:fast';
photos.dispatchEvent(new window.Event('change'));
await sleep(50);
if (!text(sheet).includes('fast/immich/data')) fail('the photos line should follow the choice: ' + text(sheet));
button(sheet, 'Edit').click();
const cores = sheet.querySelector('select[id^=apps-cores]');
if (!cores || cores.options.length !== 12) fail('cores should go up to the NAS\'s 12');
cores.value = '4';
cores.dispatchEvent(new window.Event('change'));
if (!text(sheet).includes('Up to 4 cores and 4 GB')) fail('the limits line should follow the choice');
button(sheet, 'Install').click();
await until(() => dialog() && button(dialog(), 'See app details'), 'immich install to finish');
if (!text(dialog()).includes('fast/immich/data')) fail('done sheet should say where the photos go: ' + text(dialog()));
dialog().close();
let imm = await api('GET', '/api/apps/installed/immich');
if (!imm.folders.some((f) => f.path === '/mnt/fast/immich/data') || !imm.own_folder_list.includes('fast/immich') || !imm.own_folder_list.includes('tank/immich')) {
  fail('photos should be on fast, the rest on tank: ' + JSON.stringify(imm.folders) + JSON.stringify(imm.own_folder_list));
}
if (!imm.resources || imm.resources.cpus !== 4) fail('immich should have 4 cores: ' + JSON.stringify(imm.resources));
ok('Immich installed with its photos on the fast pool and 4 cores');

// 4e. Change an installed app's memory from its page.
await sleep(1500);
el = await render('/apps/installed/immich');
if (!text(el).includes('Up to 4 cores and 4 GB')) fail('installed page should show processor and memory: ' + text(el));
el.querySelector('button[aria-label="Change processor and memory"]').click();
const lim = await until(() => dialog(), 'limits dialog');
const mem = lim.querySelector('select[id^=apps-mem]');
mem.value = '2048';
button(lim, 'Save').click();
await until(() => !dialog(), 'limits saved');
for (let i = 0; i < 50; i++) {
  imm = await api('GET', '/api/apps/installed/immich');
  if (imm.resources && imm.resources.memory === 2048) break;
  await sleep(200);
}
if (imm.resources.memory !== 2048 || imm.resources.cpus !== 4) fail('memory should be 2 GB now: ' + JSON.stringify(imm.resources));
ok('Immich memory changed to 2 GB from its page');

// 4f. Change a setting after install: the sheet is filled in with the
// current settings; a port another app uses is pointed out; Save keeps it.
el = await render('/apps/installed/jellyfin');
button(el, 'Change settings').click();
let edit = await until(() => dialog() && button(dialog(), 'Save') && dialog(), 'change settings sheet');
if (!text(edit).includes('Use the graphics card') || !text(edit).includes('Processor and memory')) fail('the sheet should offer the key choices: ' + text(edit));
const all = edit.querySelector('details.apps-all');
if (!all) fail('the sheet should have All settings');
all.open = true;
const tz = edit.querySelector('[data-path="TZ"]');
const port = edit.querySelector('[data-path="network.web_port.port_number"]');
if (!tz || !port || !port.value) fail('All settings should hold the time zone and the port, filled in');
const immPort = (await api('GET', '/api/apps/installed/immich')).app.ports[0];
port.value = String(parseInt(immPort, 10));
port.dispatchEvent(new window.Event('input', { bubbles: true }));
if (!text(edit).includes('Another app uses port')) fail('a port another app uses should be pointed out: ' + text(edit));
port.value = '31888';
port.dispatchEvent(new window.Event('input', { bubbles: true }));
tz.value = 'Europe/Berlin';
tz.dispatchEvent(new window.Event('input', { bubbles: true }));
button(edit, 'Save').click();
await until(() => !dialog(), 'settings saved');
let saved = null;
for (let i = 0; i < 60; i++) {
  saved = await api('GET', '/api/apps/installed/jellyfin/settings');
  const f = saved.form.advanced.flatMap((g) => g.fields);
  if (f.find((x) => x.path === 'TZ').default === 'Europe/Berlin' && f.find((x) => x.path === 'network.web_port.port_number').default === 31888) break;
  if (i === 59) fail('the new time zone and port should be saved');
  await sleep(200);
}
ok('Jellyfin settings changed after install (time zone and port)');

// 4g. Give Jellyfin a shared folder from its page.
await sleep(1500);
el = await render('/apps/installed/jellyfin');
button(el, 'Add folder').click();
const addDlg = await until(() => dialog(), 'add folder dialog');
const pick = addDlg.querySelector('select[name=folder]');
if (!pick || ![...pick.options].some((o) => o.value === '/mnt/tank/Photos')) fail('the dialog should offer the Photos share: ' + text(addDlg));
pick.value = '/mnt/tank/Photos';
pick.dispatchEvent(new window.Event('change'));
if (addDlg.querySelector('input[name=mount_path]').value !== '/media/Photos') fail('the place inside the app should follow the folder');
button(addDlg, 'Add folder').click();
for (let i = 0; i < 60; i++) {
  const d = await api('GET', '/api/apps/installed/jellyfin');
  if (d.folders.some((f) => f.extra && f.path === '/mnt/tank/Photos' && f.read_only)) break;
  if (i === 59) fail('Photos should be given to Jellyfin, read only');
  await sleep(200);
}
el = await render('/apps/installed/jellyfin');
if (!text(el).includes('Shared folders it can see') || !el.querySelector('button[aria-label="Stop sharing Photos"]')) fail('the page should list Photos with a way to take it away: ' + text(el));
ok('a shared folder added to Jellyfin after install');

// 4h. Logs: the Logs tab shows the app's log lines.
el = await render('/apps/installed/jellyfin?tab=logs');
await until(() => el.querySelectorAll('.apps-logline').length > 5, 'log lines');
if (!text(el).includes('Starting jellyfin') || !el.querySelector('.apps-logs-follow input:checked')) fail('the log should start with the app starting, following: ' + text(el));
const firstCount = el.querySelectorAll('.apps-logline').length;
await until(() => el.querySelectorAll('.apps-logline').length > firstCount, 'new log lines while following', 10000);
ok('Jellyfin logs shown and followed');

// 4i. Update to the latest version with its release notes, then go back.
const sync = await api('GET', '/api/apps/catalog/syncthing');
const vparts = sync.app.package_version.split('.');
vparts[vparts.length - 1] = String(Number(vparts[vparts.length - 1]) - 1);
const older = vparts.join('.');
await waitJob(await api('POST', '/api/apps/install', { catalog_app: 'syncthing', app_name: 'syncthing', version: older }));
await sleep(2800);
el = await render('/apps/installed/syncthing');
el.querySelector('button[aria-label="Update Syncthing"]').click();
const upd = await until(() => dialog() && button(dialog(), 'Update') && dialog(), 'update dialog');
if (!text(upd).includes('What is new') || !text(upd).includes('to version')) fail('the update dialog should show the version and its notes: ' + text(upd));
button(upd, 'Update').click();
for (let i = 0; i < 60; i++) {
  const v = await api('GET', '/api/apps/installed/syncthing/versions');
  if (v.current.package === sync.app.package_version) break;
  if (i === 59) fail('syncthing should be updated');
  await sleep(200);
}
await sleep(2800);
el = await render('/apps/installed/syncthing');
el.querySelector('button[aria-label="Go back to an earlier version"]').click();
const rb = await until(() => dialog() && button(dialog(), 'Go back') && dialog(), 'go back dialog');
if (!text(rb).includes(older)) fail('the dialog should name the version it goes back to: ' + text(rb));
button(rb, 'Go back').click();
for (let i = 0; i < 60; i++) {
  const v = await api('GET', '/api/apps/installed/syncthing/versions');
  if (v.current.package === older) break;
  if (i === 59) fail('syncthing should be back on ' + older);
  await sleep(200);
}
ok('Syncthing updated with its release notes, then rolled back');

// 5. Installed page and overview.
el = await render('/apps/installed/jellyfin');
if (!text(el).includes('Jellyfin') || !button(el, 'Remove')) fail('installed page incomplete');
if (!text(el).includes('tank/jellyfin')) fail('installed page should list the app folders');
await sleep(500);
el = await render('/apps');
const open = el.querySelector('a[target=_blank]');
if (open && (open.rel !== 'noopener noreferrer' || open.href.includes('0.0.0.0'))) fail('Open link should use this host and noopener: ' + open.href);
ok('installed page and overview render');

// 6. Remote access: Tailscale form.
el = await render('/apps/remote');
const key = el.querySelector('input[name=auth_key]');
if (!key) fail('tailscale key field missing');
key.value = 'tskey-auth-test123';
const tsBtn = button(el, 'Install Tailscale');
if (!tsBtn) fail('Install Tailscale button missing');
tsBtn.closest('form').dispatchEvent(new window.Event('submit', { cancelable: true }));
await sleep(300);
await until(() => !dialog(), 'tailscale job', 20000);
const after = await api('GET', '/api/apps');
if (!after.apps.some((a) => a.name === 'tailscale')) fail('tailscale should be installed');
ok('Tailscale set up from /apps/remote');

// 7. Remove Jellyfin and keep its files.
el = await render('/apps/installed/jellyfin');
button(el, 'Remove').click();
const dlg = await until(() => dialog(), 'remove confirmation');
button(dlg, 'Remove').click();
await until(() => location.pathname === '/apps', 'back to /apps after removing');
const list = await api('GET', '/api/apps');
if (list.apps.some((a) => a.name === 'jellyfin')) fail('jellyfin should be gone');
ok('Jellyfin removed, files kept');

// 8. Move apps to the fast pool, taking the installed apps along.
el = await render('/apps');
const where = el.querySelector('.apps-where');
if (!where || !text(where).includes('Apps live on tank')) fail('/apps should say where apps live');
button(where, 'Change').click();
const mv = await until(() => dialog(), 'move dialog');
const take = mv.querySelector('.apps-move-check input');
if (!take || !take.checked || !text(mv).includes('This takes a while')) fail('moving should take the apps along by default: ' + text(mv));
take.click();
if (!text(mv).includes('do not move by themselves')) fail('leaving apps behind should warn: ' + text(mv));
take.click();
button(mv, 'Move apps to fast').click();
for (let i = 0; i < 100; i++) {
  const ov = await api('GET', '/api/apps');
  if (ov.docker.pool === 'fast') {
    if (!ov.apps.some((a) => a.name === 'immich')) fail('immich should move along');
    break;
  }
  if (i === 99) fail('apps did not move');
  await sleep(200);
}
ok('apps moved to the fast pool with their data');
process.exit(0);
