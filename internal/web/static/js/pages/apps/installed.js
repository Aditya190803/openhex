// /apps/installed/<name>: one installed app: its state, address, usage,
// parts and files, what can be changed after install (settings, shared
// folders, version), its live log (?tab=logs), and how to remove it.
import { h, mount, get, go, post, action, badge, link, pageHead, dateTime, card, list, listRow, kvList, notice, modal, followJob, toast, tabs, iconButton, openMenu, icon } from '../../ui.js';
import { enc, fixPortal, statusPill, avatar, portalLink, portalAddress, appVerbs, removeApp, pollWhile, isBusy, catLabel, catalogHref, rollbackApp } from './common.js';
import { watchUsage, usagePanel } from './usage.js';
import { limitControls, limitsText } from './limits.js';
import { openSettings, addFolder, removeFolder } from './edit.js';
import { logsCard } from './logs.js';

const kinds = {
  managed: 'Kept by TrueNAS in its hidden apps folder',
  temporary: 'Temporary space, emptied when the app is reinstalled',
  memory: 'Memory only, emptied when the app restarts',
  network: 'A network share on another computer',
};

export async function renderInstalled(el, ctx, name) {
  const [data, versions] = await Promise.all([
    get(`/api/apps/installed/${enc(name)}`),
    get(`/api/apps/installed/${enc(name)}/versions`).catch(() => null)]);
  const a = data.app;
  const refresh = () => renderInstalled(el, ctx, name);
  const running = a.state === 'RUNNING';
  const tab = new URLSearchParams(location.search).get('tab') === 'logs' ? 'logs' : 'overview';
  const base = `/apps/installed/${enc(name)}`;
  const back = (versions && versions.rollback) || [];

  // The head: Open (or what gets the app going again) is the one primary
  // action; Change settings next to it; the rest in a menu.
  const verbs = appVerbs(a, refresh).filter((v) => !(a.state === 'CRASHED' && v.id === 'start'));
  let primary = running && a.portals.length ? portalLink(a.portals[0], null, '.button.primary') : null;
  if (!primary) {
    const want = a.state === 'CRASHED' ? 'restart' : 'start';
    const i = verbs.findIndex((v) => v.id === want);
    if (i >= 0) {
      const [v] = verbs.splice(i, 1);
      primary = h('button.primary', { type: 'button', onclick: action(v.run) }, v.label);
    }
  }
  const settingsBtn = data.can_edit ? h('button', { type: 'button', onclick: () => openSettings(a, refresh) }, 'Change settings') : null;
  const menuItems = [
    ...(running ? a.portals.slice(1) : []).map((p) => ({ label: p.name === 'Web UI' ? 'Open' : `Open ${p.name}`, icon: 'external-link', href: fixPortal(p.url), external: true })),
    ...verbs.map((v) => ({ label: v.id === 'update' ? 'Update…' : v.label, icon: v.icon, onclick: action(v.run) })),
    back.length ? { label: 'Go back a version…', icon: 'rotate-ccw', onclick: action(() => rollbackApp(a, versions, refresh)) } : null,
    'sep',
    { label: 'Remove…', icon: 'trash-2', danger: true, onclick: action(async () => { if (await removeApp(a, false)) go('/apps'); }) },
  ].filter(Boolean);
  const more = iconButton('ellipsis', 'More actions', (e) => openMenu(e.currentTarget, menuItems));
  const head = pageHead({
    title: a.title, media: avatar(a.catalog_app || a.name, a.title, 'lg'), back: { href: '/apps', label: 'Apps' },
    badges: [statusPill(a.status), a.upgrade_available ? badge('info', 'Update available') : null],
    text: a.description || null,
    actions: [more, settingsBtn, primary],
  });
  const nav = tabs([{ href: base, label: 'Overview' }, { href: `${base}?tab=logs`, label: 'Logs' }],
    tab === 'logs' ? `${base}?tab=logs` : base, { label: `${a.title} sections` });
  nav.classList.add('apps-tabs');

  if (tab === 'logs') {
    const start = a.state === 'STOPPED' ? h('button.primary', { type: 'button', onclick: action(async () => {
      const v = appVerbs(a, refresh).find((x) => x.id === 'start');
      if (v) await v.run();
    }) }, 'Start') : null;
    mount(el, h('div.apps-page', head, nav, logsCard(a, { start })));
    return;
  }

  const notices = [];
  if (a.status.help) notices.push(notice(a.status.tone === 'bad' ? 'warn' : 'info', a.status.help,
    a.state === 'CRASHED' ? link(`${base}?tab=logs`, 'See the log') : null));
  if (a.upgrade_available) {
    const v = versions && versions.update;
    notices.push(notice('info', [(v && v.version) || a.latest_version ? `Version ${(v && v.version) || a.latest_version} is available. ` : 'An update is available. ',
      'Updating restarts the app; its settings and files stay as they are.', a.custom ? ' Updating pulls newer images for it.' : ''],
    h('button.sm', { type: 'button', onclick: action(verbs.find((x) => x.id === 'update')?.run || (() => {})) }, 'Update')));
  }
  if (a.action_required) notices.push(notice('warn', 'TrueNAS says this app needs attention after its last change. Read its notes below.'));
  for (const p of data.problems) {
    notices.push(notice('warn', [
      h('strong', `${p.what || 'A task'} did not work`), p.when ? ` on ${dateTime(p.when)}. ` : '. ', p.text || 'TrueNAS gave no reason.',
      p.log ? h('details.apps-log-box', h('summary', 'Last lines of the log'), h('pre.apps-log', p.log)) : null]));
  }

  // The facts people look up: where to open it, what it is, what it uses.
  const fromCatalog = !a.custom && a.catalog_app ? catalogHref(a.catalog_app, a.train) : null;
  const act = (value, ...buttons) => h('span.apps-kv-act', h('span.apps-kv-val', value), h('span.apps-kv-btns', buttons));
  const ghost = (label, aria, onclick) => h('button.ghost.sm', { type: 'button', 'aria-label': aria || null, onclick }, label);
  const portsText = a.ports.length ? h('span.apps-mono', a.ports.map((p) => p.replace(/\/tcp$/, '')).join(', ')) : null;
  const details = card({ title: 'Details', cls: 'apps-details' }, kvList([
    ['Address', running && a.portals.length ? h('span.apps-addrs', a.portals.map(portalAddress))
      : h('span.muted', running ? 'This app has no web page.' : isBusy(a.state) ? 'It shows up once the app has started.' : 'Start the app to open it.')],
    portsText ? [a.ports.length > 1 ? 'Ports' : 'Port', data.can_edit
      ? act(portsText, ghost('Change', 'Change the port', () => openSettings(a, refresh, { focus: 'port' }))) : portsText] : null,
    a.version ? ['Version', act(a.version,
      a.upgrade_available ? ghost('Update', `Update ${a.title}`, action(verbs.find((x) => x.id === 'update')?.run || (() => {}))) : null,
      back.length ? ghost('Go back', 'Go back to an earlier version', action(() => rollbackApp(a, versions, refresh))) : null)] : null,
    data.resources ? ['Processor and memory', act(limitsText(data.resources.cpus, data.resources.memory),
      ghost('Change', 'Change processor and memory', () => changeLimits(a, data.resources, refresh)))] : null,
    data.gpu ? ['Graphics card', act(data.gpu.on ? (data.gpu.text || 'In use') : h('span.muted', 'Not used'),
      ghost('Change', 'Change the graphics card', () => openSettings(a, refresh)))] : null,
    ['Installed as', h('span.apps-mono', a.name)],
    (a.categories || []).length ? [a.categories.length > 1 ? 'Categories' : 'Category', a.categories.map(catLabel).join(', ')] : null,
    ['Comes from', a.custom ? 'A Docker Compose file you added' : fromCatalog ? link(fromCatalog, 'The app catalog') : 'The app catalog'],
  ]));

  const usage = running ? usagePanel(a.name) : null;
  if (usage) usage.el.classList.add('span-2');

  const n = a.containers.length;
  const parts = card({
    title: 'Parts', cls: 'apps-parts',
    sub: n > 1 ? `${a.title} runs as ${n} parts that work together.` : null,
    actions: n ? link(`${base}?tab=logs`, 'View logs') : null,
  }, n
    ? list(a.containers.map((c) => listRow({
      media: 'box', title: c.service, sub: h('span.apps-mono', c.image), side: badge(c.tone, c.text) })))
    : h('p.apps-quiet', a.state === 'STOPPED' ? 'Nothing is running while the app is stopped.' : 'No parts are running.'));

  const files = filesCard(a, data, refresh);

  const notes = a.notes ? card({ title: 'Notes from the app', cls: 'apps-notes-card' }, h('div.apps-notes', a.notes)) : null;
  if (!notes) files.classList.add('span-2');

  const removeRow = (title, sub, btn) => {
    const row = listRow({ title, sub, side: btn });
    row.querySelector('.list-sub').classList.add('wrap');
    row.querySelector('.list-title').classList.add('wrap');
    return row;
  };
  const remove = card({ title: 'Remove', cls: 'apps-remove span-2' }, list([
    removeRow('Remove the app, keep its files', 'Install it again with the same name to pick up where you left off.',
      h('button', { type: 'button', onclick: action(async () => { if (await removeApp(a, false)) go('/apps'); }) }, 'Remove')),
    removeRow('Remove the app and delete its data',
      data.own_folders ? `Deletes its settings and the folder ${data.own_folders}. Your own shared folders are not touched.`
        : 'Deletes its settings and the data TrueNAS keeps for it. Your own shared folders are not touched.',
      h('button.danger', { type: 'button', onclick: action(async () => { if (await removeApp(a, true)) go('/apps'); }) }, 'Remove and delete')),
  ]));

  mount(el, h('div.apps-page', head, nav,
    notices.length ? h('div.apps-notices', notices) : null,
    h('div.grid.stretch.apps-grid', details, parts, usage ? usage.el : null, files, notes, remove)));

  if (usage) watchUsage(usage.el, (r) => usage.update(r), { app: a.name });
  pollWhile(el, isBusy(a.state), () => { if (new URLSearchParams(location.search).get('tab') !== 'logs') refresh(); });
}

