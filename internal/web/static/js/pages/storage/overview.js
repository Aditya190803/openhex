// /storage: every pool as a big tile, every drive as a small one, then what
// takes the space. A pool opens in a panel at the side with what you can do;
// "Everything about it" there leads to its full page.
import {
  h, mount, get, post, empty, link, toast, action, pageHead, bytes, card, list, listRow, iconButton, openMenu, sectionHead, modal, icon, stat,
} from '../../ui.js';
import {
  healthPill, reasons, diskLabel, temp, tempTone, tone, capacity, addUp, checkLine, nextCheckText,
} from './common.js';
import { importDialog, scheduleDialog, growDialog } from './dialogs.js';
import { boxArt, driveArt, folderArt, ring } from '../../shell/objects.js';
import { folderPath } from '../shares/common.js';
import { encryptionRoots, lockedNotice } from './encryption.js';

const enc = encodeURIComponent;
const plural = (n, one, many) => `${n} ${n === 1 ? one : many}`;

export async function renderOverview(el, ctx) {
  const [pools, disks, boot, shares] = await Promise.all([
    get('/api/storage/pools'), get('/api/storage/disks'), get('/api/storage/boot').catch(() => null), get('/api/shares').catch(() => null)]);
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
      pools.length ? more : null,
      // One way to make a pool: here when there are pools, in the empty state when there are none.
      pools.length && unused.length ? link('/setup', h('span.button.primary', icon('plus'), 'New pool')) : null],
  });

  const body = locked.map((r) => lockedNotice(r, refresh));
  if (!pools.length) {
    body.push(card({ cls: 'st-empty' }, empty({ icon: 'database', title: 'No storage pool yet' },
      unused.length ? `You have ${plural(unused.length, 'free disk', 'free disks')}. A pool joins disks together so you can keep files, apps and backups on them.`
        : 'Connect one or more disks to your NAS, then set up a pool.',
      unused.length ? link('/setup', h('span.button.primary', 'Set up storage')) : null,
      h('button', { type: 'button', onclick: action(() => importDialog(refresh)) }, 'Bring back a pool'))));
  }
  if (pools.length) body.push(h('div.st-pools', pools.map((p) => poolTile(p, refresh))));
  if (disks.length) body.push(drivesPart(disks, boot));
  const folders = ((shares && shares.shares) || []).filter((s) => s.used).sort((a, b) => b.used - a.used).slice(0, 8);
  if (folders.length) {
    body.push(h('section.st-part', { 'aria-label': 'What takes the space' }, sectionHead('What takes the space', link('/shares', 'All folders')),
      h('div.st-folders', folders.map((f) => {
        const a = link(folderPath(f.name), folderArt(44, { locked: f.locked }), h('span', h('strong', f.name), h('span', bytes(f.used))));
        a.className = 'tile st-folder';
        return a;
      }))));
  }
  if (boot) body.push(bootPart(boot));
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

// What TrueNAS itself starts from: one quiet line at the end of the page.
function bootPart(b) {
  const names = b.groups.flatMap((g) => g.disks).map((m) => m.disk).filter(Boolean);
  const t = tone(b.health);
  return card({ cls: 'st-boot', label: 'Boot drive' }, list([listRow({
    media: driveArt(34, t === 'ok' ? 'ok' : 'hot'), title: ['Boot drive', names.length ? ` (${names.join(', ')})` : ''],
    sub: `TrueNAS itself lives here, and it needs no care from you. ${bytes(b.used)} used of ${bytes(b.size)}.`,
    side: healthPill(b.health), href: names.length === 1 ? `/storage/disks/${enc(names[0])}` : null })]),
  t !== 'ok' ? reasons(b.health) : null);
}

// A pool as one big tile: the box, its name, how much room is left. The whole
// tile opens the panel.
function poolTile(p, refresh) {
  const free = addUp([p.used, p.free], p.size)[1];
  const t = tone(p.health);
  const running = p.scan && p.scan.running;
  return h('button.tile.st-tile', { type: 'button', 'aria-haspopup': 'dialog', 'aria-label': `Pool ${p.name}`, onclick: () => poolPanel(p, refresh) },
    boxArt(88, p.disk_count, t === 'bad' ? 'bad' : 'ok'),
    h('span.st-tile-text',
      h('span.st-tile-name', h('strong', p.name), t === 'ok' ? null : healthPill(p.health)),
      h('span', `${bytes(free)} free of ${bytes(p.size)}. ${p.can_lose ? `If ${p.can_lose === 1 ? '1 disk fails' : `${p.can_lose} disks fail`}, nothing is lost.` : 'If a disk fails, its files are lost.'}`),
      t !== 'ok' && p.health.reasons && p.health.reasons.length ? h('span.st-tile-why.' + t, p.health.reasons[0]) : null,
      running ? h('span', checkLine(p)) : null),
    ring((p.used / p.size) * 100, { size: 92, label: `${bytes(p.used)} used` }));
}

