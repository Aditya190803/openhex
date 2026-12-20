// /backup: how safe your files are, in one sentence, then plans and folders.
import { h, mount, get, link, pill, icon, bytes, pageHead, moreList } from '../../ui.js';
import { planList, needPool, undoPath, section, buttonLink, scheduleText } from './common.js';

const urgency = { bad: 0, warn: 1, running: 2 };
function byUrgency(plans) {
  const rank = (p) => (p.health.stale ? 0 : urgency[p.health.level] ?? 3);
  return plans.map((p, i) => [p, i]).sort((a, b) => rank(a[0]) - rank(b[0]) || a[1] - b[1]).map(([p]) => p);
}

// The page's lead: how protected the files are, and the one thing that helps most.
function lead(ov, plans) {
  const total = ov.folders.length;
  const offsite = plans.filter((p) => p.kind === 'buddy' && p.enabled);
  const stale = plans.filter((p) => p.health.stale || p.health.level === 'bad');
  const unprotected = total - ov.protected;
  const undo = !total ? 'You have no folders yet'
    : !unprotected ? `All ${total} folders get undo points`
      : `${ov.protected} of ${total} folders get undo points`;
  const away = offsite.length
    ? `${offsite.length === 1 ? 'a buddy backup keeps' : `${offsite.length} buddy backups keep`} a copy somewhere else`
    : 'nothing is copied off this NAS yet';
  let text = `${undo}, and ${away}.`;
  let act = null;
  if (stale.length) {
    text = `${stale.length === 1 ? 'A backup needs' : `${stale.length} backups need`} a look: see the plan below. ` + text;
  } else if (total && !offsite.length) {
    text += ' A buddy backup keeps your files safe if this NAS breaks or is stolen.';
    act = buttonLink('/backup/buddy', 'Set up a buddy backup', '.primary');
  } else if (unprotected) {
    text += ' Undo points let you take back a mistake.';
    act = buttonLink('/backup/undo', 'Turn on undo points', '.primary');
  }
  return { text, act };
}

function folderRow(f) {
  const p = f.protection;
  const a = link(undoPath(f.id),
    h('span.bk-row-text',
      h('strong', f.is_pool ? `${f.id} (whole pool)` : f.name),
      h('span.bk-sub', `${f.id}, ${bytes(f.used)}`)),
    h('span.bk-row-state', p.protected ? h('span.bk-state', scheduleText(p.summary)) : pill('No undo points', 'warn')),
    h('span.bk-chev', { 'aria-hidden': 'true' }, icon('chevron-right')));
  a.className = 'bk-row-link';
  return h('li', a);
}

const ways = [
  ['/backup/undo', 'Undo points', 'Go back in time on a folder, get an old version of a file back, or undo a mistake.'],
  ['/backup/buddy', 'Back up to a buddy', 'Swap backups with a friend or family member who also has a NAS.'],
  ['/backup/local', 'Copy to another pool', 'Keep a second copy on another set of disks in or plugged into this NAS.'],
  ['/backup/restore', 'Get files back from a buddy', 'Copy a backup back from your buddy’s box into a new folder.'],
  ['/backup/host', 'Be someone’s buddy', 'Keep a friend’s backup on this NAS, in a folder only they fill.'],
  ['/backup/import', 'Bring files over', 'Copy everything from an old NAS, a computer or another TrueNAS.'],
];

function waysList() {
  return h('div.card.bk-list-card', h('ul.list.bk-rows.bk-ways', ways.map(([path, title, text]) => {
    const a = link(path, h('span.bk-row-text', h('strong', title), h('span.bk-sub', text)),
      h('span.bk-chev', { 'aria-hidden': 'true' }, icon('chevron-right')));
    a.className = 'bk-row-link';
    return h('li', a);
  })));
}

export async function renderOverview(el, ctx) {
  const ov = await get('/api/backup/overview');
  const refresh = () => renderOverview(el, ctx);
  if (!ov.has_pools) {
    mount(el, pageHead({ title: 'Backups', help: 'backups',
      text: 'Undo points protect against mistakes. A backup somewhere else protects against a broken, stolen or burnt NAS.' }),
    needPool('Undo points and backups'));
    return;
  }
  const plans = ov.plans.filter((p) => p.kind !== 'restore');
  const { text, act } = lead(ov, plans);
  // Folders without undo points come first: they are what needs doing.
  const folders = [...ov.folders].sort((a, b) => Number(a.protection.protected) - Number(b.protection.protected));

  mount(el,
    pageHead({ title: 'Backups', help: 'backups', text, actions: act ? [act] : [] }),
    h('div.bk-page',
      plans.length ? section('Your backup plans', null, planList(byUrgency(plans), refresh, 6)) : null,
      ov.folders.length ? section('Folders', buttonLink('/backup/undo', 'Change undo points', '.small'),
        h('div.card.bk-list-card', moreList('ul.list.bk-rows', folders, folderRow, { shown: 8 }))) : null,
      section('Ways to keep files safe', null,
        h('p.bk-lead', 'Undo points protect against mistakes. A backup somewhere else protects against a broken, stolen or burnt NAS. You want both.'),
        waysList())));
}
