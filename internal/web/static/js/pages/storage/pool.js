// /storage/pools/<name>: one pool in detail, with repair, growth and the danger zone.
import { h, mount, get, post, del, link, toast, action, confirmDialog, followJob, go, pageHead, bytes } from '../../ui.js';
import {
  healthPill, reasons, tempText, layoutBar, layoutKey, parityOf, tone, size, capacity, checkFacts, scheduleText,
  diskLink, canFailText, poolLine, stateWord,
} from './common.js';
import { replaceDialog, growDialog, spareDialog, scheduleDialog } from './dialogs.js';

const enc = encodeURIComponent;

export async function renderPool(el, ctx, name) {
  const data = await get(`/api/storage/pools/${enc(name)}`);
  const p = data.pool;
  const refresh = () => renderPool(el, ctx, name);
  const failing = p.groups.flatMap((g) => g.disks).filter((m) => m.verdict.replace);

  const head = pageHead({
    title: p.name,
    back: { href: '/storage', label: 'Storage' },
    badges: [healthPill(p.health)],
    text: poolLine(p, true),
    actions: [
      h('button', { type: 'button', onclick: action(() => spareDialog(p, refresh)) }, 'Add a spare'),
      // A disk to replace is the one thing to do first; then adding space is a normal button.
      h('button' + (failing.length ? '' : '.primary'), { type: 'button', onclick: action(() => growDialog(p, refresh)) }, 'Add space')],
  });

  // Problems first, each with its fix.
  const problems = [
    ...failing.map((m) => h('div.notice.bad.st-notice',
      h('div.grow', h('strong', `Disk ${m.disk || '(missing)'} should be replaced.`), m.verdict.reasons.length ? h('p', m.verdict.reasons[0]) : null),
      h('button.primary', { type: 'button', onclick: action(() => replaceDialog(p, m, refresh)) }, 'Replace it'))),
    p.health.level !== 'good' && !failing.length ? reasons(p.health) : null,
  ];

  const space = h('section.st-sec',
    h('h2', 'Space'),
    h('div.card.st-panel',
      h('div.st-block',
        capacity(p.used, p.free, p.size),
        // The head already says how many disks can fail; repeat it here only as a warning.
        p.can_lose ? null : h('p.st-note.warn', 'No more disks can fail. Keep a backup of anything important.'),
        p.expanding !== null && p.expanding !== undefined
          ? h('p.st-note', `A disk group is being widened, ${Math.round(p.expanding)}% done. The extra space shows up when it finishes.`) : null)));

  const prot = p.groups.some((g) => parityOf(g.type, g.disks.length) > 0);
  const groups = h('section.st-sec',
    h('h2', 'Disk groups'),
    h('p.st-sec-text', 'A pool is made of one or more disk groups. Each group protects itself: if a group loses more disks than it can, the whole pool is lost.'),
    h('div.card.st-panel',
      p.groups.map((g) => h('div.st-block',
        h('div.st-block-head',
          h('h3', g.kind),
          g.status !== 'ONLINE' ? healthPill({ level: 'attention', title: stateWord(g.status) }) : null,
          // The group's name already says how many disks can fail; say it again only when that has changed.
          g.status === 'ONLINE' && g.can_fail !== parityOf(g.type, g.disks.length) ? h('span.st-note.warn', `${canFailText(g.can_fail)} now`) : null,
          g.type !== 'STRIPE' || g.disks.length > 1 ? h('span.st-block-strip.w', layoutBar(g.type, g.disks.length)) : null),
        memberTable(p, g.disks, refresh))),
      p.spares.length ? h('div.st-block',
        h('div.st-block-head', h('h3', p.spares.length === 1 ? 'Spare' : 'Spares')),
        h('p.st-note', 'A spare takes over automatically when a disk fails.'),
        memberTable(p, p.spares, refresh, true)) : null,
      prot ? h('div.st-block.st-block-key.w', layoutKey({ prot })) : null));

  const running = p.scan && p.scan.running;
  const check = h('section.st-sec',
    h('h2', 'Integrity check'),
    h('p.st-sec-text', `An integrity check reads every file and repairs any damage it finds. ${scheduleText(p.schedule)}`),
    h('div.card.st-panel',
      h('div.st-block.st-check-row',
        checkFacts(p),
        h('div.st-check-actions',
          running && p.scan.kind === 'check'
            ? h('button', { type: 'button', onclick: action(async () => { await post(`/api/storage/pools/${enc(p.name)}/scrub`, { action: 'stop' }); toast('Check stopped.'); refresh(); }) }, 'Stop the check')
            : h('button', { type: 'button', disabled: running, onclick: action(async () => {
              await post(`/api/storage/pools/${enc(p.name)}/scrub`, { action: 'start' });
              toast('Integrity check started. It can take a few hours; the pool stays usable.');
              refresh();
            }) }, 'Check now'),
          h('button.ghost', { type: 'button', onclick: () => scheduleDialog(p, refresh) }, 'Change schedule')))));

  const tech = h('section.st-sec',
    h('details.st-tech',
      h('summary', 'Technical details'),
      h('p.st-sec-text', 'What ZFS itself reports, for when you ask someone for help.'),
      h('div.card.st-panel', h('dl.st-facts',
        h('dt', 'ZFS status'), h('dd', h('code', p.status + (p.detail ? ` (${p.detail})` : ''))),
        h('dt', 'Layout'), h('dd.st-codes', p.groups.map((g) => h('code', `${g.role} ${g.type} (${g.name})`))),
        h('dt', 'Disks'), h('dd', String(p.disk_count))))));

  const dangerRow = (title, text, btn) => h('li.st-row', h('div.st-row-main', h('strong', title), h('span.st-row-text', text)), btn);
  const danger = h('section.st-sec.st-danger',
    h('h2', 'Danger zone'),
    h('div.card.st-panel', h('ul.list.st-rows',
      dangerRow('Disconnect this pool',
        'Stops using the pool but keeps every file on its disks, for example to move them to another NAS. You can bring it back later with "Bring back a pool". Shared folders and apps on it stop working until then.',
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
        }) }, 'Delete pool')))));

  mount(el, head, h('div.st-page', problems, space, groups, check, tech, danger));
}

