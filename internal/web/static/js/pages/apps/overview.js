// /apps: where apps live, and every installed app with its state and actions.
import { h, mount, get, post, followJob, toast, action, empty, link, bytes, icon, pageHead } from '../../ui.js';
import { enc, statusPill, avatar, portalLink, portalAddress, actionButtons, pollWhile, isBusy, catLabel } from './common.js';
import { watchUsage, usageStrip, cpuText, memText } from './usage.js';

export async function renderOverview(el, ctx) {
  const data = await get('/api/apps');
  const refresh = () => renderOverview(el, ctx);
  const d = data.docker;

  const head = pageHead({
    title: 'Apps', icon: 'layout-grid', help: 'apps',
    text: 'Media servers, photo backup, file sync and more, running on your NAS.',
    actions: d.pool ? [
      link('/apps/remote', h('span.button', icon('globe'), 'Access from anywhere')),
      link('/apps/custom', h('span.button', icon('code'), 'Custom app')),
      link('/apps/catalog', h('span.button.primary', icon('layout-grid'), 'Browse apps'))] : [],
  });

  if (!d.pool) return mount(el, head, choosePool(data.pools, refresh));

  const body = [];
  if (!d.ready) {
    body.push(h('div.notice.warn', h('p', h('strong', 'Apps are not running right now. '), d.text, d.description ? ` ${d.description}` : '')));
  }
  if (!data.apps.length) {
    body.push(empty({ icon: 'layout-grid', title: 'No apps yet' },
      'Pick an app from the catalog. OpenHex makes folders for it and fills in the settings, so most apps need only a click.',
      link('/apps/catalog', h('span.button.primary', icon('layout-grid'), 'Browse apps')),
      link('/apps/remote', h('span.button', icon('globe'), 'Set up access from anywhere'))));
  } else {
    body.push(stats(data));
    const total = h('span.apps-sec-sub.apps-total', { hidden: true });
    body.push(h('div.apps-sec-head', h('h2', 'Installed apps'), h('span.count-badge', String(data.apps.length)), total));
    const strips = new Map();
    const grid = h('div.apps-grid', data.apps.map((a) => appCard(a, refresh, strips)),
      link('/apps/catalog', h('span.apps-add',
        h('span.apps-add-ico', icon('plus')),
        h('strong', 'Add an app'),
        h('span.muted', 'Browse the catalog'))));
    body.push(grid);
    if (strips.size) {
      watchUsage(grid, (r) => {
        const by = new Map((r.apps || []).map((u) => [u.name, u]));
        for (const [name, strip] of strips) strip.update(by.get(name));
        const live = [...strips.keys()].map((n) => by.get(n)).filter(Boolean);
        total.hidden = r.source !== 'live' || !live.length;
        total.textContent = `Using ${cpuText(live.reduce((t, u) => t + u.cpu, 0))} CPU and ${memText(live.reduce((t, u) => t + u.memory, 0))} memory`;
      });
    }
  }
  body.push(h('p.hint.apps-foot', icon('info'), h('span', `${d.text} Each app keeps its files in folders on this pool, unless you pick other folders when installing it.`)));
  mount(el, head, body);
  pollWhile(el, data.apps.some((a) => isBusy(a.state)), refresh);
}

// A row of numbers: how many apps, how many run, what needs a look.
function stats(data) {
  const apps = data.apps;
  const running = apps.filter((a) => a.state === 'RUNNING').length;
  const updates = apps.filter((a) => a.upgrade_available).length;
  const trouble = apps.filter((a) => a.status && a.status.tone === 'bad').length;
  const stat = (ic, tone, num, label, note) => h('div.apps-stat',
    h('span.tone-tile' + (tone ? '.' + tone : ''), icon(ic)),
    h('div', h('div.apps-stat-num', num), h('div.apps-stat-label', label), note ? h('div.apps-stat-note', note) : null));
  return h('section.card.apps-stats',
    stat('layout-grid', '', String(apps.length), apps.length === 1 ? 'App installed' : 'Apps installed'),
    stat('activity', running === apps.length ? 'ok' : 'warn', String(running), 'Running',
      running === apps.length ? 'All apps are up' : `${apps.length - running} not running`),
    stat(trouble ? 'triangle-alert' : 'arrow-up', trouble ? 'bad' : updates ? 'info' : '',
      String(trouble || updates), trouble ? 'Need attention' : updates === 1 ? 'Update available' : 'Updates available',
      trouble ? null : updates ? null : 'Everything is up to date'),
    stat('hard-drive', '', data.docker.pool, 'Apps pool', data.docker.ready ? 'Ready' : 'Not running'));
}

