// Small helpers shared by the apps pages.
import { h, pill, post, del, followJob, toast, confirmDialog, action } from '../../ui.js';
import { appIcon } from './icons.js';

export const enc = encodeURIComponent;

// An app's status as a dot and a word ({text, tone}).
export function statusPill(st) {
  return pill((st && st.text) || 'Unknown', (st && st.tone) || 'muted');
}

const catNames = { ai: 'AI' };
export function catLabel(c) {
  if (catNames[c]) return catNames[c];
  return String(c).split('-').map((w) => (w ? w[0].toUpperCase() + w.slice(1) : w)).join(' ');
}

// The picture of an app: its brand mark where OpenHex bundles one, else its
// first letter (see icons.js). size: 'xs' | 'sm' | '' | 'lg' | 'big'.
export function avatar(name, title, size = '') {
  return appIcon(name, title, { size });
}

// OpenHex asks TrueNAS for portals on the NAS's own address; if one still
// says 0.0.0.0 (the app listens everywhere), open it on this page's host.
export function fixPortal(url) {
  let host = location.hostname || 'localhost';
  if (host.includes(':') && !host.startsWith('[')) host = `[${host}]`;
  return String(url).replace('0.0.0.0', host);
}

// An "Open" link for a portal. Always a new tab, never sharing this page.
export function portalLink(p, label, cls = '.button') {
  return h('a' + cls, { href: fixPortal(p.url), target: '_blank', rel: 'noopener noreferrer' },
    label || (p.name === 'Web UI' ? 'Open' : `Open ${p.name}`));
}

// The address of a portal as people would type it (host:port), as a link.
export function portalAddress(p) {
  const url = fixPortal(p.url);
  let text = url;
  try { const u = new URL(url); text = u.host + (u.pathname !== '/' ? u.pathname : ''); } catch { /* keep the url */ }
  return h('a.apps-addr', { href: url, target: '_blank', rel: 'noopener noreferrer' }, text);
}

// An external link (opens in a new tab, never shares this page).
export function outLink(url, text, cls = '') {
  return h('a' + cls, { href: url, target: '_blank', rel: 'noopener noreferrer' }, text);
}

const busy = (s) => s === 'DEPLOYING' || s === 'STOPPING';
export const isBusy = busy;

// Start / Stop / Restart / Update buttons for an app. done() runs after each.
// None of them is primary: on an app's page, Open is the one primary action.
export function actionButtons(app, done) {
  const run = (verb, title, msg) => action(async () => {
    await followJob(await post(`/api/apps/installed/${enc(app.name)}/${verb}`), title);
    toast(msg);
    done();
  });
  const out = [];
  if (app.state === 'STOPPED' || app.state === 'CRASHED') {
    out.push(h('button', { type: 'button', onclick: run('start', `Starting ${app.title}…`, `${app.title} is starting.`) }, 'Start'));
  }
  if (app.state === 'RUNNING' || app.state === 'DEPLOYING' || app.state === 'CRASHED') {
    out.push(h('button', { type: 'button', onclick: run('restart', `Restarting ${app.title}…`, `${app.title} is restarting.`) }, 'Restart'));
  }
  if (app.state === 'RUNNING' || app.state === 'DEPLOYING') {
    out.push(h('button', { type: 'button', onclick: action(async () => {
      if (!await confirmDialog({ title: `Stop ${app.title}?`, text: 'It stops running until you start it again. Nothing is deleted.', confirm: 'Stop' })) return;
      await followJob(await post(`/api/apps/installed/${enc(app.name)}/stop`), `Stopping ${app.title}…`);
      toast(`${app.title} is stopped.`);
      done();
    }) }, 'Stop'));
  }
  if (app.upgrade_available) out.push(updateButton(app, done));
  return out;
}

export function updateButton(app, done, cls = 'button') {
  return h(cls, { type: 'button', onclick: action(async () => {
    const to = app.latest_version ? ` to version ${app.latest_version}` : '';
    if (!await confirmDialog({ title: `Update ${app.title}${to}?`, text: 'The app restarts while it updates. Your settings and files stay as they are.', confirm: 'Update' })) return;
    await followJob(await post(`/api/apps/installed/${enc(app.name)}/update`), `Updating ${app.title}…`);
    toast(`${app.title} is updated.`);
    done();
  }) }, 'Update');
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

// A section of a page: a plain heading followed by its content.
export function section(title, ...content) {
  return h('section.apps-sec', h('h2', title), ...content);
}
