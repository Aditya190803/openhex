// /apps: your apps on the shelf, popular ones to add, then every installed
// app with its state and address, and where apps live.
import { h, mount, get, post, put, followJob, toast, action, empty, link, bytes, pageHead, card, notice, badge,
  sectionHead, iconButton, openMenu, list, listRow, modal } from '../../ui.js';
import { enc, statusPill, avatar, portalLink, portalAddress, pollWhile, isBusy, linkButton, appVerbs } from './common.js';
import { shelf } from './shelf.js';
import { popularRow } from './catalog.js';
import { watchUsage, cpuText, memText } from './usage.js';

export async function renderOverview(el, ctx) {
  const [data, popular] = await Promise.all([get('/api/apps'), popularRow().catch(() => null)]);
  const refresh = () => renderOverview(el, ctx);
  const d = data.docker;

  if (!d.pool) {
    return mount(el, h('div.apps-page',
      pageHead({ title: 'Apps', help: 'apps', text: 'Media servers, photo backup, file sync and more, running on your NAS.' }),
      choosePool(data.pools, data.recommend, data.why, refresh)));
  }

  const apps = data.apps;
  const head = pageHead({
    title: 'Apps', help: 'apps',
    text: summary(apps, d),
    actions: [linkButton('/apps/remote', 'Access from anywhere'), linkButton('/apps/catalog', 'Find an app', 'primary')],
  });

  const body = [];
  if (!d.ready) {
    body.push(notice('warn', [h('strong', 'Apps are not running right now. '), d.text, d.description ? ` ${d.description}` : '']));
  }
  const foot = h('span.grow', 'Need something that is not in the catalog? ',
    link('/apps/custom', 'Install a custom app'), ' from a Docker Compose file.');
  const more = popular ? h('section.apps-block', { 'aria-label': 'Popular' }, sectionHead('Popular', link('/apps/catalog', 'All apps')), popular) : null;
  if (!apps.length) {
    body.push(card({ title: 'Installed apps', foot },
      empty({ icon: 'layout-grid', title: 'No apps yet' },
        'Pick an app from the catalog. OpenHex makes folders for it and fills in the settings, so most apps need only a click.',
        linkButton('/apps/catalog', 'See popular apps'))));
    body.push(more, whereApps(d, data.pools, apps, refresh));
    return mount(el, h('div.apps-page', head, body));
  }

  body.push(shelf(apps, refresh, { add: false }), more);
  const cells = new Map();
  const running = apps.filter((a) => a.state === 'RUNNING').length;
  const table = h('div.table-wrap', h('table.table.apps-table',
    h('thead', h('tr',
      h('th', 'App'), h('th', 'Status'), h('th', 'Address'),
      h('th.num', 'CPU'), h('th.num', 'Memory'), h('th', h('span.sr-only', 'Actions')))),
    h('tbody', apps.map((a) => appRow(a, cells, refresh)))));
  const box = card({ title: 'Look after your apps', sub: `${apps.length} installed, ${running} running`, cls: 'apps-installed', foot }, table);
  box.querySelector('.card-foot').classList.add('start');
  body.push(box);
  body.push(whereApps(d, data.pools, apps, refresh));
  mount(el, h('div.apps-page', head, body));

  if (cells.size) {
    watchUsage(box, (r) => {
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

function appRow(a, cells, refresh) {
  const running = a.state === 'RUNNING';
  const detail = `/apps/installed/${enc(a.name)}`;
  // The line under the name: a problem first, then an update, then the version.
  let note = null;
  if (a.status && a.status.tone === 'bad' && a.status.help) note = h('span.apps-cell-sub.wrap.bad', a.status.help);
  else if (a.state === 'DEPLOYING' && a.status.help) note = h('span.apps-cell-sub.wrap', a.status.help);
  else if (a.upgrade_available) note = h('span.apps-cell-sub.update', a.latest_version ? `Version ${String(a.latest_version).replace(/^v(?=\d)/, '')} is available` : 'An update is available');
  else if (norm(a.title) !== norm(a.name)) note = h('span.apps-cell-sub', `Installed as ${a.name}`);
  else if (a.version) note = h('span.apps-cell-sub', `Version ${String(a.version).replace(/^v(?=\d)/, '')}`);

  const cpu = h('span', running ? '–' : '');
  const mem = h('span', running ? '–' : '');
  if (running) cells.set(a.name, { cpu, mem });

  const addr = running && a.portals.length ? h('span.apps-addrs', a.portals.map(portalAddress))
    : a.ports && a.ports.length ? h('span.apps-cell-quiet', `Port ${a.ports.join(', ')}`) : h('span.apps-cell-quiet', 'None');

  const name = link(detail, a.title);
  name.className = 'apps-cell-name';
  const more = iconButton('ellipsis', `More for ${a.title}`, (e) => openMenu(e.currentTarget, menuItems(a, detail, refresh)));
  more.setAttribute('aria-haspopup', 'menu');
  more.setAttribute('aria-expanded', 'false');
  more.removeAttribute('data-tip');
  // One small button: Open while it runs, Start or Restart when it does not.
  let open = null;
  if (running && a.portals.length) open = portalLink(a.portals[0], 'Open', '.button.sm');
  else {
    const verb = appVerbs(a, refresh).find((v) => v.id === (a.state === 'CRASHED' ? 'restart' : 'start'));
    if (verb) open = h('button.sm', { type: 'button', onclick: action(verb.run) }, verb.label);
  }

  return h('tr',
    h('td.apps-cell-app',
      h('div.cell-media',
        avatar(a.catalog_app || a.name, a.title),
        h('div.apps-cell-text', name, note))),
    h('td.apps-cell-status', statusPill(a.status)),
    h('td.apps-cell-addr', addr),
    h('td.num.apps-cell-cpu', h('span.apps-mob-label', 'CPU'), cpu),
    h('td.num.apps-cell-mem', h('span.apps-mob-label', 'Memory'), mem),
    h('td.apps-cell-act', h('div.apps-acts', open, more)));
}

function menuItems(a, detail, refresh) {
  const verbs = appVerbs(a, refresh);
  const items = verbs.map((v) => ({ label: v.label, icon: v.icon, onclick: () => action(v.run)() }));
  return [...items, items.length ? 'sep' : null, { label: 'App page', icon: 'info', href: detail }].filter(Boolean);
}

function choosePool(pools, recommend, why, refresh) {
  if (!pools.length) {
    return card({ title: 'Where apps live' },
      empty({ icon: 'hard-drive', title: 'Set up storage first' },
        'Apps keep their settings and files on a storage pool. Make a pool from your disks, then come back here.',
        linkButton('/setup', 'Set up storage', 'primary')));
  }
  // The recommended pool first and picked: an SSD, else the one with most room.
  const sorted = [...pools].sort((a, b) => (b.name === recommend) - (a.name === recommend));
  let picked = sorted[0].name;
  const rows = sorted.map((p, i) => h('li', h('label.list-row.clickable.apps-pool',
    h('input', { type: 'radio', name: 'apps-pool', value: p.name, checked: i === 0, onchange: () => { picked = p.name; } }),
    h('span.list-text', h('span.list-title', p.name), h('span.list-sub', poolFacts(p))),
    p.healthy === false ? h('span.list-side', badge('warn', 'Needs attention'))
      : p.name === recommend && pools.length > 1 ? h('span.list-side', badge('ok', 'Recommended')) : null)));
  return card({
    title: 'Choose where apps live',
    sub: why ? `Apps keep their settings and databases on a pool. ${why}` : 'Apps keep their settings and databases on a pool. Their photos, documents and downloads can go on any pool.',
    foot: [h('span.grow', 'TrueNAS makes a hidden ix-apps folder on it for the apps themselves.'),
      h('button.primary', { type: 'button', onclick: action(async () => {
        await followJob(await post('/api/apps/pool', { pool: picked }), 'Getting apps ready…');
        toast(`Apps now live on ${picked}.`);
        refresh();
      }) }, 'Use this pool')],
  }, h('ul.list.apps-pools', { role: 'radiogroup', 'aria-label': 'Pool for apps' }, rows));
}

// A pool's facts in words: "SSD, 820 GB free".
function poolFacts(p) {
  if (!p) return '';
  return `${p.kind ? `${p.kind}, ` : ''}${bytes(p.free)} free`;
}

// Where apps live, with Change when the NAS has another pool.
function whereApps(d, pools, apps, refresh) {
  const here = pools.find((p) => p.name === d.pool);
  const others = pools.filter((p) => p.name !== d.pool);
  const change = others.length ? h('button.sm', { type: 'button', onclick: () => movePool(d, here, others, apps, refresh) }, 'Change') : null;
  return card({ title: 'Where apps live', cls: 'apps-where' }, list([listRow({
    media: 'hard-drive',
    title: `Apps live on ${d.pool}`,
    sub: `${here ? `${poolFacts(here)}. ` : ''}New apps keep their settings and databases here; their photos, documents and downloads can go on any pool.`,
    side: change,
  })]));
}

// Move apps to another pool. TrueNAS can take the installed apps along
// (docker.update with migrate_applications): it copies them with the data
// it keeps for them and starts them on the new pool.
function movePool(d, here, others, apps, refresh) {
  let picked = others[0].name;
  const n = apps.length;
  const move = h('input', { type: 'checkbox', checked: n > 0 });
  const note = h('div.apps-move-note');
  const say = () => {
    const what = n === 1 ? 'your app' : `your ${n} apps`;
    mount(note, !n ? notice('info', `New apps will install on ${picked}.`)
      : move.checked ? notice('info', [h('strong', 'This takes a while. '),
        `TrueNAS stops ${what}, copies ${n === 1 ? 'it' : 'them'} with the data it keeps for ${n === 1 ? 'it' : 'them'} to ${picked}, then starts ${n === 1 ? 'it' : 'them'} again. `,
        'Expect a few minutes, or an hour or more if they keep a lot. Folders OpenHex made for apps and your shared folders stay where they are.'])
        : notice('warn', [h('strong', 'Installed apps do not move by themselves. '),
          `${n === 1 ? 'Your app stays' : `Your ${n} apps stay`} on ${d.pool} and ${n === 1 ? 'is' : 'are'} not listed or running until apps live on ${d.pool} again.`]));
    btn.textContent = n && move.checked ? `Move apps to ${picked}` : `Use ${picked}`;
  };
  const rows = others.map((p, i) => h('li', h('label.list-row.clickable.apps-pool',
    h('input', { type: 'radio', name: 'apps-move-pool', value: p.name, checked: i === 0, onchange: () => { picked = p.name; say(); } }),
    h('span.list-text', h('span.list-title', p.name), h('span.list-sub', poolFacts(p))),
    p.healthy === false ? h('span.list-side', badge('warn', 'Needs attention')) : null)));
  const btn = h('button.primary', { type: 'button' });
  const dlg = modal({
    title: 'Move apps to another pool',
    body: [
      h('p.apps-dialog-text', `Apps live on ${d.pool}${here ? ` (${poolFacts(here)})` : ''}. Pick where they should live instead.`),
      h('ul.list.apps-pools.apps-move-pools', { role: 'radiogroup', 'aria-label': 'Pool for apps' }, rows),
      n ? h('label.check.apps-move-check', move, h('span', n === 1 ? 'Move my installed app too' : `Move my ${n} installed apps too`)) : null,
      note,
    ],
    actions: [{ label: 'Cancel', cancel: true }],
  });
  move.addEventListener('change', say);
  btn.addEventListener('click', action(async () => {
    const to = picked;
    const migrate = n > 0 && move.checked;
    btn.disabled = true;
    try {
      const job = await put('/api/apps/pool', { pool: to, move: migrate });
      dlg.close();
      await followJob(job, `Moving apps to ${to}…`);
      toast(migrate ? `Your apps now live on ${to}.` : `Apps now live on ${to}.`);
    } finally { btn.disabled = false; refresh(); }
  }));
  const actions = dlg.el.querySelector('.actions');
  actions.append(btn);
  say();
}