function appCard(a, refresh, strips) {
  const running = a.state === 'RUNNING';
  const open = running ? a.portals.map((p) => portalLink(p, null, '.button.small.primary')) : [];
  const detail = `/apps/installed/${enc(a.name)}`;
  const cat = (a.categories || [])[0];
  const strip = running ? usageStrip(a.name) : null;
  if (strip) strips.set(a.name, strip);
  return h('section.card.apps-card',
    h('div.apps-card-head',
      avatar(a.catalog_app || a.name, a.title, 'lg'),
      h('div.apps-card-text',
        h('div.apps-card-titlerow',
          h('h2.apps-title', link(detail, a.title)),
          statusPill(a.status)),
        h('div.apps-card-meta',
          a.version ? h('span', `Version ${a.version}`) : null,
          cat ? h('span', catLabel(cat)) : null,
          a.custom ? h('span.pill', 'Custom') : null,
          a.upgrade_available ? h('span.pill.info', 'Update available') : null))),
    a.description ? h('p.apps-card-desc', a.description) : null,
    a.title !== a.name ? h('p.hint.apps-card-as', `Installed as ${a.name}`) : null,
    a.status.tone === 'bad' ? h('p.apps-bad', icon('triangle-alert'), h('span', a.status.help))
      : a.state === 'DEPLOYING' ? h('p.hint', a.status.help) : null,
    running && a.portals.length ? h('div.apps-card-addr', a.portals.map(portalAddress))
      : a.ports && a.ports.length ? h('div.apps-card-addr.muted', icon('plug'), h('span', `Port ${a.ports.join(', ')}`)) : null,
    strip ? strip.el : null,
    h('div.apps-card-actions',
      // Three buttons fit a card: with an update waiting, Update takes Restart's place
      // (Restart stays on the app's own page).
      h('div.apps-card-btns', open, actionButtons(a, refresh).filter((b) => !(a.upgrade_available && b.textContent.trim() === 'Restart'))),
      link(detail, h('span.button.small.ghost.apps-more-btn', { title: `${a.title} details` }, h('span.sr-only', 'Details'), icon('chevron-right')))));
}

function choosePool(pools, refresh) {
  if (!pools.length) {
    return empty({ icon: 'hard-drive', title: 'Set up storage first' },
      'Apps keep their settings and files on a storage pool. Make a pool from your disks, then come back here.',
      link('/setup', h('span.button.primary', icon('hard-drive'), 'Set up storage')));
  }
  let picked = pools[0].name;
  const choices = pools.map((p, i) => h('label.choice.apps-pool',
    h('input', { type: 'radio', name: 'apps-pool', value: p.name, checked: i === 0, onchange: () => { picked = p.name; } }),
    h('span.tone-tile', icon('hard-drive')),
    h('span.apps-pool-text', h('strong', p.name), h('span.muted', ` ${bytes(p.free)} free`)),
    p.healthy === false ? h('span.pill.warn', 'Needs attention') : null));
  return h('section.card.apps-setup',
    h('div.card-head', h('div.card-title', h('span.tone-tile.big', icon('layout-grid')),
      h('div', h('h2', 'Choose where apps live'),
        h('p.muted.apps-setup-sub', 'Pick your biggest or fastest pool. You can still give each app other folders, like your Movies or Photos, when you install it.')))),
    h('p', 'Apps need a pool to keep their settings, databases and downloads. TrueNAS makes a hidden ix-apps folder on it for the apps themselves.'),
    h('div.apps-pools', choices),
    h('div.actions', h('button.primary', { type: 'button', onclick: action(async () => {
      await followJob(await post('/api/apps/pool', { pool: picked }), 'Getting apps ready…');
      toast(`Apps now live on ${picked}.`);
      refresh();
    }) }, icon('check'), 'Use this pool')));
}
