// /apps: where apps live, and every installed app with its state and actions.
import { h, mount, get, post, followJob, toast, action, empty, link, bytes } from '../../ui.js';
import { enc, statusPill, avatar, portalLink, actionButtons, pollWhile, isBusy } from './common.js';

export async function renderOverview(el, ctx) {
  const data = await get('/api/apps');
  const refresh = () => renderOverview(el, ctx);
  const d = data.docker;

  const head = h('div.page-head',
    h('div', h('h1', 'Apps'), h('p.muted', 'Media servers, photo backup, file sync and more, running on your NAS.')),
    d.pool ? h('div.actions',
      link('/apps/catalog', h('span.button.primary', 'Browse apps')),
      link('/apps/remote', h('span.button', 'Access from anywhere')),
      link('/apps/custom', h('span.button', 'Custom app'))) : null);

  if (!d.pool) return mount(el, head, choosePool(data.pools, refresh));

  const body = [];
  if (!d.ready) body.push(h('div.notice.warn', h('strong', 'Apps are not running right now. '), d.text, d.description ? ` ${d.description}` : ''));
  if (!data.apps.length) {
    body.push(empty('No apps yet', 'Pick an app from the catalog. OpenHex makes folders for it and fills in the settings, so most apps need only a click.',
      link('/apps/catalog', h('span.button.primary', 'Browse apps')),
      link('/apps/remote', h('span.button', 'Set up access from anywhere'))));
  } else {
    body.push(h('div.apps-grid', data.apps.map((a) => appCard(a, refresh))));
  }
  body.push(h('p.hint', `${d.text} Each app keeps its files in folders on this pool, unless you pick other folders when installing it.`));
  mount(el, head, body);
  pollWhile(el, data.apps.some((a) => isBusy(a.state)), refresh);
}

function appCard(a, refresh) {
  const open = a.state === 'RUNNING' ? a.portals.map((p) => portalLink(p, null, '.button.small.primary')) : [];
  return h('section.card.apps-card',
    h('div.apps-card-head',
      avatar(a.title),
      h('div.grow',
        h('h2.apps-title', link(`/apps/installed/${enc(a.name)}`, a.title)),
        h('div.row.apps-sub', statusPill(a.status),
          a.version ? h('span.muted', `Version ${a.version}`) : null,
          a.custom ? h('span.pill', 'Custom') : null,
          a.upgrade_available ? h('span.pill.info', 'Update available') : null))),
    a.title !== a.name ? h('p.hint', `Installed as ${a.name}`) : null,
    a.status.tone === 'bad' ? h('p.apps-bad', a.status.help) : a.state === 'DEPLOYING' ? h('p.hint', a.status.help) : null,
    h('div.row.apps-card-actions', open, actionButtons(a, refresh),
      link(`/apps/installed/${enc(a.name)}`, h('span.button.small', 'Details'))));
}

function choosePool(pools, refresh) {
  if (!pools.length) {
    return empty('Set up storage first',
      'Apps keep their settings and files on a storage pool. Make a pool from your disks, then come back here.',
      link('/setup', h('span.button.primary', 'Set up storage')));
  }
  let picked = pools[0].name;
  const choices = pools.map((p, i) => h('label.choice',
    h('input', { type: 'radio', name: 'apps-pool', value: p.name, checked: i === 0, onchange: () => { picked = p.name; } }),
    h('strong', p.name), h('span.muted', ` ${bytes(p.free)} free`),
    p.healthy === false ? h('span.pill.warn', 'Needs attention') : null));
  return h('section.card.apps-section',
    h('h2', 'Choose where apps live'),
    h('p', 'Apps need a pool to keep their settings, databases and downloads. TrueNAS makes a hidden ix-apps folder on it for the apps themselves.'),
    h('p.muted', 'Pick your biggest or fastest pool. You can still give each app other folders, like your Movies or Photos, when you install it.'),
    choices,
    h('div.actions', h('button.primary', { type: 'button', onclick: action(async () => {
      await followJob(await post('/api/apps/pool', { pool: picked }), 'Getting apps ready…');
      toast(`Apps now live on ${picked}.`);
      refresh();
    }) }, 'Use this pool')));
}
