// /storage/pools/<name>: one pool in detail, with repair, growth and the danger zone.
import {
  h, mount, get, post, del, toast, action, confirmDialog, followJob, go, pageHead, bytes, card, kvList, stat, notice, badge, icon,
} from '../../ui.js';
import {
  healthPill, reasons, tempText, layoutBar, layoutKey, parityOf, tone, size, capacity, checkFacts,
  diskLink, canFailText, poolLine, stateWord, addUp, dayNames,
} from './common.js';
import { replaceDialog, growDialog, spareDialog, scheduleDialog } from './dialogs.js';
import { encryptionFor } from './encryption.js';

const enc = encodeURIComponent;

export async function renderPool(el, ctx, name) {
  const refresh = () => renderPool(el, ctx, name);
  const [data, crypt] = await Promise.all([get(`/api/storage/pools/${enc(name)}`), encryptionFor(name, refresh)]);
  const p = data.pool;
  const failing = p.groups.flatMap((g) => g.disks).filter((m) => m.verdict.replace);

  const head = pageHead({
    title: p.name,
    back: { href: '/storage', label: 'Storage' },
    badges: [healthPill(p.health)],
    text: poolLine(p, true),
    actions: [
      h('button', { type: 'button', onclick: action(() => spareDialog(p, refresh)) }, 'Add a spare'),
      // A disk to replace is the one thing to do first; then adding space is a normal button.
      // While the pool is locked, Unlock in the notice is the primary action.
      h('button' + (failing.length || crypt.notice ? '' : '.primary'), { type: 'button', onclick: action(() => growDialog(p, refresh)) }, 'Add space')],
  });

  // Problems first, each with its fix.
  const problems = [
    crypt.notice,
    ...failing.map((m) => notice('bad',
      [h('strong', `Disk ${m.disk || '(missing)'} should be replaced.`), m.verdict.reasons.length ? h('p', m.verdict.reasons[0]) : null],
      h('button.primary', { type: 'button', onclick: action(() => replaceDialog(p, m, refresh)) }, 'Replace it'))),
    p.health.level !== 'good' && !failing.length ? reasons(p.health) : null,
    data.upgrade && data.upgrade.available ? upgradeNotice(p, refresh) : null,
  ].filter(Boolean);

  const free = addUp([p.used, p.free], p.size)[1];
  const space = card({ title: 'Space', sub: `${bytes(p.size)} in total`, cls: 'st-space' },
    stat({ label: 'Free space', value: bytes(free).replace(/ \S+$/, ''), unit: `${bytes(free).split(' ').pop()} free` }),
    capacity(p.used, p.free, p.size),
    p.expanding !== null && p.expanding !== undefined
      ? h('p.st-note', `A disk group is being widened, ${Math.round(p.expanding)}% done. The extra space shows up when it finishes.`) : null,
    kvList([
      ['Layout', layoutWords(p)],
      ['Protection', p.can_lose ? canFailText(p.can_lose) : h('span.st-warn-text', 'No more disks can fail. Keep a backup of anything important.')],
    ]));

  const running = p.scan && p.scan.running;
  const check = card({
    title: 'Integrity check', cls: 'st-check',
    sub: 'Reads every file and repairs any damage it finds.',
    foot: [
      h('button.sm.ghost', { type: 'button', onclick: () => scheduleDialog(p, refresh) }, 'Change schedule'),
      running && p.scan.kind === 'check'
        ? h('button.sm', { type: 'button', onclick: action(async () => { await post(`/api/storage/pools/${enc(p.name)}/scrub`, { action: 'stop' }); toast('Check stopped.'); refresh(); }) }, 'Stop the check')
        : h('button.sm', { type: 'button', disabled: running, onclick: action(async () => {
          await post(`/api/storage/pools/${enc(p.name)}/scrub`, { action: 'start' });
          toast('Integrity check started. It can take a few hours; the pool stays usable.');
          refresh();
        }) }, 'Check now')],
  }, checkFacts(p, scheduleShort(p.schedule)));

  const prot = p.groups.some((g) => parityOf(g.type, g.disks.length) > 0);
  const groupHead = (title, extra) => h('tr.st-group-row', h('th', { colspan: '7', scope: 'rowgroup' }, h('span.st-group-head', h('span.st-group-name', title), extra)));
  const bodies = p.groups.map((g) => h('tbody',
    groupHead(g.kind, [
      g.status !== 'ONLINE' ? healthPill({ level: 'attention', title: stateWord(g.status) }) : null,
      // The group's name already says how many disks can fail; say it again only when that has changed.
      g.status === 'ONLINE' && g.can_fail !== parityOf(g.type, g.disks.length) ? badge('warn', `${canFailText(g.can_fail)} now`) : null,
      g.type !== 'STRIPE' || g.disks.length > 1 ? h('span.st-group-strip.w', layoutBar(g.type, g.disks.length)) : null]),
    memberRows(p, g.disks, refresh)));
  if (p.spares.length) {
    bodies.push(h('tbody',
      groupHead(p.spares.length === 1 ? 'Spare' : 'Spares', h('span.st-group-note', 'Takes over automatically when a disk fails')),
      memberRows(p, p.spares, refresh, true)));
  }
  const groups = card({
    title: 'Disk groups', cls: 'st-groups-card',
    sub: 'Each group protects itself. If a group loses more disks than it can, the whole pool is lost.',
    foot: prot ? h('span.grow', layoutKey({ prot, spare: p.spares.length > 0 })) : null,
  }, h('div.table-wrap', h('table.table.st-members',
    h('thead', h('tr', h('th', 'Disk'), h('th.w.num', 'Size'), h('th.w', 'Model'), h('th.w.num', 'Temperature'), h('th.w.num', 'Errors'), h('th', 'Health'), h('th', h('span.sr-only', 'Action')))),
    bodies)));

  const tech = card({ title: 'Technical details', sub: 'What ZFS itself reports, for when you ask someone for help.', cls: 'st-tech' },
    kvList([
      ['ZFS status', h('span', h('code', p.status + (p.detail ? ` (${p.detail})` : '')))],
      ['Layout', h('span.st-codes', p.groups.map((g) => h('code', `${g.role} ${g.type} (${g.name})`)))],
      ['Disks', String(p.disk_count)],
      ['Encryption', crypt.encrypted ? 'On (AES-256-GCM)' : 'Off'],
      ['ZFS features', data.upgrade && data.upgrade.available ? 'Newer features available' : 'Up to date'],
    ]));

  const dangerRow = (title, text, btn) => h('li.st-danger-row',
    h('span.list-text', h('span.list-title', title), h('span.list-sub.wrap', text)), h('span.list-side', btn));
  const danger = card({ title: 'Danger zone', cls: 'danger-zone' }, h('ul.list',
    dangerRow('Disconnect this pool',
      'Stops using the pool but keeps every file on its disks, for example to move them to another NAS. Bring it back later with "Bring back a pool" on the Storage page. Shared folders and apps on it stop working until then.',
      h('button', { type: 'button', onclick: action(async () => {
        const ok = await confirmDialog({ title: `Disconnect ${p.name}?`, text: 'The files stay on the disks, but nothing can use them until you bring the pool back.', confirm: 'Disconnect', typeToConfirm: p.name });
        if (!ok) return;
        await followJob(await post(`/api/storage/pools/${enc(p.name)}/export`, { destroy: false, confirm: p.name }), 'Disconnecting…');
        toast(`${p.name} is disconnected.`);
        go('/storage');
      }) }, 'Disconnect')),
    dangerRow('Delete this pool',
      ['Erases every file on it (', size(p.used), ') and frees its disks. Shared folders that use it are removed too. This cannot be undone.'],
      h('button.danger', { type: 'button', onclick: action(async () => {
        const ok = await confirmDialog({ title: `Delete ${p.name} and all its files?`, text: 'Every file, shared folder, app and backup stored in this pool will be gone for good.', confirm: 'Delete pool', danger: true, typeToConfirm: p.name });
        if (!ok) return;
        await followJob(await post(`/api/storage/pools/${enc(p.name)}/export`, { destroy: true, confirm: p.name }), 'Deleting the pool…');
        toast(`${p.name} was deleted.`);
        go('/storage');
      }) }, 'Delete pool'))));

  mount(el, head, h('div.st-page', problems, h('div.grid.stretch', space, check), groups, crypt.card, tech, danger));
}

