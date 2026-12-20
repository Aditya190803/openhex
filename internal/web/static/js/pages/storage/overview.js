// /storage: every pool as a card, then the free disks and the boot drive.
import {
  h, mount, get, post, empty, link, toast, action, pageHead, bytes, card, list, listRow, iconButton, openMenu, badge,
} from '../../ui.js';
import {
  healthPill, reasons, diskLabel, tempText, layoutBar, tone, capacity,
  groupType, diskLink, canFailText, addUp, poolLine, stateWord, checkLine, nextCheckText,
} from './common.js';
import { importDialog, scheduleDialog } from './dialogs.js';
import { encryptionRoots, lockedNotice } from './encryption.js';

const enc = encodeURIComponent;
const plural = (n, one, many) => `${n} ${n === 1 ? one : many}`;

export async function renderOverview(el, ctx) {
  const [pools, disks, boot] = await Promise.all([
    get('/api/storage/pools'), get('/api/storage/disks'), get('/api/storage/boot').catch(() => null)]);
  const locked = (await encryptionRoots()).filter((r) => r.locked);
  const refresh = () => renderOverview(el, ctx);
  const unused = disks.filter((d) => d.unused);

  const more = iconButton('ellipsis', 'More', (e) => openMenu(e.currentTarget, [
    { label: 'Bring back a pool', icon: 'hard-drive-download', onclick: () => action(() => importDialog(refresh))() },
  ]));
  more.setAttribute('aria-haspopup', 'menu');
  const head = pageHead({
    title: 'Storage', help: 'storage',
    text: headText(pools, disks),
    actions: [
      link('/storage/disks', h('span.button', 'All disks')),
      pools.length ? more : null,
      // One way to make a pool: here when there are pools, in the empty state when there are none.
      pools.length && unused.length ? link('/setup', h('span.button.primary', 'New pool')) : null],
  });

  const body = locked.map((r) => lockedNotice(r, refresh));
  if (!pools.length) {
    body.push(card({ cls: 'st-empty' }, empty({ icon: 'database', title: 'No storage pool yet' },
      unused.length ? `You have ${plural(unused.length, 'free disk', 'free disks')}. A pool joins disks together so you can keep files, apps and backups on them.`
        : 'Connect one or more disks to your NAS, then set up a pool.',
      unused.length ? link('/setup', h('span.button.primary', 'Set up storage')) : null,
      h('button', { type: 'button', onclick: action(() => importDialog(refresh)) }, 'Bring back a pool'))));
  }
  for (const p of pools) body.push(poolCard(p, refresh));
  const side = [pools.length && unused.length ? freeCard(unused) : null, boot ? bootCard(boot) : null].filter(Boolean);
  if (side.length) body.push(h('div.grid.stretch.st-side' + (side.length === 1 ? '.st-one' : ''), side));
  mount(el, head, h('div.st-page', body));
}

// The page head's sentence: free space of all pools, then how the disks are.
function headText(pools, disks) {
  const parts = [];
  if (pools.length) {
    const total = pools.reduce((a, p) => a + (p.size || 0), 0);
    const free = pools.reduce((a, p) => a + (p.free || 0), 0);
    const used = pools.reduce((a, p) => a + (p.used || 0), 0);
    const f = addUp([used, free], total)[1];
    parts.push(`${bytes(f)} free of ${bytes(total)}${pools.length === 1 ? '' : ` in ${pools.length} pools`}. `);
  }
  const data = disks.filter((d) => !d.boot);
  const look = data.filter((d) => d.verdict.level !== 'good').length;
  if (!data.length) return parts.join('') || 'No disks are connected.';
  if (look) {
    parts.push(link('/storage/disks', `${look} of ${data.length} disks need${look === 1 ? 's' : ''} a look`), '.');
  } else {
    parts.push(data.length === 1 ? 'The disk looks healthy.' : `All ${data.length} disks look healthy.`);
  }
  return parts;
}

