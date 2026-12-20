// /backup: how well the files are protected, the one thing that helps most,
// then the backup plans, the folders and the other ways to keep files safe.
import { h, mount, get, link, pill, badge, bytes, ago, pageHead, moreList, card, list, listRow, stat, meterRow, percent } from '../../ui.js';
import { planRows, needPool, undoPath, buttonLink, scheduleText } from './common.js';

const urgency = { bad: 0, warn: 1, running: 2 };
function byUrgency(plans) {
  const rank = (p) => (p.health.stale ? 0 : urgency[p.health.level] ?? 3);
  return plans.map((p, i) => [p, i]).sort((a, b) => rank(a[0]) - rank(b[0]) || a[1] - b[1]).map(([p]) => p);
}

// The protection card: undo points as a meter, copies kept elsewhere as a
// number, a status badge and the one action that helps most.
function protection(ov, plans) {
  const total = ov.folders.length;
  const prot = ov.protected;
  const unprotected = total - prot;
  const offsite = plans.filter((p) => p.kind === 'buddy' && p.enabled);
  const local = plans.filter((p) => p.kind === 'local' && p.enabled);
  const stale = plans.filter((p) => p.health.stale || p.health.level === 'bad');

  let tone = 'ok';
  let word = 'Well protected';
  let advice = 'Every folder gets undo points and a copy is kept somewhere else.';
  let act = null;
  if (stale.length) {
    tone = 'bad'; word = stale.length === 1 ? 'A backup needs a look' : `${stale.length} backups need a look`;
    advice = 'A backup has not made a good copy lately. Open the plan below to see why.';
  } else if (total && !offsite.length) {
    tone = 'warn'; word = 'Nothing kept elsewhere';
    advice = 'A buddy backup keeps your files safe if this NAS breaks or is stolen.';
    act = buttonLink('/backup/buddy', 'Set up a buddy backup', '.primary');
  } else if (unprotected) {
    tone = 'warn'; word = 'Partly protected';
    advice = 'Undo points let you take back a mistake, like a deleted folder or files locked by ransomware.';
    act = buttonLink('/backup/undo', 'Turn on undo points', '.primary');
  }

  const lastGood = offsite.map((p) => p.last_good).filter(Boolean).sort().pop();
  const undo = h('div.bk-prot-part',
    stat({ label: 'Folders with undo points', value: String(prot), unit: `of ${total}` }),
    meterRow(prot, total || 1, {
      label: h('span', !total ? 'You have no folders yet' : unprotected ? `${unprotected} ${unprotected === 1 ? 'folder has' : 'folders have'} none` : 'Every folder is covered'),
      right: h('span', `${percent(prot, total || 1)}%`) }));
  undo.querySelector('.meter').classList.remove('warn', 'bad');
  const away = h('div.bk-prot-part',
    stat({ label: 'Copies kept elsewhere', value: String(offsite.length), unit: offsite.length === 1 ? 'buddy backup' : 'buddy backups',
      sub: offsite.length ? (lastGood ? `Last good copy ${ago(lastGood)}` : 'No good copy yet')
        : local.length ? `Only on this NAS: ${local.length === 1 ? 'a copy' : `${local.length} copies`} to another pool`
          : 'Nothing is copied off this NAS yet' }));
  return card({ title: 'Protection', sub: 'Undo points take back mistakes. A copy somewhere else survives a broken, stolen or burnt NAS.',
    actions: [badge(tone, word)], cls: 'bk-protection',
    foot: [h('span.grow.bk-advice', advice), act] },
  h('div.bk-prot', undo, away));
}

function folderRow(f) {
  const p = f.protection;
  return listRow({
    href: undoPath(f.id), media: f.is_pool ? 'database' : 'folder',
    title: f.is_pool ? `${f.id} (whole pool)` : f.name,
    sub: `${f.id}, ${bytes(f.used)}`,
    side: p.protected ? h('span.bk-sched', { title: scheduleText(p.summary) }, scheduleText(p.summary)) : pill('No undo points', 'warn'),
  });
}

const ways = [
  ['/backup/undo', 'history', 'Undo points', 'Go back in time on a folder or get an old file back.'],
  ['/backup/buddy', 'users', 'Back up to a buddy', 'Swap backups with a friend who also has a NAS.'],
  ['/backup/local', 'hard-drive-download', 'Copy to another pool', 'A second copy on other disks in this NAS.'],
  ['/backup/restore', 'download', 'Get files back from a buddy', 'Copy a backup back into a new folder.'],
  ['/backup/host', 'server', 'Be someone’s buddy', 'Keep a friend’s backup on this NAS.'],
  ['/backup/import', 'folder-input', 'Bring files over', 'From an old NAS, a computer or another TrueNAS.'],
];

export async function renderOverview(el, ctx) {
  const ov = await get('/api/backup/overview');
  const refresh = () => renderOverview(el, ctx);
  const head = pageHead({ title: 'Backups', help: 'backups',
    text: 'Undo points and copies of your folders, and how well each folder is protected.' });
  if (!ov.has_pools) { mount(el, head, needPool('Undo points and backups')); return; }
  const plans = ov.plans.filter((p) => p.kind !== 'restore');
  // Folders without undo points come first: they are what needs doing.
  const folders = [...ov.folders].sort((a, b) => Number(a.protection.protected) - Number(b.protection.protected));
  const n = plans.length;

  const plansCard = n
    ? card({ title: 'Your backup plans', sub: `${n} ${n === 1 ? 'plan' : 'plans'}`, cls: 'bk-plans-card span-2',
      actions: [link('/backup/buddy', 'Buddy backups'), link('/backup/local', 'Copies')] },
    planRows(byUrgency(plans), refresh, 6))
    : null;
  const foldersCard = ov.folders.length
    ? card({ title: 'Folders', sub: 'Undo point schedule for each folder', cls: 'bk-folders-card',
      actions: [link('/backup/undo', 'Change')] },
    moreList('ul.list', folders, folderRow, { shown: 6 }))
    : null;
  const waysCard = card({ title: 'Ways to keep files safe', cls: 'bk-ways-card' },
    list(ways.map(([href, ic, title, sub]) => listRow({ href, media: ic, title, sub }))));

  mount(el, head,
    h('div.bk-page',
      protection(ov, plans),
      h('div.grid.bk-grid', plansCard, foldersCard, waysCard)));
}
