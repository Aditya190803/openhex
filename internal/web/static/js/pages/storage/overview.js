// /storage: every pool at a glance, free disks and the boot drive.
import { h, mount, get, post, meter, empty, link, toast, action, bytes } from '../../ui.js';
import { healthPill, reasons, diskChip, checkText, scheduleText, poolSpace, diskLabel, temp } from './common.js';
import { importDialog, scheduleDialog } from './dialogs.js';

const enc = encodeURIComponent;

export async function renderOverview(el, ctx) {
  const [pools, disks, boot] = await Promise.all([
    get('/api/storage/pools'), get('/api/storage/disks'), get('/api/storage/boot').catch(() => null)]);
  const refresh = () => renderOverview(el, ctx);
  const unused = disks.filter((d) => d.unused);

  const head = h('div.page-head',
    h('div', h('h1', 'Storage'), h('p.muted', 'Your pools, the disks in them, and how healthy they are.')),
    h('div.actions',
      link('/storage/disks', h('span.button', 'All disks')),
      h('button', { type: 'button', onclick: action(() => importDialog(refresh)) }, 'Bring back a pool'),
      unused.length ? link('/setup', h('span.button.primary', pools.length ? 'New pool' : 'Set up storage')) : null));

  const body = [];
  if (!pools.length) {
    body.push(empty('No storage pool yet',
      unused.length ? `You have ${unused.length} free disk${unused.length === 1 ? '' : 's'}. A pool joins disks together so you can keep files, apps and backups on them.`
        : 'Connect one or more disks to your NAS, then set up a pool.',
      unused.length ? link('/setup', h('span.button.primary', 'Set up storage')) : null));
  }
  for (const p of pools) body.push(poolCard(p, refresh));
  if (pools.length && unused.length) {
    body.push(h('section.card.st-section',
      h('div.row.spread', h('h2', 'Free disks'), link('/setup', h('span.button.small', 'Make a new pool'))),
      h('p.muted', 'These disks are connected but not used yet. You can make a new pool with them, or use them to grow a pool, replace a disk, or as a spare (open a pool\'s details).'),
      h('ul.list', unused.map((d) => h('li',
        link(`/storage/disks/${enc(d.name)}`, h('strong', d.name)),
        h('span.muted', `${diskLabel(d)}${d.model ? ', ' + d.model : ''}`),
        h('span.grow'), d.verdict.level !== 'good' ? healthPill(d.verdict) : null, h('span.muted', temp(d.temp)))))));
  }
  if (boot) body.push(bootCard(boot));
  mount(el, head, body);
}

export function poolCard(p, refresh) {
  const running = p.scan && p.scan.running;
  const checkNow = h('button.small', { type: 'button', disabled: running, onclick: action(async () => {
    await post(`/api/storage/pools/${enc(p.name)}/scrub`, { action: 'start' });
    toast(`Integrity check of ${p.name} started. It can take a few hours.`);
    refresh();
  }) }, 'Check now');
  return h('section.card.st-pool',
    h('div.row.spread',
      h('div.row', h('h2.st-title', p.name), healthPill(p.health), p.apps_pool ? h('span.pill.info', 'Apps live here') : null),
      link(`/storage/pools/${enc(p.name)}`, h('span.button.small', 'Details'))),
    reasons(p.health),
    h('div.st-space', meter(p.used, p.size), h('span.muted', poolSpace(p))),
    h('div.st-groups', p.groups.map((g) => h('div.st-group',
      h('span.st-group-kind', g.kind),
      h('span.st-chips', g.disks.map(diskChip))))),
    p.spares.length ? h('div.st-group', h('span.st-group-kind', p.spares.length === 1 ? 'Spare' : 'Spares'), h('span.st-chips', p.spares.map(diskChip))) : null,
    p.expanding !== null && p.expanding !== undefined ? h('p.notice', `A disk group is being widened: ${Math.round(p.expanding)}% done.`) : null,
    h('div.st-check',
      h('div', h('strong', 'Integrity check: '), checkText(p), h('br'), h('span.hint', scheduleText(p.schedule))),
      h('div.row', checkNow, h('button.small', { type: 'button', onclick: () => scheduleDialog(p, refresh) }, 'Schedule'))));
}

function bootCard(b) {
  return h('section.card.st-section',
    h('div.row', h('h2.st-title', 'Boot drive'), healthPill(b.health)),
    h('p.muted', 'TrueNAS itself lives here. It is separate from your pools and needs no care from you.'),
    reasons(b.health),
    h('div.st-space', meter(b.used, b.size), h('span.muted', `${bytes(b.used)} used of ${bytes(b.size)}`)),
    h('div.st-group', h('span.st-group-kind', b.groups.length === 1 && b.groups[0].type === 'STRIPE' ? 'Single disk' : (b.groups[0] || {}).kind || ''),
      h('span.st-chips', b.groups.flatMap((g) => g.disks).map(diskChip))),
    h('p.hint', checkText(b)));
}