// The disk groups of a pool as a table: kind with its strip, which disks, how many can fail.
function groupTable(p) {
  const nameOf = (m) => {
    if (!m.disk) return h('span.st-missing', 'missing disk');
    const t = tone(m.verdict);
    return h('span.st-member', diskLink(m.disk), t === 'warn' || t === 'bad' ? h('span.st-member-note.' + t, ` (${m.verdict.title.toLowerCase()})`) : null);
  };
  const names = (members) => members.flatMap((m, i) => (i ? [', ', nameOf(m)] : [nameOf(m)]));
  const rows = p.groups.map((g) => h('tr',
    h('td', h('span.st-group-type', h('span', groupType(g.type)), layoutBar(g.type, g.disks.length))),
    h('td.st-group-disks', names(g.disks)),
    h('td', g.status !== 'ONLINE' ? healthPill({ level: 'attention', title: stateWord(g.status) }) : badge('ok', 'Online')),
    h('td.num', canFailText(g.can_fail, false))));
  if (p.spares.length) {
    rows.push(h('tr',
      h('td', h('span.st-group-type', h('span', p.spares.length === 1 ? 'Spare' : 'Spares'), layoutBar('SPARE', 0, p.spares.length))),
      h('td.st-group-disks', names(p.spares)),
      h('td', badge('neutral', 'Standing by')),
      h('td.num.muted', 'Takes over')));
  }
  return h('div.table-wrap', h('table.table.st-groups',
    h('thead', h('tr', h('th', 'Disk group'), h('th', 'Disks'), h('th', 'Status'), h('th.num', 'Can fail'))),
    h('tbody', rows)));
}

export function poolCard(p, refresh) {
  const running = p.scan && p.scan.running;
  const path = `/storage/pools/${enc(p.name)}`;
  const checkNow = h('button.sm', { type: 'button', disabled: running, onclick: action(async () => {
    await post(`/api/storage/pools/${enc(p.name)}/scrub`, { action: 'start' });
    toast(`Integrity check of ${p.name} started. It can take a few hours.`);
    refresh();
  }) }, 'Check now');
  const next = p.schedule && p.schedule.enabled ? `Next ${nextCheckText(p).replace(/\.$/, '')}.` : null;
  const title = [link(path, p.name), healthPill(p.health)];
  return card({
    title, label: `Pool ${p.name}`, cls: 'st-pool', sub: poolLine(p),
    actions: [link(path, h('span.button.sm', 'Details'))],
    foot: [
      h('span.grow.st-foot-text', h('span', checkLine(p)), next ? h('span.st-foot-next', next) : null),
      h('button.sm.ghost', { type: 'button', onclick: () => scheduleDialog(p, refresh) }, 'Schedule'),
      checkNow],
  },
  // A healthy pool's notes (such as "not checked yet") are already in the foot.
  p.health.level !== 'good' ? reasons(p.health) : null,
  capacity(p.used, p.free, p.size),
  p.expanding !== null && p.expanding !== undefined ? h('p.st-note', `A disk group is being widened, ${Math.round(p.expanding)}% done.`) : null,
  groupTable(p));
}

function freeCard(unused) {
  return card({
    title: 'Free disks', cls: 'st-free',
    sub: `${plural(unused.length, 'disk is', 'disks are')} connected but not in a pool`,
    foot: h('span.grow.st-foot-text', 'Use them for a new pool, or open a pool to add space or a spare.'),
  }, list(unused.map((d) => listRow({
    href: `/storage/disks/${enc(d.name)}`, media: 'hard-drive',
    title: d.name, sub: [diskLabel(d), d.model].filter(Boolean).join(', '),
    side: [d.temp ? tempText(d.temp, d.type) : null, healthPill(d.verdict)],
  }))));
}

function bootCard(b) {
  const disks = b.groups.flatMap((g) => g.disks).filter((m) => m.disk);
  return card({
    title: ['Boot drive', healthPill(b.health)], label: 'Boot drive', cls: 'st-boot',
    sub: 'TrueNAS itself lives here. It needs no care from you.',
    foot: h('span.grow.st-foot-text', checkLine(b)),
  },
  b.health.level !== 'good' ? reasons(b.health) : null,
  capacity(b.used, b.free, b.size),
  disks.length ? list(disks.map((m) => listRow({
    href: `/storage/disks/${enc(m.disk)}`, media: 'hard-drive', title: m.disk,
    sub: [m.size ? bytes(m.size) : null, m.model].filter(Boolean).join(', ') || 'Boot disk',
    side: m.temp ? tempText(m.temp, m.type) : null,
  }))) : null);
}
