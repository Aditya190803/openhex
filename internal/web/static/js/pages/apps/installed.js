// /apps/installed/<name>: one installed app: its state, address, usage,
// parts and files, and how to remove it.
import { h, mount, get, go, action, pill, link, pageHead, dateTime } from '../../ui.js';
import { enc, statusPill, avatar, portalLink, portalAddress, actionButtons, removeApp, pollWhile, isBusy, catLabel, section } from './common.js';
import { watchUsage, usagePanel } from './usage.js';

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

  const head = pageHead({
    title: a.title, media: avatar(a.catalog_app || a.name, a.title, 'lg'), back: { href: '/apps', label: 'Apps' },
    badges: [statusPill(a.status)],
    text: a.description || null,
    actions: [actionButtons(a, refresh), running ? a.portals.map((p) => portalLink(p, null, '.button.primary')) : null],
  });

  const notices = [];
  if (a.status.help) {
    notices.push(h('div.notice' + (a.status.tone === 'bad' ? '.warn' : ''), h('p', a.status.help)));
  }
  if (a.upgrade_available) {
    notices.push(h('div.notice', h('p', a.latest_version ? `Version ${a.latest_version} is available. ` : 'An update is available. ',
      'Update restarts the app; its settings and files stay as they are.', a.custom ? ' Updating pulls newer images for it.' : '')));
  }
  if (a.action_required) notices.push(h('div.notice.warn', h('p', 'TrueNAS says this app needs attention after its last change. Read its notes below.')));
  for (const p of data.problems) {
    notices.push(h('div.notice.warn.apps-problem',
      h('p', h('strong', `${p.what || 'A task'} did not work`), p.when ? ` on ${dateTime(p.when)}. ` : '. ', p.text || 'TrueNAS gave no reason.'),
      p.log ? h('details.apps-log-box', h('summary', 'Last lines of the log'), h('pre.apps-log', p.log)) : null));
  }

  // The facts people look up: where to open it, what it is, what it uses.
  const catalogHref = !a.custom && a.catalog_app
    ? `/apps/catalog/${enc(a.catalog_app)}${a.train && a.train !== 'stable' && a.train !== 'community' ? `?train=${enc(a.train)}` : ''}` : null;
  const facts = h('div.card', h('dl.kv.apps-kv',
    h('dt', 'Address'), h('dd', running && a.portals.length ? h('span.apps-addrs', a.portals.map(portalAddress))
      : h('span.muted', running ? 'This app has no web page.' : 'Start the app to open it.')),
    a.ports.length ? [h('dt', a.ports.length > 1 ? 'Ports' : 'Port'), h('dd', a.ports.join(', '))] : null,
    a.version ? [h('dt', 'Version'), h('dd', a.version)] : null,
    h('dt', 'Installed as'), h('dd', h('code', a.name)),
    (a.categories || []).length ? [h('dt', a.categories.length > 1 ? 'Categories' : 'Category'), h('dd', a.categories.map(catLabel).join(', '))] : null,
    h('dt', 'Comes from'), h('dd', a.custom ? 'A Docker Compose file you added' : catalogHref ? link(catalogHref, 'The app catalog') : 'The app catalog')));

  const usage = running ? usagePanel(a.name) : null;

  const parts = a.containers.length
    ? h('div.card', h('ul.list.apps-list', a.containers.map((c) => h('li',
      h('div.apps-li-text', h('strong', c.service), h('code', c.image)),
      pill(c.text, c.tone)))))
    : h('p.muted', a.state === 'STOPPED' ? 'Nothing is running while the app is stopped.' : 'No parts are running.');

  const files = data.folders.length
    ? h('div.card', h('ul.list.apps-list', data.folders.map((f) => h('li',
      h('div.apps-li-text', h('strong', f.label),
        f.path ? h('code', f.path) : h('span.muted', kinds[f.kind] || f.kind),
        f.mount_path ? h('span.muted', `Shows up inside the app as ${f.mount_path}`) : null),
      f.read_only ? h('span.apps-li-side', 'Read only') : null))))
    : h('p.muted', 'TrueNAS did not report any folders for this app.');

  const remove = h('div.card.apps-remove',
    h('div.apps-remove-row',
      h('div', h('strong', 'Remove the app, keep its files'), h('p.muted', 'Install it again with the same name to pick up where you left off.')),
      h('button', { type: 'button', onclick: action(async () => { if (await removeApp(a, false)) go('/apps'); }) }, 'Remove')),
    h('div.apps-remove-row',
      h('div', h('strong', 'Remove the app and delete its data'), h('p.muted',
        data.own_folders ? `Deletes its settings and the folder ${data.own_folders}. Your own shared folders are not touched.`
          : 'Deletes its settings and the data TrueNAS keeps for it. Your own shared folders are not touched.')),
      h('button.danger', { type: 'button', onclick: action(async () => { if (await removeApp(a, true)) go('/apps'); }) }, 'Remove and delete')));

  const usageSec = usage ? section('Usage', usage.el) : null;
  mount(el, h('div.apps-page', head, notices,
    section('Details', facts),
    usageSec,
    section('Parts', a.containers.length > 1
      ? h('p.apps-lead', `${a.title} runs as ${a.containers.length} parts that work together.`) : null, parts,
    h('p.hint', data.logs_note)),
    section('Files', data.own_folders ? h('p.apps-lead', `OpenHex made the folder ${data.own_folders} for it.`) : null, files),
    a.notes ? section('Notes from the app', h('div.card.apps-notes', a.notes)) : null,
    section('Remove', remove)));

  if (usage) watchUsage(usageSec, (r) => usage.update(r), { app: a.name });
  pollWhile(el, isBusy(a.state), refresh);
}
