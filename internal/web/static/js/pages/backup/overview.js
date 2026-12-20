// /backup: how safe your files are, at a glance.
import { h, mount, get, link, pill, icon, bytes, pageHead, moreList } from '../../ui.js';
import { planCard, needPool, undoPath, tile, cardHead, sectionHead, buttonLink, schedulePills } from './common.js';

const NS = 'http://www.w3.org/2000/svg';
function svg(tag, attrs) {
  const el = document.createElementNS(NS, tag);
  for (const [k, v] of Object.entries(attrs || {})) el.setAttribute(k, v);
  return el;
}

// A ring showing how many of the folders are protected.
function ring(part, whole, tone) {
  const R = 40; const C = 2 * Math.PI * R;
  const frac = whole ? Math.min(1, part / whole) : 0;
  const s = svg('svg', { viewBox: '0 0 96 96', 'aria-hidden': 'true' });
  s.append(svg('circle', { cx: '48', cy: '48', r: String(R), class: 'bk-ring-track', fill: 'none', 'stroke-width': '9' }));
  if (frac > 0) {
    s.append(svg('circle', { cx: '48', cy: '48', r: String(R), class: 'bk-ring-fill', fill: 'none', 'stroke-width': '9', 'stroke-linecap': 'round',
      'stroke-dasharray': `${C * frac} ${C}`, transform: 'rotate(-90 48 48)' }));
  }
  return h('div.bk-ring.' + tone, { role: 'img', 'aria-label': `${part} of ${whole} folders protected` }, s,
    h('span.bk-ring-label', h('strong', String(part)), h('span', `of ${whole}`)));
}

export async function renderOverview(el, ctx) {
  const ov = await get('/api/backup/overview');
  const refresh = () => renderOverview(el, ctx);
  const header = pageHead({ title: 'Backups', icon: 'history', help: 'backups',
    text: 'Undo points protect against mistakes. A backup somewhere else protects against a broken, stolen or burnt NAS. You want both.' });
  if (!ov.has_pools) {
    mount(el, header, needPool('Undo points and backups'), ways(false));
    return;
  }
  const plans = ov.plans.filter((p) => p.kind !== 'restore');
  const offsite = plans.filter((p) => p.kind === 'buddy' && p.enabled);
  const stale = plans.filter((p) => p.health.stale || p.health.level === 'bad');
  const unprotected = ov.folders.filter((f) => !f.protection.protected);

  mount(el, header,
    hero(ov, plans, offsite, stale, unprotected),
    ov.folders.length && !plans.length
      ? h('div.notice.bk-tip', icon('lightbulb'), h('p', 'Tip: a buddy backup copies your folders to a friend’s NAS every night. If something happens to this one, your files are still there.'))
      : null,
    plans.length ? h('section.bk-plans', sectionHead('Your backup plans', null, buttonLink('/backup/buddy', 'users', 'Buddy backups', '.small')),
      // Plans that need a look come first; a long list shows the first few.
      moreList('div.stack', byUrgency(plans), (p) => planCard(p, refresh), { shown: 6 })) : null,
    recent(ov),
    ways(true));
}

