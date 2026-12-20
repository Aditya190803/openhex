// /storage: every pool at a glance, free disks and the boot drive.
import { h, mount, get, post, meter, empty, link, toast, action, percent, icon, pageHead } from '../../ui.js';
import {
  healthPill, reasons, diskChip, checkText, checkTone, scheduleText, diskLabel, tempTag, diskIcon,
  ring, stat, layoutBar, layoutKey, parityOf, canFailText, tone, goLink, size, addUp, spaceSum,
} from './common.js';
import { importDialog, scheduleDialog } from './dialogs.js';

const enc = encodeURIComponent;

export async function renderOverview(el, ctx) {
  const [pools, disks, boot] = await Promise.all([
    get('/api/storage/pools'), get('/api/storage/disks'), get('/api/storage/boot').catch(() => null)]);
  const refresh = () => renderOverview(el, ctx);
  const unused = disks.filter((d) => d.unused);

  const head = pageHead({
    title: 'Storage', icon: 'hard-drive', help: 'storage',
    text: 'Your pools, the disks in them, and how healthy they are.',
    actions: [
      link('/storage/disks', h('span.button', icon('hard-drive'), 'All disks')),
      h('button', { type: 'button', onclick: action(() => importDialog(refresh)) }, icon('hard-drive-download'), 'Bring back a pool'),
      // One way to make a pool: here when there are pools, in the empty state when there are none.
      pools.length && unused.length ? link('/setup', h('span.button.primary', icon('plus'), 'New pool')) : null],
  });

  const body = [];
  if (!pools.length) {
    body.push(empty({ icon: 'database', title: 'No storage pool yet' },
      unused.length ? `You have ${unused.length} free disk${unused.length === 1 ? '' : 's'}. A pool joins disks together so you can keep files, apps and backups on them.`
        : 'Connect one or more disks to your NAS, then set up a pool.',
      unused.length ? link('/setup', h('span.button.primary', icon('sparkles'), 'Set up storage')) : null));
  } else {
    body.push(summary(pools, disks));
  }
  for (const p of pools) body.push(poolCard(p, refresh));
  if (pools.length && unused.length) body.push(freeCard(unused));
  if (boot) body.push(bootCard(boot));
  mount(el, head, h('div.st-page', body));
}

// Four numbers across the top: space, free, disks, health.
function summary(pools, disks) {
  const total = pools.reduce((a, p) => a + (p.size || 0), 0);
  const free = pools.reduce((a, p) => a + (p.free || 0), 0);
  const used = pools.reduce((a, p) => a + (p.used || 0), 0);
  const [u, f] = addUp([used, free], total);
  const look = disks.filter((d) => !d.boot && d.verdict.level !== 'good').length;
  const inPools = disks.filter((d) => d.pool && !d.boot).length;
  const tile = (ic, t, value, label, note) => h('div.card.st-sum',
    h('span.tone-tile' + (t ? '.' + t : ''), icon(ic)),
    h('div', h('div.st-sum-num', value), h('div.st-sum-label', label), note ? h('div.st-sum-note', note) : null));
  return h('div.st-sums',
    tile('database', '', size(total), pools.length === 1 ? 'Total space' : `Total space in ${pools.length} pools`, [size(used, u), ' used']),
    tile('chart-pie', '', size(free, f), 'Free space', total ? `${percent(free, total)}% of the total` : null),
    tile('hard-drive', '', String(disks.filter((d) => !d.boot).length), 'Disks', `${inPools} in pools, ${disks.filter((d) => d.unused).length} free`),
    tile(look ? 'triangle-alert' : 'shield-check', look ? 'warn' : 'ok', look ? String(look) : 'All good',
      look ? (look === 1 ? 'disk needs a look' : 'disks need a look') : 'Disk health',
      look ? link('/storage/disks', 'See which', icon('chevron-right')) : 'Every disk looks healthy'));
}

// The vdev groups of a pool as boxes of disk chips.
function layout(p) {
  const groups = p.groups.map((g) => h('div.st-vdev',
    h('div.st-vdev-head',
      h('span.st-vdev-kind', g.type === 'STRIPE' ? 'Single disks' : g.type, h('small', `${g.disks.length} disk${g.disks.length === 1 ? '' : 's'}`)),
      g.status !== 'ONLINE' ? h('span.pill.warn', g.status) : h('span.st-vdev-fail', icon(g.can_fail ? 'shield-check' : 'shield-off'), canFailText(g.can_fail, false))),
    h('div.st-chips', g.disks.map(diskChip)),
    layoutBar(g.type, g.disks.length)));
  if (p.spares.length) {
    groups.push(h('div.st-vdev.spare',
      h('div.st-vdev-head', h('span.st-vdev-kind', p.spares.length === 1 ? 'Spare' : 'Spares', h('small', 'takes over when a disk fails')),
        h('span.st-vdev-fail', icon('life-buoy'), 'Ready')),
      h('div.st-chips', p.spares.map(diskChip)),
      layoutBar('SPARE', 0, p.spares.length)));
  }
  const prot = p.groups.some((g) => parityOf(g.type, g.disks.length) > 0);
  return h('div.st-vdevs', groups, layoutKey({ prot, spare: p.spares.length > 0 }));
}

