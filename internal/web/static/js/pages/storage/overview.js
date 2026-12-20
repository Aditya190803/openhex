// /storage: every pool at a glance, free disks and the boot drive.
import { h, mount, get, post, empty, link, toast, action, pageHead, bytes } from '../../ui.js';
import {
  healthPill, reasons, diskLabel, tempText, layoutBar, layoutKey, parityOf, tone, goLink, capacity,
  checkFacts, groupType, diskLink, canFailText, addUp, poolLine, stateWord,
} from './common.js';
import { importDialog, scheduleDialog } from './dialogs.js';

const enc = encodeURIComponent;

export async function renderOverview(el, ctx) {
  const [pools, disks, boot] = await Promise.all([
    get('/api/storage/pools'), get('/api/storage/disks'), get('/api/storage/boot').catch(() => null)]);
  const refresh = () => renderOverview(el, ctx);
  const unused = disks.filter((d) => d.unused);

  const head = pageHead({
    title: 'Storage', help: 'storage',
    text: headText(pools, disks),
    actions: [
      link('/storage/disks', h('span.button', 'All disks')),
      h('button', { type: 'button', onclick: action(() => importDialog(refresh)) }, 'Bring back a pool'),
      // One way to make a pool: here when there are pools, in the empty state when there are none.
      pools.length && unused.length ? link('/setup', h('span.button.primary', 'New pool')) : null],
  });

  const body = [];
  if (!pools.length) {
    body.push(empty({ title: 'No storage pool yet' },
      unused.length ? `You have ${unused.length} free disk${unused.length === 1 ? '' : 's'}. A pool joins disks together so you can keep files, apps and backups on them.`
        : 'Connect one or more disks to your NAS, then set up a pool.',
      unused.length ? link('/setup', h('span.button.primary', 'Set up storage')) : null));
  }
  for (const p of pools) body.push(poolSection(p, refresh));
  if (pools.length && unused.length) body.push(freeSection(unused));
  if (boot) body.push(bootSection(boot));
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

// The disk groups of a pool as a small table: kind, which disks, how many can fail.
function groupTable(p) {
  const nameOf = (m) => {
    if (!m.disk) return h('span.st-missing', 'missing disk');
    const t = tone(m.verdict);
    return h('span.st-member', diskLink(m.disk), t === 'warn' || t === 'bad' ? h('span.st-member-note.' + t, ` (${m.verdict.title.toLowerCase()})`) : null);
  };
  const names = (members) => members.flatMap((m, i) => (i ? [', ', nameOf(m)] : [nameOf(m)]));
  const rows = p.groups.map((g) => h('tr',
    h('td.st-group-type', groupType(g.type), h('span.w', layoutBar(g.type, g.disks.length))),
    h('td.st-group-disks', names(g.disks)),
    h('td', canFailText(g.can_fail, false),
      g.status !== 'ONLINE' ? h('span.st-group-state', healthPill({ level: 'attention', title: stateWord(g.status) })) : null)));
  if (p.spares.length) {
    rows.push(h('tr',
      h('td.st-group-type', p.spares.length === 1 ? 'Spare' : 'Spares', h('span.w', layoutBar('SPARE', 0, p.spares.length))),
      h('td.st-group-disks', names(p.spares)),
      h('td', h('span.muted', 'Takes over'))));
  }
  const prot = p.groups.some((g) => parityOf(g.type, g.disks.length) > 0);
  return [
    h('table.table.st-table.st-groups',
      h('thead', h('tr', h('th', 'Group'), h('th', 'Disks'), h('th', 'Can fail'))),
      h('tbody', rows)),
    h('div.w', layoutKey({ prot, spare: p.spares.length > 0 })),
  ];
}

export function poolSection(p, refresh) {
  const running = p.scan && p.scan.running;
  const checkNow = h('button.small', { type: 'button', disabled: running, onclick: action(async () => {
    await post(`/api/storage/pools/${enc(p.name)}/scrub`, { action: 'start' });
    toast(`Integrity check of ${p.name} started. It can take a few hours.`);
    refresh();
  }) }, 'Check now');
  const path = `/storage/pools/${enc(p.name)}`;
  return h('section.st-sec.st-pool',
    h('div.st-sec-head',
      h('div.st-sec-title', h('h2', link(path, p.name)), healthPill(p.health)),
      link(path, h('span.button.small', 'Details'))),
    h('p.st-sec-text', poolLine(p)),
    // A healthy pool's notes (such as "not checked yet") are already in the check row below.
    p.health.level !== 'good' ? reasons(p.health) : null,
    h('div.card.st-panel',
      h('div.st-block',
        h('h3', 'Space'),
        capacity(p.used, p.free, p.size),
        p.expanding !== null && p.expanding !== undefined ? h('p.st-note', `A disk group is being widened, ${Math.round(p.expanding)}% done.`) : null),
      h('div.st-block', h('h3', 'Disks'), groupTable(p)),
      h('div.st-block.st-check',
        h('h3', 'Integrity check'),
        h('div.st-check-row', checkFacts(p),
          h('div.st-check-actions', checkNow, h('button.small.ghost', { type: 'button', onclick: () => scheduleDialog(p, refresh) }, 'Schedule'))))));
}

function freeSection(unused) {
  return h('section.st-sec.st-free',
    h('div.st-sec-head', h('h2', 'Free disks')),
    h('p.st-sec-text', `${unused.length === 1 ? '1 disk is' : `${unused.length} disks are`} connected but not used yet. Use them for a new pool, or open a pool to add space, replace a disk or add a spare.`),
    h('div.card.st-panel', h('ul.list.st-rows', unused.map((d) => h('li.st-row',
      h('div.st-row-main',
        h('strong', diskLink(d.name)),
        h('span.st-row-sub', [diskLabel(d), d.model].filter(Boolean).join(', '))),
      h('div.st-row-end', d.temp ? tempText(d.temp, d.type) : null, healthPill(d.verdict)),
      goLink(`/storage/disks/${enc(d.name)}`, `Open ${d.name}`))))));
}

function bootSection(b) {
  const disks = b.groups.flatMap((g) => g.disks).filter((m) => m.disk);
  const where = disks.length ? [' It is on ', ...disks.flatMap((m, i) => [i ? (i === disks.length - 1 ? ' and ' : ', ') : '', diskLink(m.disk)]), '.'] : [];
  return h('section.st-sec.st-boot',
    h('div.st-sec-head', h('div.st-sec-title', h('h2', 'Boot drive'), healthPill(b.health))),
    h('p.st-sec-text', 'TrueNAS itself lives here. It is separate from your pools and needs no care from you.', where),
    b.health.level !== 'good' ? reasons(b.health) : null,
    h('div.card.st-panel',
      h('div.st-block', capacity(b.used, b.free, b.size)),
      h('div.st-block', checkFacts(b))));
}