// Where the app keeps its own data (fixed since install) and the shared
// folders it can see (which can be added and taken away).
function filesCard(a, data, refresh) {
  const own = data.folders.filter((f) => !f.extra);
  const extra = data.folders.filter((f) => f.extra);
  const ownRows = own.map((f) => listRow({
    media: f.bulk ? 'folder-lock' : f.path ? 'folder' : f.kind === 'memory' ? 'memory-stick' : f.kind === 'network' ? 'network' : 'database',
    title: f.bulk && f.what ? `Your ${f.what}` : f.label,
    sub: f.path ? h('span.apps-mono', f.path) : kinds[f.kind] || f.kind,
    side: f.mount_path ? h('span.apps-mono.apps-mount', { title: 'Where it shows up inside the app' }, f.mount_path) : null,
  }));
  const extraRows = extra.map((f) => listRow({
    media: 'folder-open',
    title: f.path.split('/').pop(),
    sub: h('span.apps-mono', f.path),
    side: [
      f.mount_path ? h('span.apps-mono.apps-mount', { title: 'Where it shows up inside the app' }, f.mount_path) : null,
      badge('neutral', f.read_only ? 'Read only' : 'Can change files'),
      data.can_add_folders ? iconButton('x', `Stop sharing ${f.path.split('/').pop()}`, action(() => removeFolder(a, data, f, refresh))) : null,
    ],
  }));
  const bulk = own.find((f) => f.bulk && f.what);
  const lockNote = own.length && !a.custom ? h('div.apps-files-note.flush', icon('lock'),
    h('span', bulk ? `Where ${a.title} keeps your ${bulk.what} and its own data was picked at install. TrueNAS cannot move it later: to use another place, remove the app (keeping its files) and install it again.`
      : `Where ${a.title} keeps its own data was picked at install. TrueNAS cannot move it later.`)) : null;
  const add = data.can_add_folders ? h('button.sm', { type: 'button', onclick: () => addFolder(a, data, refresh) }, icon('folder-plus'), 'Add folder') : null;
  const sub = data.own_folders ? `OpenHex made the folder ${data.own_folders} for it.` : null;
  return card({ title: 'Files', cls: 'apps-files', sub, actions: add },
    own.length ? list(ownRows) : null,
    data.can_add_folders || extra.length ? h('div.apps-files-sec.flush', h('h3', 'Shared folders it can see'),
      extra.length ? null : h('p.apps-quiet', `None yet. Add one so ${a.title} can use files like your movies or photos.`)) : null,
    extra.length ? list(extraRows, { cls: 'apps-extra-list' }) : null,
    !own.length && !extra.length && !data.can_add_folders ? h('p.apps-quiet', 'TrueNAS did not report any folders for this app.') : null,
    lockNote);
}

// Change how many cores and how much memory an installed app may use. The
// app restarts with the new limits; its settings and files stay as they are.
function changeLimits(a, r, done) {
  const ctl = limitControls(r);
  modal({
    title: `Processor and memory for ${a.title}`,
    body: [h('p.apps-dialog-text', `${a.title} restarts with the new limits. Its settings and files stay as they are.`), ctl.node],
    actions: [{ label: 'Save', primary: true, onclick: async () => {
      const v = ctl.read();
      if (v.cpus === r.cpus && v.memory === r.memory) return true;
      await followJob(await post(`/api/apps/installed/${enc(a.name)}/resources`, v), `Changing ${a.title}…`);
      toast(`${a.title} can now use ${limitsText(v.cpus, v.memory).replace(/^Up to/, 'up to')}.`);
      done();
      return true;
    } }],
  });
}
