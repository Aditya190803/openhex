// /apps/installed/<name>: one installed app, its parts, folders and problems.
import { h, mount, get, link, go, action, pill } from '../../ui.js';
import { enc, statusPill, avatar, portalLink, actionButtons, removeApp, pollWhile, isBusy } from './common.js';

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

  const head = h('div.page-head',
    h('div', link('/apps', '← Apps'),
      h('div.row.apps-detail-title', avatar(a.title, 'big'),
        h('div', h('h1', a.title), h('div.row', statusPill(a.status),
          a.version ? h('span.muted', `Version ${a.version}`) : null,
          a.custom ? h('span.pill', 'Custom app') : null,
          a.title !== a.name ? h('span.hint', `Installed as ${a.name}`) : null)))),
    h('div.actions',
      a.state === 'RUNNING' ? a.portals.map((p) => portalLink(p, null, '.button.primary')) : null,
      actionButtons(a, refresh, false)));

  const body = [];
  if (a.status.help) body.push(h('div.notice' + (a.status.tone === 'bad' ? '.warn' : ''), a.status.help));
  if (a.upgrade_available) {
    body.push(h('div.notice', h('span.grow', a.latest_version ? `Version ${a.latest_version} is available.` : 'An update is available.'),
      a.custom ? h('span.hint', 'Updating pulls newer images for it.') : null));
  }
  if (a.action_required) body.push(h('div.notice.warn', 'TrueNAS says this app needs attention after its last change. Read its notes below.'));

  for (const p of data.problems) {
    body.push(h('section.card.apps-section.apps-problem',
      h('h2', `${p.what || 'A task'} did not work`),
      h('p', p.text || 'TrueNAS gave no reason.'),
      p.when ? h('p.hint', `On ${new Date(p.when).toLocaleString()}`) : null,
      p.log ? h('details', h('summary', 'Last lines of the log'), h('pre.apps-log', p.log)) : null));
  }

  body.push(h('section.card.apps-section',
    h('h2', 'Parts'),
    a.containers.length ? h('table.table',
      h('thead', h('tr', h('th', 'Part'), h('th', 'State'), h('th.apps-hide-small', 'Image'))),
      h('tbody', a.containers.map((c) => h('tr',
        h('td', c.service), h('td', pill(c.text, c.tone)), h('td.apps-hide-small', h('code', c.image))))))
      : h('p.muted', a.state === 'STOPPED' ? 'Nothing is running while the app is stopped.' : 'No parts are running.'),
    a.ports.length ? h('p.hint', `Uses port${a.ports.length > 1 ? 's' : ''} ${a.ports.join(', ')} on your NAS.`) : null,
    h('p.hint', data.logs_note)));

  body.push(h('section.card.apps-section',
    h('h2', 'Where it keeps its files'),
    data.folders.length ? h('ul.list', data.folders.map((f) => h('li',
      h('div.grow', h('strong', f.label), h('br'),
        f.path ? h('code', f.path) : h('span.muted', kinds[f.kind] || f.kind),
        f.mount_path ? h('span.hint', ` shows up inside the app as ${f.mount_path}`) : null),
      f.read_only ? h('span.pill', 'Read only') : null)))
      : h('p.muted', 'TrueNAS did not report any folders for this app.'),
    data.own_folders ? h('p.hint', `OpenHex made the folder ${data.own_folders} for it.`) : null));

  if (a.notes) body.push(h('section.card.apps-section', h('h2', 'Notes from the app'), h('div.apps-notes', a.notes)));

  body.push(h('section.card.st-danger.apps-section',
    h('h2', 'Remove'),
    h('div.st-danger-row',
      h('div', h('strong', 'Remove the app, keep its files'), h('p.muted', 'Install it again with the same name to pick up where you left off.')),
      h('button', { type: 'button', onclick: action(async () => { if (await removeApp(a, false)) go('/apps'); }) }, 'Remove')),
    h('div.st-danger-row',
      h('div', h('strong', 'Remove the app and delete its data'), h('p.muted',
        data.own_folders ? `Deletes its settings and the folder ${data.own_folders}. Your own shared folders are not touched.`
          : 'Deletes its settings and the data TrueNAS keeps for it. Your own shared folders are not touched.')),
      h('button.danger', { type: 'button', onclick: action(async () => { if (await removeApp(a, true)) go('/apps'); }) }, 'Remove and delete'))));

  mount(el, head, body);
  pollWhile(el, isBusy(a.state), refresh);
}
