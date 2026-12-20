// /apps: where apps live, and every installed app with its state and address.
import { h, mount, get, post, followJob, toast, action, empty, link, bytes, pageHead } from '../../ui.js';
import { enc, statusPill, avatar, portalLink, portalAddress, pollWhile, isBusy } from './common.js';
import { watchUsage, cpuText, memText } from './usage.js';

export async function renderOverview(el, ctx) {
  const data = await get('/api/apps');
  const refresh = () => renderOverview(el, ctx);
  const d = data.docker;

  if (!d.pool) {
    return mount(el, h('div.apps-page',
      pageHead({ title: 'Apps', help: 'apps', text: 'Media servers, photo backup, file sync and more, running on your NAS.' }),
      choosePool(data.pools, refresh)));
  }

  const apps = data.apps;
  const head = pageHead({
    title: 'Apps', help: 'apps',
    text: summary(apps, d),
    actions: [
      link('/apps/remote', h('span.button', 'Access from anywhere')),
      link('/apps/catalog', h('span.button.primary', 'Browse apps'))],
  });

  const body = [];
  if (!d.ready) {
    body.push(h('div.notice.warn', h('p', h('strong', 'Apps are not running right now. '), d.text, d.description ? ` ${d.description}` : '')));
  }
  if (!apps.length) {
    body.push(empty('No apps yet',
      'Pick an app from the catalog. OpenHex makes folders for it and fills in the settings, so most apps need only a click.',
      link('/apps/catalog', h('span.button.primary', 'Browse apps'))));
    return mount(el, h('div.apps-page', head, body));
  }

  const cells = new Map();
  const table = h('div.card.apps-table-card',
    h('table.table.apps-table',
      h('thead', h('tr',
        h('th', 'App'), h('th', 'Status'), h('th.apps-col-addr', 'Address'),
        h('th.num', 'CPU'), h('th.num', 'Memory'), h('th', h('span.sr-only', 'Open')))),
      h('tbody', apps.map((a) => appRow(a, cells)))));
  body.push(table);
  body.push(h('p.apps-foot', 'Need something that is not in the catalog? ',
    link('/apps/custom', 'Install a custom app'), ' from a Docker Compose file.'));
  mount(el, h('div.apps-page', head, body));

  if (cells.size) {
    watchUsage(table, (r) => {
      const by = new Map((r.apps || []).map((u) => [u.name, u]));
      for (const [name, c] of cells) {
        const u = r.source === 'live' ? by.get(name) : null;
        c.cpu.textContent = u ? cpuText(u.cpu) : '–';
        c.mem.textContent = u ? memText(u.memory) : '–';
      }
    });
  }
  pollWhile(el, apps.some((a) => isBusy(a.state)), refresh);
}

// One sentence on how the apps are: where they live, how many run, what waits.
function summary(apps, d) {
  if (!apps.length) return `Apps live on the ${d.pool} pool.`;
  const running = apps.filter((a) => a.state === 'RUNNING').length;
  const updates = apps.filter((a) => a.upgrade_available).length;
  const n = apps.length;
  let s = `${n} ${n === 1 ? 'app' : 'apps'} on the ${d.pool} pool`;
  if (running === n) s += n === 1 ? ', running.' : running === 2 ? ', both running.' : ', all running.';
  else s += `, ${running} running.`;
  if (updates) s += ` ${updates === 1 ? 'One update is' : `${updates} updates are`} waiting.`;
  return s;
}

const norm = (s) => String(s || '').toLowerCase().replace(/[^a-z0-9]/g, '');

function appRow(a, cells) {
  const running = a.state === 'RUNNING';
  const detail = `/apps/installed/${enc(a.name)}`;
  let note = null;
  if (a.status && a.status.tone === 'bad' && a.status.help) note = h('span.apps-row-note.bad', a.status.help);
  else if (a.state === 'DEPLOYING' && a.status.help) note = h('span.apps-row-note', a.status.help);
  else if (a.upgrade_available) note = h('span.apps-row-note', a.latest_version ? `Version ${a.latest_version} is available` : 'An update is available');
  else if (norm(a.title) !== norm(a.name)) note = h('span.apps-row-note', `Installed as ${a.name}`);

  const cpu = h('span', running ? '–' : '');
  const mem = h('span', running ? '–' : '');
  if (running) cells.set(a.name, { cpu, mem });

  const addr = running && a.portals.length ? a.portals.map(portalAddress)
    : a.ports && a.ports.length ? h('span.muted', `Port ${a.ports.join(', ')}`) : h('span.muted', 'None');
  return h('tr',
    h('td.apps-cell-app',
      h('div.apps-app',
        avatar(a.catalog_app || a.name, a.title, 'sm'),
        h('div.apps-app-text', link(detail, a.title), note))),
    h('td.apps-cell-status', statusPill(a.status)),
    h('td.apps-col-addr', addr),
    h('td.num.apps-cell-cpu', h('span.apps-mob-label', 'CPU '), cpu),
    h('td.num.apps-cell-mem', h('span.apps-mob-label', 'Memory '), mem),
    h('td.apps-cell-open', running && a.portals.length ? portalLink(a.portals[0], 'Open', '.button.small') : null));
}

function choosePool(pools, refresh) {
  if (!pools.length) {
    return empty('Set up storage first',
      'Apps keep their settings and files on a storage pool. Make a pool from your disks, then come back here.',
      link('/setup', h('span.button.primary', 'Set up storage')));
  }
  let picked = pools[0].name;
  const choices = pools.map((p, i) => h('label.apps-pool',
    h('input', { type: 'radio', name: 'apps-pool', value: p.name, checked: i === 0, onchange: () => { picked = p.name; } }),
    h('span.apps-pool-text', h('strong', p.name), h('span.muted', `${bytes(p.free)} free`)),
    p.healthy === false ? h('span.pill.warn', 'Needs attention') : null));
  return h('section.apps-sec',
    h('h2', 'Choose where apps live'),
    h('p.apps-lead', 'Apps need a pool to keep their settings, databases and downloads. Pick your biggest or fastest one. You can still give each app other folders, like your Movies or Photos, when you install it.'),
    h('div.card.apps-pools', h('fieldset.apps-plain', h('legend.sr-only', 'Pool for apps'), choices),
      h('p.hint.apps-pools-note', 'TrueNAS makes a hidden ix-apps folder on it for the apps themselves.'),
      h('div.apps-form-foot', h('button.primary', { type: 'button', onclick: action(async () => {
        await followJob(await post('/api/apps/pool', { pool: picked }), 'Getting apps ready…');
        toast(`Apps now live on ${picked}.`);
        refresh();
      }) }, 'Use this pool'))));
}