// After a TrueNAS update ZFS can offer features the pool does not use yet.
// Turning them on cannot be undone, so the pool name is typed to confirm.
function upgradeNotice(p, refresh) {
  return notice('info',
    [h('strong', 'This pool can use newer storage features.'),
      h('p', 'The last TrueNAS update brought ZFS features this pool does not use yet. Nothing is wrong, and your files are fine either way.')],
    h('button.sm', { type: 'button', onclick: action(async () => {
      const ok = await confirmDialog({
        title: `Upgrade ${p.name}?`,
        text: 'Turns on every new feature. Your files stay where they are and the pool keeps working while it happens. This is one-way: afterwards, older TrueNAS versions can no longer open this pool, so going back to an older version from Settings, Updates will not be able to use it.',
        confirm: 'Upgrade pool', typeToConfirm: p.name,
      });
      if (!ok) return;
      await post(`/api/storage/pools/${enc(p.name)}/upgrade`, { confirm: p.name });
      toast(`${p.name} now uses every feature of this TrueNAS version.`);
      refresh();
    }) }, 'Upgrade pool'));
}

// "RAIDZ1 with 4 disks, plus 1 spare" for the Space card.
function layoutWords(p) {
  const kinds = [...new Set(p.groups.map((g) => g.type === 'STRIPE' ? 'Single disks' : g.type === 'MIRROR' ? 'Mirror' : g.type))];
  const groups = p.groups.length > 1 ? ` in ${p.groups.length} groups` : '';
  const spares = p.spares.length ? `, plus ${p.spares.length} spare${p.spares.length === 1 ? '' : 's'}` : '';
  return `${kinds.join(' and ')} with ${p.disk_count} disk${p.disk_count === 1 ? '' : 's'}${groups}${spares}`;
}

