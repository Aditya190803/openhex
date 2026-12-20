// /apps/installed/<name>: one installed app, its parts, folders and problems.
import { h, mount, get, go, action, pill, icon, link } from '../../ui.js';
import { enc, statusPill, avatar, portalLink, portalAddress, actionButtons, removeApp, pollWhile, isBusy, backLink, catLabel } from './common.js';
import { watchUsage, usagePanel } from './usage.js';

const kinds = {
  managed: 'Kept by TrueNAS in its hidden apps folder',
  temporary: 'Temporary space, emptied when the app is reinstalled',
  memory: 'Memory only, emptied when the app restarts',
  network: 'A network share on another computer',
};
const kindIcons = { managed: 'database', temporary: 'clock', memory: 'memory-stick', network: 'network' };

export async function renderInstalled(el, ctx, name) {
  const data = await get(`/api/apps/installed/${enc(name)}`);
  const a = data.app;
  const refresh = () => renderInstalled(el, ctx, name);
  const cat = (a.categories || [])[0];
  const running = a.state === 'RUNNING';

  const hero = h('section.apps-hero',
    avatar(a.catalog_app || a.name, a.title, 'big'),
    h('div.apps-hero-text',
      h('h1', a.title),
      a.description ? h('p.apps-hero-desc', a.description) : null,
      h('div.apps-hero-meta', statusPill(a.status),
        a.version ? h('span.pill', `Version ${a.version}`) : null,
        a.custom ? h('span.pill', 'Custom app') : null,
        a.upgrade_available ? h('span.pill.info', 'Update available') : null,
        a.title !== a.name ? h('span.hint', `Installed as ${a.name}`) : null)),
    h('div.apps-hero-actions',
      running ? a.portals.map((p) => portalLink(p, null, '.button.primary')) : null,
      actionButtons(a, refresh, false)));

  const notices = [];
  if (a.status.help) {
    notices.push(h('div.notice' + (a.status.tone === 'bad' ? '.warn' : ''), h('p', a.status.help)));
  }
  if (a.upgrade_available) {
    notices.push(h('div.notice', h('p', h('strong', a.latest_version ? `Version ${a.latest_version} is available.` : 'An update is available.'),
      a.custom ? h('span.hint', ' Updating pulls newer images for it.') : null)));
  }
  if (a.action_required) notices.push(h('div.notice.warn', h('p', 'TrueNAS says this app needs attention after its last change. Read its notes below.')));

  const main = [];
  for (const p of data.problems) {
    main.push(h('section.card.apps-problem',
      h('div.card-head', h('div.card-title', h('span.tone-tile.bad', icon('circle-x')), h('h2', `${p.what || 'A task'} did not work`)),
        p.when ? h('span.hint', `On ${new Date(p.when).toLocaleString()}`) : null),
      h('p', p.text || 'TrueNAS gave no reason.'),
      p.log ? h('details.apps-log-box', h('summary', 'Last lines of the log'), h('pre.apps-log', p.log)) : null));
  }

  const usage = running ? usagePanel(a.name) : null;
  const liveDot = h('span.dot');
  const liveText = h('span', 'Connecting');
  if (usage) {
    main.push(h('section.card.apps-live-card',
      h('div.card-head', h('div.card-title', h('span.tone-tile', icon('activity')), h('h2', 'Live usage')),
        h('span.apps-live-dot', liveDot, liveText)),
      usage.el));
  }

  main.push(h('section.card',
    h('div.card-head', h('div.card-title', h('span.tone-tile', icon('boxes')), h('h2', 'Parts')),
      a.containers.length ? h('span.count-badge', String(a.containers.length)) : null),
    a.containers.length ? h('ul.list.apps-rows', a.containers.map((c) => h('li',
      h('span.apps-row-ico', icon('container')),
      h('div.apps-row-text', h('strong', c.service), h('code.apps-hide-small', c.image)),
      pill(c.text, c.tone))))
      : h('p.muted', a.state === 'STOPPED' ? 'Nothing is running while the app is stopped.' : 'No parts are running.'),
    h('p.hint.apps-note', icon('file-text'), h('span', data.logs_note))));

  main.push(h('section.card',
    h('div.card-head', h('div.card-title', h('span.tone-tile', icon('folder')), h('h2', 'Where it keeps its files'))),
    data.folders.length ? h('ul.list.apps-rows', data.folders.map((f) => h('li',
      h('span.apps-row-ico', icon(f.path ? 'folder' : kindIcons[f.kind] || 'folder')),
      h('div.apps-row-text', h('strong', f.label),
        f.path ? h('code', f.path) : h('span.muted', kinds[f.kind] || f.kind),
        f.mount_path ? h('span.hint', `Shows up inside the app as ${f.mount_path}`) : null),
      f.read_only ? h('span.pill', 'Read only') : null)))
      : h('p.muted', 'TrueNAS did not report any folders for this app.'),
    data.own_folders ? h('p.hint.apps-note', icon('folder-plus'), h('span', `OpenHex made the folder ${data.own_folders} for it.`)) : null));

  if (a.notes) {
    main.push(h('section.card',
      h('div.card-head', h('div.card-title', h('span.tone-tile', icon('file-text')), h('h2', 'Notes from the app'))),
      h('div.apps-notes', a.notes)));
  }

  const side = h('aside.card.apps-about',
    h('div.card-head', h('div.card-title', h('span.tone-tile', icon('info')), h('h2', 'At a glance'))),
    h('dl.kv.apps-facts',
      h('dt', 'Status'), h('dd', statusPill(a.status)),
      a.version ? [h('dt', 'Version'), h('dd', a.version)] : null,
      h('dt', 'Installed as'), h('dd', h('code', a.name)),
      cat ? [h('dt', 'Category'), h('dd', a.categories.map(catLabel).join(', '))] : null,
      a.ports.length ? [h('dt', a.ports.length > 1 ? 'Ports' : 'Port'), h('dd', a.ports.join(', '))] : null),
    running && a.portals.length ? h('div.apps-side-addr', h('h3', 'Open it at'), a.portals.map(portalAddress)) : null,
    a.ports.length ? h('p.hint', `Uses port${a.ports.length > 1 ? 's' : ''} ${a.ports.join(', ')} on your NAS.`) : null,
    !a.custom && a.catalog_app ? link(`/apps/catalog/${enc(a.catalog_app)}${a.train && a.train !== 'stable' && a.train !== 'community' ? `?train=${enc(a.train)}` : ''}`, h('span.button.small.ghost', icon('layout-grid'), 'See it in the catalog')) : null);

  const danger = h('section.card.danger-zone.apps-danger',
    h('div.card-head', h('div.card-title', h('span.tone-tile.bad', icon('trash-2')), h('h2', 'Remove'))),
    h('div.apps-danger-row',
      h('div', h('strong', 'Remove the app, keep its files'), h('p.muted', 'Install it again with the same name to pick up where you left off.')),
      h('button', { type: 'button', onclick: action(async () => { if (await removeApp(a, false)) go('/apps'); }) }, 'Remove')),
    h('div.apps-danger-row',
      h('div', h('strong', 'Remove the app and delete its data'), h('p.muted',
        data.own_folders ? `Deletes its settings and the folder ${data.own_folders}. Your own shared folders are not touched.`
          : 'Deletes its settings and the data TrueNAS keeps for it. Your own shared folders are not touched.')),
      h('button.danger', { type: 'button', onclick: action(async () => { if (await removeApp(a, true)) go('/apps'); }) }, 'Remove and delete')));

  const detail = h('div.apps-detail', h('div.apps-detail-main', main), side);
  mount(el, backLink('/apps', 'Apps'), hero, notices, detail, danger);
  if (usage) {
    watchUsage(detail, (r) => {
      usage.update(r);
      const live = r.source === 'live';
      liveDot.className = 'dot ' + (live ? 'ok' : 'warn');
      liveText.textContent = live ? 'Live' : 'Not available';
    }, { app: a.name });
  }
  pollWhile(el, isBusy(a.state), refresh);
}