// The panel: room, protection, what the pool is made of, and the few things
// people do with a pool.
export function poolPanel(p, refresh) {
  const path = `/storage/pools/${enc(p.name)}`;
  const free = addUp([p.used, p.free], p.size)[1];
  const t = tone(p.health);
  const act = (ic, label, fn) => h('button.st-panel-act', { type: 'button', onclick: fn }, icon(ic), h('span', label));
  const next = p.schedule && p.schedule.enabled ? nextCheckText(p).replace(/\.$/, '') : '';
  let d = null;
  const then = (fn) => action(async () => { d.close(); await fn(); });
  const all = link(path, h('span.button', 'Everything about it'));
  all.addEventListener('click', () => d.close());
  d = modal({ side: true, title: p.name, media: boxArt(52, p.disk_count, t === 'bad' ? 'bad' : 'ok'), sub: `${bytes(p.used)} used of ${bytes(p.size)}.${p.apps_pool ? ' Apps live here.' : ''}`,
    body: h('div.st-panel',
      t !== 'ok' ? reasons(p.health) : null,
      h('div.st-panel-pair',
        h('div.tile', stat({ label: 'Room left', value: bytes(free), sub: `${plural(p.disk_count, 'disk', 'disks')}` })),
        h('div.tile', stat({ label: 'Protection', value: p.can_lose ? (p.can_lose === 1 ? '1 disk' : `${p.can_lose} disks`) : 'None', sub: p.can_lose ? 'can fail and nothing is lost' : 'Keep a backup of anything important' }))),
      h('div.tile.st-panel-box', capacity(p.used, p.free, p.size),
        p.expanding !== null && p.expanding !== undefined ? h('p.st-note', `It is being made bigger, ${Math.round(p.expanding)}% done.`) : null),
      h('div.tile.st-panel-box',
        h('h3', p.disk_count === 1 ? 'Its disk' : `Its ${p.disk_count} disks`),
        h('ul.st-panel-disks', [...p.groups.flatMap((g) => g.disks), ...p.spares.map((m) => ({ ...m, spare: true }))].map((m) => diskRow(m, () => d.close())))),
      h('p.st-panel-note', [checkLine(p), next ? ` The next check is ${next}.` : ''].join('')),
      h('div.st-panel-acts',
        act('shield-check', 'Check for errors', then(async () => {
          await post(`/api/storage/pools/${enc(p.name)}/scrub`, { action: 'start' });
          toast(`Checking ${p.name} for errors. It can take a few hours.`);
          refresh();
        })),
        act('plus', 'Add space', then(() => growDialog(p, refresh))),
        act('clock', 'Check schedule', then(() => scheduleDialog(p, refresh)))),
      h('div.st-panel-all', all)) });
  if (p.scan && p.scan.running) d.el.querySelector('.st-panel-act').disabled = true;
  return d;
}

// One disk of the pool, in the panel. A row leads to the disk's page.
function diskRow(m, leave) {
  if (!m.disk) return h('li', h('span.st-panel-disk', driveArt(32, 'bad'), h('span', h('strong', 'Missing disk'), 'Replace it soon')));
  const v = tone(m.verdict);
  const heat = tempTone(m.temp, m.type);
  const a = link(`/storage/disks/${enc(m.disk)}`, driveArt(32, v === 'bad' ? 'bad' : v === 'warn' ? 'hot' : 'ok'),
    h('span', h('strong', m.disk), [bytes(m.size), m.spare ? 'spare' : null, m.verdict && m.verdict.title.toLowerCase()].filter(Boolean).join(', ')),
    m.temp ? h('span.st-drive-temp.' + heat, temp(m.temp)) : null, icon('chevron-right'));
  a.className = 'st-panel-disk';
  a.addEventListener('click', leave);
  return h('li', a);
}

// Every drive as a small tile: its picture, its name and how warm it is.
const DRIVES_SHOWN = 21;
function drivesPart(disks, boot) {
  const bootNames = new Set(((boot && boot.groups) || []).flatMap((g) => g.disks).map((m) => m.disk).filter(Boolean));
  const rank = (d) => (tone(d.verdict) === 'bad' ? 0 : tone(d.verdict) === 'warn' ? 1 : 2);
  const many = disks.length > DRIVES_SHOWN;
  const shown = (many ? disks.slice().sort((a, b) => rank(a) - rank(b)) : disks).slice(0, DRIVES_SHOWN);
  return h('section.st-part', { 'aria-label': 'Disks' }, sectionHead('Disks', link('/storage/disks', many ? `All ${disks.length} disks` : 'All disks')),
    h('div.st-drives', shown.map((d) => {
      const v = tone(d.verdict);
      const isBoot = d.boot || bootNames.has(d.name);
      const heat = tempTone(d.temp, d.type);
      const where = isBoot ? 'starts the NAS' : d.pool ? `in ${d.pool}` : 'not in use';
      const a = link(`/storage/disks/${enc(d.name)}`,
        driveArt(60, v === 'bad' && heat !== 'bad' ? 'bad' : v === 'warn' || v === 'bad' ? 'hot' : d.pool || isBoot ? 'ok' : 'free'),
        h('strong', d.name), d.temp ? h('span.st-drive-temp.' + heat, temp(d.temp)) : h('span', bytes(d.size)), h('span', where));
      a.className = 'tile st-drive';
      a.title = [diskLabel(d), d.model, d.verdict && d.verdict.title].filter(Boolean).join(', ');
      return a;
    })));
}