export function poolCard(p, refresh) {
  const running = p.scan && p.scan.running;
  const checkNow = h('button.small', { type: 'button', disabled: running, onclick: action(async () => {
    await post(`/api/storage/pools/${enc(p.name)}/scrub`, { action: 'start' });
    toast(`Integrity check of ${p.name} started. It can take a few hours.`);
    refresh();
  }) }, icon('scan'), 'Check now');
  const ct = checkTone(p);
  return h('section.card.st-pool',
    h('div.card-head',
      h('div.card-title', h('span.tone-tile' + (['warn', 'bad'].includes(tone(p.health)) ? '.' + tone(p.health) : ''), icon('database')),
        h('h2', p.name), healthPill(p.health), p.apps_pool ? h('span.pill.info', 'Apps live here') : null),
      link(`/storage/pools/${enc(p.name)}`, h('span.button.small', 'Details', icon('chevron-right')))),
    // A healthy pool's notes (such as "not checked yet") are already in the check line below.
    p.health.level !== 'good' ? reasons(p.health) : null,
    h('div.st-pool-body',
      h('div.st-usage',
        ring(p.used, p.size),
        h('div.st-usage-side',
          spaceSum(p.used, p.free, p.size),
          h('div.st-protect.' + (p.can_lose ? 'ok' : 'warn'), icon(p.can_lose ? 'shield-check' : 'shield-alert'),
            h('span', h('strong', String(p.can_lose)), p.can_lose === 1 ? ' more disk can fail' : ' more disks can fail')))),
      layout(p)),
    p.expanding !== null && p.expanding !== undefined ? h('div.notice', icon('refresh-cw'), h('p', `A disk group is being widened: ${Math.round(p.expanding)}% done.`)) : null,
    h('div.st-check',
      h('span.st-check-ico.' + ct, icon(ct === 'warn' ? 'shield-alert' : ct === 'ok' ? 'shield-check' : 'scan')),
      h('div.st-check-text',
        h('div', h('strong', 'Integrity check: '), checkText(p)),
        running ? meter(p.scan.percent || 0, 100) : null,
        h('span.hint', scheduleText(p.schedule))),
      h('div.st-check-actions', checkNow, h('button.small.ghost', { type: 'button', onclick: () => scheduleDialog(p, refresh) }, icon('calendar-clock'), 'Schedule'))));
}

function freeCard(unused) {
  return h('section.card.st-section.st-free',
    h('div.card-head',
      h('div.card-title', h('span.tone-tile', icon('hard-drive')), h('h2', 'Free disks'), h('span.count-badge', String(unused.length)))),
    h('p.st-lead', 'Connected but not used yet. Use them for a new pool, or open a pool to add space, replace a disk or add a spare.'),
    h('ul.st-rows', unused.map((d) => h('li.st-row',
      diskIcon(d),
      h('div.st-row-main',
        link(`/storage/disks/${enc(d.name)}`, h('strong', d.name)),
        h('span.st-row-sub', [diskLabel(d), d.model].filter(Boolean).join(' · '))),
      h('div.st-row-meta', tempTag(d.temp, d.type), healthPill(d.verdict)),
      goLink(`/storage/disks/${enc(d.name)}`, `Open ${d.name}`)))));
}

function bootCard(b) {
  const disks = b.groups.flatMap((g) => g.disks);
  return h('section.card.st-section.st-boot',
    h('div.card-head',
      h('div.card-title', h('span.tone-tile', icon('server')), h('h2', 'Boot drive'), healthPill(b.health)),
      h('span.hint', b.groups.length === 1 && b.groups[0].type === 'STRIPE' ? 'Single disk' : (b.groups[0] || {}).kind || '')),
    h('p.st-lead', 'TrueNAS itself lives here. It is separate from your pools and needs no care from you.'),
    reasons(b.health),
    h('div.st-boot-body',
      h('div.st-boot-space',
        h('div.st-boot-nums', h('strong', size(b.used)), h('span.muted', ' used of ', size(b.size), ', ', size(b.free, addUp([b.used, b.free], b.size)[1]), ' free')),
        meter(b.used, b.size)),
      h('div.st-chips', disks.map(diskChip))),
    h('p.hint.st-boot-check', icon('shield-check'), checkText(b)));
}
