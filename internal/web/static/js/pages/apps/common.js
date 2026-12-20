// Small helpers shared by the apps pages.
import { h, pill, post, del, followJob, toast, confirmDialog, action, icon, link } from '../../ui.js';

export const enc = encodeURIComponent;

// A coloured pill for an app status ({text, tone}).
export function statusPill(st) {
  return pill((st && st.text) || 'Unknown', (st && st.tone) || 'muted');
}

// Each app gets its own colour, worked out from its name, so the same app
// always looks the same and neighbours rarely match.
export function hueOf(title) {
  let hash = 0;
  for (const c of String(title || '?').trim()) hash = (hash * 31 + c.charCodeAt(0)) >>> 0;
  return (hash * 47) % 360;
}

// Give an element (and everything inside it) the app's colour, through a CSS
// custom property set with CSSOM (allowed by the CSP, unlike style attributes).
export function tint(el, title) {
  el.style.setProperty('--apps-h', String(hueOf(title)));
  return el;
}

// An icon for each catalog category, used on tiles and filter chips.
const catIcons = {
  ai: 'sparkles', authentication: 'key-round', backup: 'archive', cameras: 'camera', database: 'database',
  development: 'code', financial: 'chart-line', fitness: 'activity', games: 'puzzle', health: 'heart',
  'home-automation': 'house', management: 'sliders-horizontal', media: 'film', monitoring: 'gauge',
  networking: 'network', productivity: 'list-checks', security: 'shield', storage: 'hard-drive', utilities: 'wrench',
};
export const catIcon = (c) => catIcons[c] || 'box';
const catNames = { ai: 'AI' };
export function catLabel(c) {
  if (catNames[c]) return catNames[c];
  return String(c).split('-').map((w) => (w ? w[0].toUpperCase() + w.slice(1) : w)).join(' ');
}

// A letter tile standing in for an app icon (icons live on the internet;
// OpenHex loads nothing from outside your network). size: '' | 'lg' | 'big'.
// With a category, larger tiles carry a small badge with its icon.
export function avatar(title, size = '', category = null) {
  const t = String(title || '?').trim();
  const letter = (t.match(/[\p{L}\p{N}]/u) || ['?'])[0].toUpperCase();
  const tile = h('span.apps-avatar' + (size ? '.' + size : ''), letter);
  const badge = category && size ? h('span.apps-avatar-cat', icon(catIcon(category))) : null;
  return tint(h('span.apps-ico' + (size ? '.' + size : ''), { 'aria-hidden': 'true' }, tile, badge), t);
}

// TrueNAS reports portals on 0.0.0.0 when an app listens everywhere; open
// them on the host the browser used instead.
export function fixPortal(url) {
  let host = location.hostname || 'localhost';
  if (host.includes(':') && !host.startsWith('[')) host = `[${host}]`;
  return String(url).replace('0.0.0.0', host);
}

// An "Open" link for a portal. Always a new tab, never sharing this page.
export function portalLink(p, label, cls = '.button') {
  return h('a' + cls, { href: fixPortal(p.url), target: '_blank', rel: 'noopener noreferrer' },
    icon('external-link'), label || (p.name === 'Web UI' ? 'Open' : `Open ${p.name}`));
}

// The address of a portal as people would type it (host:port), as a link.
export function portalAddress(p) {
  const url = fixPortal(p.url);
  let text = url;
  try { const u = new URL(url); text = u.host + (u.pathname !== '/' ? u.pathname : ''); } catch { /* keep the url */ }
  return h('a.apps-addr', { href: url, target: '_blank', rel: 'noopener noreferrer' }, icon('link'), h('span', text));
}

// A back link with an arrow, for the top of a page.
export function backLink(path, text) {
  const a = link(path, icon('arrow-left'), text);
  a.classList.add('back-link');
  return a;
}

// An external link (opens in a new tab, never shares this page).
export function outLink(url, text, cls = '') {
  return h('a' + cls, { href: url, target: '_blank', rel: 'noopener noreferrer' }, text);
}

const busy = (s) => s === 'DEPLOYING' || s === 'STOPPING';
export const isBusy = busy;

// Start / Stop / Restart / Update buttons for an app. done() runs after each.
export function actionButtons(app, done, small = true) {
  const cls = small ? 'button.small' : 'button';
  const run = (verb, title, msg) => action(async () => {
    await followJob(await post(`/api/apps/installed/${enc(app.name)}/${verb}`), title);
    toast(msg);
    done();
  });
  const out = [];
  if (app.state === 'STOPPED' || app.state === 'CRASHED') {
    out.push(h(cls, { type: 'button', onclick: run('start', `Starting ${app.title}…`, `${app.title} is starting.`) }, icon('play'), 'Start'));
  }
  if (app.state === 'RUNNING' || app.state === 'DEPLOYING' || app.state === 'CRASHED') {
    out.push(h(cls, { type: 'button', onclick: run('restart', `Restarting ${app.title}…`, `${app.title} is restarting.`) }, icon('rotate-cw'), 'Restart'));
  }
  if (app.state === 'RUNNING' || app.state === 'DEPLOYING') {
    out.push(h(cls, { type: 'button', onclick: action(async () => {
      if (!await confirmDialog({ title: `Stop ${app.title}?`, text: 'It stops running until you start it again. Nothing is deleted.', confirm: 'Stop' })) return;
      await followJob(await post(`/api/apps/installed/${enc(app.name)}/stop`), `Stopping ${app.title}…`);
      toast(`${app.title} is stopped.`);
      done();
    }) }, icon('square'), 'Stop'));
  }
  if (app.upgrade_available) {
    out.push(h(cls + '.primary', { type: 'button', onclick: action(async () => {
      const to = app.latest_version ? ` to version ${app.latest_version}` : '';
      if (!await confirmDialog({ title: `Update ${app.title}${to}?`, text: 'The app restarts while it updates. Your settings and files stay as they are.', confirm: 'Update' })) return;
      await followJob(await post(`/api/apps/installed/${enc(app.name)}/update`), `Updating ${app.title}…`);
      toast(`${app.title} is updated.`);
      done();
    }) }, icon('arrow-up'), 'Update'));
  }
  return out;
}

// Remove an app, keeping or deleting its data. Resolves true when removed.
export async function removeApp(app, deleteData) {
  const ok = deleteData
    ? await confirmDialog({ title: `Remove ${app.title} and delete its data?`, danger: true, confirm: 'Remove and delete',
      text: 'The app, its settings and the folders made for it are deleted for good. Your own shared folders that you gave it are not touched.',
      typeToConfirm: app.name })
    : await confirmDialog({ title: `Remove ${app.title}?`, danger: true, confirm: 'Remove',
      text: 'The app is removed. Its settings and files are kept, so installing it again with the same name picks them up.' });
  if (!ok) return false;
  const r = await del(`/api/apps/installed/${enc(app.name)}`, { delete_data: deleteData, confirm: deleteData ? app.name : '' });
  await followJob(r, `Removing ${app.title}…`);
  if (deleteData && r.folders) {
    await del(`/api/apps/folders/${enc(app.name)}`, { confirm: app.name });
  }
  toast(deleteData ? `${app.title} and its data are removed.` : `${app.title} is removed. Its files are kept.`);
  return true;
}

// Re-run fn every few seconds while the page is still showing.
export function pollWhile(el, cond, fn, ms = 3000) {
  if (!cond) return;
  const t = setTimeout(() => { if (el.isConnected) fn(); }, ms);
  void t;
}
