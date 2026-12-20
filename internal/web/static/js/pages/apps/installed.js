// /apps/installed/<name>: one installed app: its state, address, usage,
// parts and files, and how to remove it.
import { h, mount, get, go, post, action, badge, link, pageHead, dateTime, card, list, listRow, kvList, notice, modal, followJob, toast } from '../../ui.js';
import { enc, statusPill, avatar, portalLink, portalAddress, actionButtons, removeApp, pollWhile, isBusy, catLabel, catalogHref } from './common.js';
import { watchUsage, usagePanel } from './usage.js';
import { limitControls, limitsText } from './limits.js';

const kinds = {
  managed: 'Kept by TrueNAS in its hidden apps folder',
  temporary: 'Temporary space, emptied when the app is reinstalled',
  memory: 'Memory only, emptied when the app restarts',
  network: 'A network share on another computer',
};

export async function renderInstalled(el, ctx, name) {
  const data = await get(`/api/apps/installed/${enc(name)}`);
  const a = data.app;
  const refresh = () => renderInstalled(el, ctx, name);
  const running = a.state === 'RUNNING';

  const opens = running ? a.portals.map((p, i) => portalLink(p, null, i === 0 ? '.button.primary' : '.button')) : [];
  // Without an Open, the step that gets the app going again is the primary one.
  // A crashed app is restarted, not started: one button for it is enough.
  const verbs = actionButtons(a, refresh).filter((b) => !(a.state === 'CRASHED' && b.textContent === 'Start'));
  if (!opens.length) {
    const want = a.state === 'CRASHED' ? 'Restart' : 'Start';
    const i = verbs.findIndex((b) => b.textContent === want);
    if (i >= 0) { const [b] = verbs.splice(i, 1); b.classList.add('primary'); opens.push(b); }
  }
  const head = pageHead({
    title: a.title, media: avatar(a.catalog_app || a.name, a.title, 'lg'), back: { href: '/apps', label: 'Apps' },
    badges: [statusPill(a.status), a.upgrade_available ? badge('info', 'Update available') : null],
    text: a.description || null,
    // Secondary actions first, the one primary (Open) last.
    actions: [verbs, opens.slice(1).reverse(), opens[0]],
  });

  const notices = [];
  if (a.status.help) notices.push(notice(a.status.tone === 'bad' ? 'warn' : 'info', a.status.help));
  if (a.upgrade_available) {
    notices.push(notice('info', [a.latest_version ? `Version ${a.latest_version} is available. ` : 'An update is available. ',
      'Update restarts the app; its settings and files stay as they are.', a.custom ? ' Updating pulls newer images for it.' : '']));
  }
  if (a.action_required) notices.push(notice('warn', 'TrueNAS says this app needs attention after its last change. Read its notes below.'));
  for (const p of data.problems) {
    notices.push(notice('warn', [
      h('strong', `${p.what || 'A task'} did not work`), p.when ? ` on ${dateTime(p.when)}. ` : '. ', p.text || 'TrueNAS gave no reason.',
      p.log ? h('details.apps-log-box', h('summary', 'Last lines of the log'), h('pre.apps-log', p.log)) : null]));
  }

  // The facts people look up: where to open it, what it is, what it uses.
  const fromCatalog = !a.custom && a.catalog_app ? catalogHref(a.catalog_app, a.train) : null;
  const details = card({ title: 'Details', cls: 'apps-details' }, kvList([
    ['Address', running && a.portals.length ? h('span.apps-addrs', a.portals.map(portalAddress))
      : h('span.muted', running ? 'This app has no web page.' : isBusy(a.state) ? 'It shows up once the app has started.' : 'Start the app to open it.')],
    a.ports.length ? [a.ports.length > 1 ? 'Ports' : 'Port', h('span.apps-mono', a.ports.join(', '))] : null,
    a.version ? ['Version', a.version] : null,
    ['Installed as', h('span.apps-mono', a.name)],
    data.resources ? ['Processor and memory', h('span.apps-kv-act',
      h('span', limitsText(data.resources.cpus, data.resources.memory)),
      h('button.ghost.sm', { type: 'button', 'aria-label': 'Change processor and memory', onclick: () => changeLimits(a, data.resources, refresh) }, 'Change'))] : null,
    (a.categories || []).length ? [a.categories.length > 1 ? 'Categories' : 'Category', a.categories.map(catLabel).join(', ')] : null,
    ['Comes from', a.custom ? 'A Docker Compose file you added' : fromCatalog ? link(fromCatalog, 'The app catalog') : 'The app catalog'],
  ]));

  const usage = running ? usagePanel(a.name) : null;
  if (usage) usage.el.classList.add('span-2');

  const n = a.containers.length;
  const parts = card({
    title: 'Parts', cls: 'apps-parts',
    sub: n > 1 ? `${a.title} runs as ${n} parts that work together.` : null,
    foot: data.logs_note ? h('span.grow', data.logs_note) : null,
  }, n
    ? list(a.containers.map((c) => listRow({
      media: 'box', title: c.service, sub: h('span.apps-mono', c.image), side: badge(c.tone, c.text) })))
    : h('p.apps-quiet', a.state === 'STOPPED' ? 'Nothing is running while the app is stopped.' : 'No parts are running.'));
  const pf = parts.querySelector('.card-foot');
  if (pf) pf.classList.add('start');

  const files = card({
    title: 'Files', cls: 'apps-files',
    sub: data.own_folders ? `OpenHex made the folder ${data.own_folders} for it.` : null,
  }, data.folders.length
    ? list(data.folders.map((f) => listRow({
      media: f.path ? 'folder' : f.kind === 'memory' ? 'memory-stick' : f.kind === 'network' ? 'network' : 'database',
      title: f.label,
      sub: f.path ? h('span.apps-mono', f.path) : kinds[f.kind] || f.kind,
      side: [f.mount_path ? h('span.apps-mono.apps-mount', { title: 'Where it shows up inside the app' }, f.mount_path) : null,
        f.read_only ? badge('neutral', 'Read only') : null] })))
    : h('p.apps-quiet', 'TrueNAS did not report any folders for this app.'));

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

  mount(el, h('div.apps-page', head,
    notices.length ? h('div.apps-notices', notices) : null,
    h('div.grid.stretch.apps-grid', details, parts, usage ? usage.el : null, files, notes, remove)));

  if (usage) watchUsage(usage.el, (r) => usage.update(r), { app: a.name });
  pollWhile(el, isBusy(a.state), refresh);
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
