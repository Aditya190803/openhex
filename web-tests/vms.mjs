// Virtual machine UI flow test: renders the VM pages in jsdom against a
// running `openhex --demo`, walks the create wizard, then uses the detail page.
// It changes the demo's state (makes a pool and a VM), so run it against a
// fresh demo server.
//
//   go run ./cmd/openhex --demo --listen 127.0.0.1:8107 &
//   node web-tests/vms.mjs http://127.0.0.1:8107
import { JSDOM } from 'jsdom';
import { pathToFileURL } from 'node:url';
import path from 'node:path';

const base = process.argv[2] || 'http://127.0.0.1:8099';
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

// Only the VM page module: other areas' pages are not needed here.
const page = (await import(pathToFileURL(path.join(staticDir, 'js/pages/vms.js')))).default;
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const meta = { demo: true, user: 'truenas_admin', version: 'test' };

function fail(msg) { console.error('✗ ' + msg); for (const e of errors) console.error('   ', e && e.stack ? e.stack.split('\n').slice(0, 3).join('\n    ') : e); process.exit(1); }
function ok(msg) { console.log('✓ ' + msg); }

async function until(fn, what, ms = 15000) {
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

async function render(target) {
  document.body.replaceChildren();
  const el = document.createElement('main');
  document.body.append(el);
  history.pushState({}, '', target);
  const parts = target.slice(page.path.length).split('/').filter(Boolean);
  errors.length = 0;
  await page.render(el, { parts, meta, refresh: () => {} });
  await sleep(150);
  if (el.querySelector('.notice.bad')) fail(`${target}: error box: ${text(el.querySelector('.notice.bad'))}`);
  if (errors.length) fail(`${target}: errors`);
  return el;
}

// 1. List with the demo VM.
let el = await render('/vms');
if (!text(el).includes('HomeAssistant') || !text(el).includes('Turned off')) fail('list should show the demo VM turned off');
ok('/vms lists HomeAssistant');

for (const target of ['/vms/1', '/vms/99', '/vms/bogus/x']) {
  el = await render(target);
  if (!el.querySelector('h1')) fail(`${target}: no heading`);
}
ok('detail, missing and unknown pages render');

// 2. No pool yet: the wizard points at storage setup.
el = await render('/vms/new');
if (!text(el).includes('Set up storage first') || !el.querySelector('a[href="/setup"]')) fail('wizard should point to /setup without a pool');
ok('/vms/new without a pool links to /setup');

// 3. Make a pool through the storage API.
const disks = ['sda', 'sdb'];
let reply = await api('POST', '/api/storage/pools', { name: 'tank', layout: 'mirror', disks });
for (let i = 0; i < 100 && reply.job; i++) {
  const st = await api('GET', `/api/jobs/${reply.job}`);
  if (st.done) { if (st.state !== 'SUCCESS') fail('pool job failed'); break; }
  await sleep(200);
}
ok('pool tank created');

// 3b. The demo has no bridge: make one the way Settings > Network does
// (try it, then keep it), so the wizard offers it.
let opts = await api('GET', '/api/vms/options');
if (opts.bridges.length) fail('the demo starts without a bridge');
const bridge = await api('POST', '/api/system/network/bridge', {});
if (bridge.bridge !== 'br0') fail('bridge should be br0');
await api('POST', '/api/system/network/keep');
opts = await api('GET', '/api/vms/options');
if (!opts.bridges.includes('br0')) fail('the wizard should offer the new bridge');
ok('bridge br0 set up for virtual machines and offered to the wizard');

// 4. Walk the wizard. The demo VM starts with the NAS, so its memory counts as taken.
const demoVM = (await api('GET', '/api/vms')).vms.find((v) => v.name === 'HomeAssistant');
await api('PUT', `/api/vms/${demoVM.id}`, { autostart: true });
el = await render('/vms/new');
const radio = el.querySelector('input[name="kind"][value="linux"]');
if (!radio) fail('kind choices missing');
radio.checked = true; radio.dispatchEvent(new window.Event('change'));
button(el, 'Next').click();
await until(() => text(el).includes('Pick installer file'), 'installer step');
button(el, 'Pick installer file').click();
const picker = await until(() => dialog() && text(dialog()).includes('Shared folders') && dialog(), 'ISO picker');
ok('ISO picker lists shared folders');
const typed = picker.querySelector('details input');
typed.value = '/mnt/tank/ubuntu-24.04.iso';
button(picker, 'Use typed path').click();
await until(() => text(el).includes('/mnt/tank/ubuntu-24.04.iso'), 'picked ISO');
button(el, 'Next').click();
await until(() => el.querySelector('input[name="name"]'), 'size step');
const name = el.querySelector('input[name="name"]');
name.value = 'Ubuntu'; name.dispatchEvent(new window.Event('input'));
// The size opens as a short summary of the preset's values; Change shows the controls.
if (!text(el).includes('2 cores, 4 GB memory, 32 GB disk on tank') || el.querySelector('.segmented[aria-label="Memory"]')) fail('size step should open as a summary');
button(el, 'Change').click();
await until(() => el.querySelector('.segmented[aria-label="Memory"]'), 'size controls');
if (!text(el).includes('Your NAS has 12 cores and 32 GB of memory') || !text(el).includes('for the NAS')) fail('size controls should say what is left for the NAS');
const seg = (label, value) => [...el.querySelectorAll(`.segmented[aria-label="${label}"] button`)].find((b) => b.textContent === value);
seg('Processor cores', '4').click();
seg('Memory', '8 GB').click();
if (!text(el).includes('Another virtual machine is set to use 4 GB. This leaves 20 GB for the NAS.')) fail('memory sentence should count the other VM and follow the choice');
if (el.querySelector('.vm-size .notice.warn')) fail('8 GB should not warn on a 32 GB NAS');
seg('Memory', '24 GB').click();
if (!el.querySelector('.vm-size .notice.warn')) fail('24 GB should warn that little is left for the NAS');
seg('Memory', '8 GB').click();
ok('size step: summary, then cores and memory picked with what is left for the NAS');
button(el, 'Next').click();
await until(() => text(el).includes('Screen'), 'network step');
button(el, 'Next').click();
await until(() => button(el, 'Create virtual machine'), 'review step');
if (!text(el).includes('/mnt/tank/ubuntu-24.04.iso') || !text(el).includes('br0')) fail('review should show the ISO and the bridge');
button(el, 'Create virtual machine').click();
await until(() => /^\/vms\/\d+$/.test(location.pathname), 'redirect to the new VM');
const id = location.pathname.split('/').pop();
ok(`wizard created VM ${id}`);
let made = (await api('GET', `/api/vms/${id}`)).vm;
if (made.cpus !== 4 || made.memory_mib !== 8192) fail(`created VM should have 4 cores and 8 GB, has ${made.cpus} and ${made.memory_mib} MB`);
ok('created VM has the picked cores and memory');

// 4b. Change size from the VM's page with the same controls.
el = await render(`/vms/${id}`);
button(el, 'Change').click();
let sizeDlg = await until(() => dialog() && dialog().querySelector('.segmented[aria-label="Memory"]') && dialog(), 'change size dialog');
if (!text(sizeDlg).includes('cannot be made smaller')) fail('change dialog should say a disk cannot shrink');
[...sizeDlg.querySelectorAll('.segmented[aria-label="Processor cores"] button')].find((b) => b.textContent === '2').click();
[...sizeDlg.querySelectorAll('.segmented[aria-label="Memory"] button')].find((b) => b.textContent === '2 GB').click();
button(sizeDlg, 'Save changes').click();
await until(() => !dialog(), 'dialog to close');
await sleep(300);
made = (await api('GET', `/api/vms/${id}`)).vm;
if (made.cpus !== 2 || made.memory_mib !== 2048) fail(`change dialog should set 2 cores and 2 GB, has ${made.cpus} and ${made.memory_mib} MB`);
ok('change size dialog sets cores and memory');

// 4c. Make the demo VM's disk bigger (it is off).
el = await render(`/vms/${demoVM.id}`);
button(el, 'Make bigger').click();
let growDlg = await until(() => dialog() && dialog().querySelector('input[name="grow"]') && dialog(), 'make bigger dialog');
if (!text(growDlg).includes('is 32 GB now') || !text(growDlg).includes('partition') || !text(growDlg).includes('cannot be made smaller')) fail('grow dialog should give the size, the partition step and that it cannot shrink');
const step64 = growDlg.querySelector('input[name="grow"][value="64"]');
step64.checked = true; step64.dispatchEvent(new window.Event('change'));
button(growDlg, 'Make bigger').click();
await until(() => !dialog(), 'grow dialog to close');
await sleep(300);
const haDisk = (await api('GET', `/api/vms/${demoVM.id}`)).devices.find((x) => x.kind === 'disk');
if (haDisk.size !== 64 * 1024 ** 3) fail(`disk should be 64 GB, is ${haDisk.size}`);
ok('Make bigger grows a virtual disk from 32 to 64 GB');

// 5. Detail page.
el = await render(`/vms/${id}`);
if (!text(el).includes('Ubuntu') || !text(el).includes('Inserted') || !text(el).includes('Virtual disk')) fail('detail should show name, disc and disk');
await api('POST', `/api/vms/${id}/power`, { action: 'start' });
el = await render(`/vms/${id}`);
const open = [...el.querySelectorAll('a.button')].find((a) => a.textContent === 'Open screen');
if (!open || !open.href.includes('spice_auto.html') || open.target !== '_blank') fail('running VM should link its screen');
ok('detail shows the screen link once running');

// 6. Add a USB device through the dialog.
// Add hardware opens the kit's menu, which is drawn on the page body.
button(el, 'Add hardware').click();
button(document.body, 'Add a USB device').click();
const usb = await until(() => dialog() && dialog().querySelector('input[name="dev"]') && dialog(), 'USB choices');
const first = usb.querySelector('input[name="dev"]:not([disabled])');
first.checked = true; first.dispatchEvent(new window.Event('change'));
button(usb, 'Add').click();
await until(async () => true, 'add');
await sleep(400);
const d = await api('GET', `/api/vms/${id}`);
if (!d.devices.some((x) => x.kind === 'usb')) fail('USB device should be added');
ok('USB device added from the dialog');

// 7. Graphics card list warns, critical PCI is disabled.
el = await render(`/vms/${id}`);
button(el, 'Add hardware').click();
button(document.body, 'Add another PCI device').click();
const pci = await until(() => dialog() && dialog().querySelector('.vm-pass') && dialog(), 'PCI choices');
if (!pci.querySelector('input[disabled]') || !text(pci).includes('needs this device')) fail('critical PCI device should be disabled with a reason');
ok('PCI dialog blocks devices the NAS needs');
dialog().close();

// 8. Delete it with its disks.
el = await render(`/vms/${id}`);
button(el, 'Delete').click();
let dlg = await until(() => dialog(), 'delete choice');
const erase = dlg.querySelector('input[value="erase"]');
erase.checked = true; erase.dispatchEvent(new window.Event('change'));
button(dlg, 'Next').click();
dlg = await until(() => dialog() && dialog().querySelector('input[aria-label="Type to confirm"]') && dialog(), 'type to confirm');
dlg.querySelector('input[aria-label="Type to confirm"]').value = 'Ubuntu';
button(dlg, 'Delete and erase').click();
await until(() => location.pathname === '/vms', 'back to the list');
const after = await api('GET', '/api/vms');
if (after.vms.some((v) => String(v.id) === id)) fail('VM should be gone');
ok('VM deleted with typed confirmation');

process.exit(0);