// The automatic check's schedule in a few words: "Sundays at 00:00, every 35 days".
function scheduleShort(s) {
  if (!s) return 'Not set up';
  if (!s.enabled) return 'Turned off';
  const day = dayNames[s.day] || `day ${s.day}`;
  const at = `${String(s.hour || '00').padStart(2, '0')}:${String(s.minute || '00').padStart(2, '0')}`;
  return `${day === 'every day' ? 'Any day' : day} at ${at}, when the last check is over ${s.every_days} days old`;
}

// The disks of one group as table rows: name, size, model, temperature, errors, health, action.
// On phones the middle columns fold into one line under the name.
function memberRows(pool, members, refresh, spares = false) {
  return members.map((m) => {
    const errs = m.read_errors + m.write_errors + m.checksum_errors;
    const errText = errs ? `${errs} error${errs === 1 ? '' : 's'}` : 'None';
    const btn = spares
      ? h('button.sm.ghost', { type: 'button', onclick: action(async () => {
        const ok = await confirmDialog({ title: `Stop using ${m.disk} as a spare?`, text: 'The disk becomes free again. Nothing is erased from the pool.', confirm: 'Remove spare' });
        if (!ok) return;
        await followJob(await del(`/api/storage/pools/${enc(pool.name)}/spares/${enc(m.disk || m.label)}`), 'Removing the spare…');
        refresh();
      }) }, 'Remove')
      : h('button.sm' + (m.verdict.replace ? '.primary' : '.ghost'), { type: 'button', onclick: action(() => replaceDialog(pool, m, refresh)) }, 'Replace');
    const t = tone(m.verdict);
    return h('tr',
      h('td',
        h('div.cell-media',
          h('span.list-media', icon('hard-drive')),
          h('span.st-cell-text',
            m.disk ? h('span.st-cell-title', diskLink(m.disk)) : h('span.st-cell-title.st-missing', 'Missing disk'),
            h('span.st-cell-sub.n', [m.size ? bytes(m.size) : null, m.temp ? `${Math.round(m.temp)} °C` : null, errs ? `${errs} error${errs === 1 ? '' : 's'}` : null].filter(Boolean).join(', ')),
            (t === 'warn' || t === 'bad') && m.verdict.reasons.length ? h('span.st-why.' + t, m.verdict.reasons[0]) : null))),
      h('td.w.num', m.size ? size(m.size) : '–'),
      h('td.w.st-model', { title: m.model || null }, m.model || '–'),
      h('td.w.num', tempText(m.temp, m.type)),
      h('td.w.num' + (errs ? '.st-warn-text' : '.muted'), { title: `${m.read_errors} read, ${m.write_errors} write, ${m.checksum_errors} damaged blocks` }, errText),
      h('td', healthPill(m.verdict)),
      h('td.st-act', btn));
  });
}