// The disks of one group as a table: name, size, model, temperature, errors, health, action.
// On phones the middle columns fold into one line under the name.
function memberTable(pool, members, refresh, spares = false) {
  const rows = members.map((m) => {
    const errs = m.read_errors + m.write_errors + m.checksum_errors;
    const errText = errs ? `${errs} error${errs === 1 ? '' : 's'}` : 'No errors';
    const btn = spares
      ? h('button.small.ghost', { type: 'button', onclick: action(async () => {
        const ok = await confirmDialog({ title: `Stop using ${m.disk} as a spare?`, text: 'The disk becomes free again. Nothing is erased from the pool.', confirm: 'Remove spare' });
        if (!ok) return;
        await followJob(await del(`/api/storage/pools/${enc(pool.name)}/spares/${enc(m.disk || m.label)}`), 'Removing the spare…');
        refresh();
      }) }, 'Remove')
      : h('button.small' + (m.verdict.replace ? '.primary' : '.ghost'), { type: 'button', onclick: action(() => replaceDialog(pool, m, refresh)) }, 'Replace');
    const t = tone(m.verdict);
    return h('tr',
      h('td.st-name',
        m.disk ? h('strong', diskLink(m.disk)) : h('strong.st-missing', 'Missing disk'),
        h('span.st-row-sub.n', [m.size ? bytes(m.size) : null, m.temp ? `${Math.round(m.temp)} °C` : null, errs ? errText : null].filter(Boolean).join(', ')),
        m.verdict.reasons.length ? h('span.st-why.' + t, m.verdict.reasons[0]) : null),
      h('td.w.st-num', m.size ? size(m.size) : '–'),
      h('td.w', { title: m.model || null }, m.model || '–'),
      h('td.w', tempText(m.temp, m.type)),
      h('td.w' + (errs ? '.st-warn-text' : '.muted'), { title: `${m.read_errors} read, ${m.write_errors} write, ${m.checksum_errors} damaged blocks` }, errText),
      h('td', healthPill(m.verdict)),
      h('td.st-act', btn));
  });
  return h('table.table.st-table.st-members',
    h('thead', h('tr', h('th', 'Disk'), h('th.w', 'Size'), h('th.w', 'Model'), h('th.w', 'Temperature'), h('th.w', 'Errors'), h('th', 'Health'), h('th', h('span.sr-only', 'Action')))),
    h('tbody', rows));
}
