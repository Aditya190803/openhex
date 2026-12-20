// Small helpers shared by the apps pages.
import { h, badge, post, del, followJob, toast, confirmDialog, action, link } from '../../ui.js';
import { appIcon } from './icons.js';

export const enc = encodeURIComponent;

// An app's status as the kit's badge ({text, tone}).
export function statusPill(st) {
  return badge((st && st.tone) || 'neutral', (st && st.text) || 'Unknown');
}

const catNames = { ai: 'AI' };
export function catLabel(c) {
  if (catNames[c]) return catNames[c];
  return String(c).split('-').map((w) => (w ? w[0].toUpperCase() + w.slice(1) : w)).join(' ');
}

// The picture of an app: its own logo on a white tile, else its first letter
// (see icons.js). size: 'xs' 24 | 'sm' 32 | '' 40 | 'lg' 48 | 'big' 64.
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

// A link inside the app that looks like a button: linkButton('/apps/catalog', 'Browse apps', 'primary').
export function linkButton(href, label, kind = '') {
  const a = link(href, label);
  a.className = 'button' + (kind ? ' ' + kind : '');
  return a;
}

// The catalog page of an app ({name, train} or an installed app).
export function catalogHref(name, train) {
  return `/apps/catalog/${enc(name)}${train && train !== 'stable' && train !== 'community' ? `?train=${enc(train)}` : ''}`;
}

const busy = (s) => s === 'DEPLOYING' || s === 'STOPPING';
export const isBusy = busy;

// What can be done to an installed app right now, as [{ id, label, icon, run }].
// The pages show them as buttons or as a menu; run() resolves when the job is done.
export function appVerbs(app, done) {
  const job = (verb, title, msg) => async () => {
    await followJob(await post(`/api/apps/installed/${enc(app.name)}/${verb}`), title);
    toast(msg);
    done();
  };
  const out = [];
  if (app.state === 'STOPPED' || app.state === 'CRASHED') {
    out.push({ id: 'start', label: 'Start', icon: 'play', run: job('start', `Starting ${app.title}…`, `${app.title} is starting.`) });
  }
  if (app.state === 'RUNNING' || app.state === 'DEPLOYING' || app.state === 'CRASHED') {
    out.push({ id: 'restart', label: 'Restart', icon: 'rotate-cw', run: job('restart', `Restarting ${app.title}…`, `${app.title} is restarting.`) });
  }
  if (app.state === 'RUNNING' || app.state === 'DEPLOYING') {
    out.push({ id: 'stop', label: 'Stop', icon: 'square', run: async () => {
      if (!await confirmDialog({ title: `Stop ${app.title}?`, text: 'It stops running until you start it again. Nothing is deleted.', confirm: 'Stop' })) return;
      await followJob(await post(`/api/apps/installed/${enc(app.name)}/stop`), `Stopping ${app.title}…`);
      toast(`${app.title} is stopped.`);
      done();
    } });
  }
  if (app.upgrade_available) out.push({ id: 'update', label: 'Update', icon: 'download', run: updateRun(app, done) });
  return out;
}

// Start / Stop / Restart / Update buttons for an app. done() runs after each.
// None of them is primary: on an app's page, Open is the one primary action.
export function actionButtons(app, done) {
  return appVerbs(app, done).map((v) => h('button', { type: 'button', onclick: action(v.run) }, v.label));
}

function updateRun(app, done) {
  return async () => {
    const to = app.latest_version ? ` to version ${app.latest_version}` : '';
    if (!await confirmDialog({ title: `Update ${app.title}${to}?`, text: 'The app restarts while it updates. Your settings and files stay as they are.', confirm: 'Update' })) return;
    await followJob(await post(`/api/apps/installed/${enc(app.name)}/update`), `Updating ${app.title}…`);
    toast(`${app.title} is updated.`);
    done();
  };
}

export function updateButton(app, done, cls = 'button') {
  return h(cls, { type: 'button', onclick: action(updateRun(app, done)) }, 'Update');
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
  setTimeout(() => { if (el.isConnected) fn(); }, ms);
}
