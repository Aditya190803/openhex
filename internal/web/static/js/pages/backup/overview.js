// /backup: how safe your files are, at a glance.
import { h, mount, get, link, pill } from '../../ui.js';
import { planCard, needPool, undoPath } from './common.js';

export async function renderOverview(el, ctx) {
  const ov = await get('/api/backup/overview');
  const refresh = () => renderOverview(el, ctx);
  const header = h('div.page-head',
    h('div', h('h1', 'Backups'), h('p.muted', 'Undo points protect against mistakes. A backup somewhere else protects against a broken, stolen or burnt NAS. You want both.')));
  if (!ov.has_pools) {
    mount(el, header, needPool('Undo points and backups'), ways(false));
    return;
  }
  const plans = ov.plans.filter((p) => p.kind !== 'restore');
  const offsite = plans.filter((p) => p.kind === 'buddy' && p.enabled);
  const stale = plans.filter((p) => p.health.stale || p.health.level === 'bad');
  const unprotected = ov.folders.filter((f) => !f.protection.protected);

  const summary = h('div.cards.bk-summary',
    h('section.card',
      h('h2', 'Undo points'),
      h('p.bk-big', `${ov.protected} of ${ov.folders.length}`),
      h('p.muted', ov.folders.length ? 'folders get undo points on a schedule.' : 'You have no folders yet.'),
      unprotected.length ? h('p.hint', `Not protected: ${unprotected.slice(0, 4).map((f) => f.id).join(', ')}${unprotected.length > 4 ? '…' : ''}`) : null,
      link('/backup/undo', h('span.button.small' + (unprotected.length ? '.primary' : ''), unprotected.length ? 'Turn on undo points' : 'See undo points'))),
    h('section.card',
      h('h2', 'Backup somewhere else'),
      h('p.bk-big', offsite.length ? String(offsite.length) : 'None'),
      h('p.muted', offsite.length ? `buddy backup${offsite.length === 1 ? '' : 's'} running.` : 'Your files only live on this NAS.'),
      stale.length ? h('p', pill(`${stale.length} need${stale.length === 1 ? 's' : ''} a look`, 'bad')) : null,
      link('/backup/buddy', h('span.button.small' + (offsite.length ? '' : '.primary'), offsite.length ? 'Buddy backups' : 'Set up a buddy backup'))));

  const planList = plans.length
    ? h('section.stack', h('h2', 'Your backup plans'), plans.map((p) => planCard(p, refresh)))
    : null;
  const folderHint = ov.folders.length && !plans.length
    ? h('p.notice', 'Tip: a buddy backup copies your folders to a friend’s NAS every night. If something happens to this one, your files are still there.')
    : null;
  mount(el, header, summary, folderHint, planList, ways(true), recent(ov));
}

function ways(enabled) {
  const item = (path, title, text) => h('li', h('div.grow', enabled ? link(path, h('strong', title)) : h('strong', title), h('br'), h('span.hint', text)));
  return h('section.card',
    h('h2', 'What you can do'),
    h('ul.list',
      item('/backup/undo', 'Undo points', 'Go back in time on a folder, get an old version of a file back, or undo a mistake.'),
      item('/backup/buddy', 'Back up to a buddy', 'Swap backups with a friend or family member who also has a NAS.'),
      item('/backup/local', 'Copy to another pool', 'Keep a second copy on another set of disks in or plugged into this NAS.'),
      item('/backup/restore', 'Get files back from a buddy', 'Copy a backup back from your buddy’s box into a new folder.'),
      item('/backup/host', 'Be someone’s buddy', 'Keep a friend’s backup on this NAS, in a folder only they fill.'),
      item('/backup/import', 'Bring files over', 'Copy everything from an old NAS, a computer, or another TrueNAS.')));
}

function recent(ov) {
  const folders = ov.folders.filter((f) => f.protection.protected).slice(0, 6);
  if (!folders.length) return null;
  return h('section.card',
    h('h2', 'Look back in time'),
    h('p.muted', 'Pick a folder to see its undo points.'),
    h('div.bk-chips', folders.map((f) => link(undoPath(f.id), h('span.button.small', f.is_pool ? `${f.id} (pool)` : f.name)))));
}