function hero(ov, plans, offsite, stale, unprotected) {
  const total = ov.folders.length;
  const allSafe = total > 0 && !unprotected.length;
  const tone = stale.length ? 'bad' : allSafe && offsite.length ? 'ok' : 'warn';
  const headline = stale.length ? 'A backup needs a look'
    : allSafe && offsite.length ? 'Your files are well protected'
      : !offsite.length ? 'Your files only live on this NAS'
        : 'Some folders have no undo points';
  const sub = [
    total ? `${ov.protected} of ${total} folder${total === 1 ? '' : 's'} get undo points` : 'You have no folders yet',
    offsite.length ? `${offsite.length} buddy backup${offsite.length === 1 ? '' : 's'} running` : 'no copy somewhere else yet',
  ].join(' · ');

  const undoTone = !total ? 'muted' : allSafe ? 'ok' : ov.protected ? 'warn' : 'bad';
  const undoPanel = h('div.bk-hero-panel',
    ring(ov.protected, total, undoTone),
    h('div.bk-hero-body',
      h('h2', 'Undo points'),
      h('p.muted', total ? `${ov.protected} of ${total} folders get undo points on a schedule.` : 'You have no folders yet.'),
      unprotected.length ? h('div.bk-chips',
        h('span.hint', 'Not protected:'),
        unprotected.slice(0, 4).map((f) => h('span.bk-chip', icon(f.is_pool ? 'layers' : 'folder'), f.is_pool ? `${f.id} (pool)` : f.id)),
        unprotected.length > 4 ? h('span.hint', `+${unprotected.length - 4} more`) : null) : null,
      buttonLink('/backup/undo', unprotected.length ? 'shield-check' : 'history',
        unprotected.length ? 'Turn on undo points' : 'See undo points', '.small' + (unprotected.length ? '.primary' : ''))));

  const offPanel = h('div.bk-hero-panel',
    h('div.bk-offsite.' + (offsite.length ? 'ok' : 'warn'), icon(offsite.length ? 'cloud' : 'cloud-off'),
      h('span.bk-offsite-num', offsite.length ? String(offsite.length) : 'None')),
    h('div.bk-hero-body',
      h('h2', 'Backup somewhere else'),
      h('p.muted', offsite.length ? `Buddy backup${offsite.length === 1 ? '' : 's'} running.` : 'Your files only live on this NAS.'),
      stale.length ? h('p', pill(`${stale.length} need${stale.length === 1 ? 's' : ''} a look`, 'bad')) : null,
      buttonLink('/backup/buddy', offsite.length ? 'users' : 'plus',
        offsite.length ? 'Buddy backups' : 'Set up a buddy backup', '.small' + (offsite.length ? '' : '.primary'))));

  return h('section.bk-hero.' + tone,
    h('div.bk-hero-top',
      h('div.bk-hero-icon', icon(tone === 'ok' ? 'shield-check' : tone === 'bad' ? 'shield-alert' : 'shield')),
      h('div', h('p.bk-hero-kicker', 'Protection'), h('h2.bk-hero-title', headline), h('p.bk-hero-sub', sub))),
    h('div.bk-hero-panels', undoPanel, offPanel));
}

function ways(enabled) {
  const item = (path, ic, tone, title, text) => {
    const inner = [tile(ic, tone), h('div.bk-way-text', h('strong', title), h('span.hint', text)), enabled ? icon('chevron-right') : null];
    if (!enabled) return h('div.bk-way.bk-way-off', inner);
    const a = link(path, inner);
    a.className = 'bk-way';
    return a;
  };
  return h('section.card.bk-ways',
    cardHead('sparkles', 'violet', 'What you can do'),
    h('div.bk-way-grid',
      item('/backup/undo', 'history', 'accent', 'Undo points', 'Go back in time on a folder, get an old version of a file back, or undo a mistake.'),
      item('/backup/buddy', 'users', 'violet', 'Back up to a buddy', 'Swap backups with a friend or family member who also has a NAS.'),
      item('/backup/local', 'hard-drive', 'teal', 'Copy to another pool', 'Keep a second copy on another set of disks in or plugged into this NAS.'),
      item('/backup/restore', 'hard-drive-download', 'accent', 'Get files back from a buddy', 'Copy a backup back from your buddy’s box into a new folder.'),
      item('/backup/host', 'hand-helping', 'violet', 'Be someone’s buddy', 'Keep a friend’s backup on this NAS, in a folder only they fill.'),
      item('/backup/import', 'folder-input', 'teal', 'Bring files over', 'Copy everything from an old NAS, a computer, or another TrueNAS.')));
}

function recent(ov) {
  if (!ov.folders.length) return null;
  const folders = [...ov.folders].sort((a, b) => Number(b.protection.protected) - Number(a.protection.protected)).slice(0, 8);
  return h('section.card.bk-recent',
    cardHead('clock', 'accent', 'Look back in time', link('/backup/undo', 'All folders', icon('chevron-right'))),
    h('p.hint.bk-card-lead', 'Pick a folder to see its undo points.'),
    h('ul.list.bk-rows', folders.map((f) => {
      const p = f.protection;
      const a = link(undoPath(f.id),
        tile(f.is_pool ? 'layers' : 'folder', p.protected ? 'accent' : 'muted'),
        h('div.bk-row-main', h('strong', f.is_pool ? `${f.id} (pool)` : f.name), h('span.hint', `${f.id} · ${bytes(f.used)}`)),
        p.protected ? schedulePills(p.summary) : pill('No undo points', 'warn'),
        icon('chevron-right'));
      a.className = 'bk-row-link';
      return h('li', a);
    })));
}

const urgency = { bad: 0, warn: 1, running: 2 };
function byUrgency(plans) {
  const rank = (p) => (p.health.stale ? 0 : urgency[p.health.level] ?? 3);
  return plans.map((p, i) => [p, i]).sort((a, b) => rank(a[0]) - rank(b[0]) || a[1] - b[1]).map(([p]) => p);
}
