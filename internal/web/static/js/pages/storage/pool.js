// /storage/pools/<name>: one pool in detail, with repair, growth and the danger zone.
import { h, mount, get, post, del, meter, link, toast, action, confirmDialog, followJob, go, bytes, icon } from '../../ui.js';
import {
  healthPill, reasons, checkText, checkTone, scheduleText, tempTag, diskIcon, ring, layoutBar, layoutKey, parityOf, canFailText, tone, backLink,
  size, spaceSum,
} from './common.js';
import { replaceDialog, growDialog, spareDialog, scheduleDialog } from './dialogs.js';

const enc = encodeURIComponent;

export async function renderPool(el, ctx, name) {
  const data = await get(`/api/storage/pools/${enc(name)}`);
  const p = data.pool;
  const refresh = () => renderPool(el, ctx, name);
  const failing = p.groups.flatMap((g) => g.disks).filter((m) => m.verdict.replace);
  const ht = tone(p.health);
  const layoutLine = [
    p.groups.map((g) => g.type === 'STRIPE' ? 'No protection' : g.type).filter((v, i, a) => a.indexOf(v) === i).join(' + '),
    `${p.disk_count} disk${p.disk_count === 1 ? '' : 's'}`,
    `${bytes(p.size)} in total`,
  ].join(' · ');

  const head = h('div',
    backLink('/storage', 'Storage'),
    h('div.page-head.st-head',
      h('div.st-head-main',
        h('span.tone-tile.big' + (ht === 'warn' || ht === 'bad' ? '.' + ht : ''), icon('database')),
        h('div',
          h('div.st-head-title', h('h1', p.name), healthPill(p.health), p.apps_pool ? h('span.pill.info', 'Apps live here') : null),
          h('p.muted', layoutLine))),
      h('div.actions',
        h('button', { type: 'button', onclick: action(() => spareDialog(p, refresh)) }, icon('life-buoy'), 'Add a spare'),
        h('button.primary', { type: 'button', onclick: action(() => growDialog(p, refresh)) }, icon('plus'), 'Add space'))));

  const health = h('section.card.st-section.st-overview',
    h('div.card-head', h('div.card-title', h('span.tone-tile' + (ht === 'muted' ? '' : '.' + ht), icon(ht === 'ok' ? 'shield-check' : 'shield-alert')), h('h2', 'Health and space'))),
    failing.map((m) => h('div.st-alert',
      h('span.tone-tile.bad', icon('circle-alert')),
      h('span.grow', h('strong', `Disk ${m.disk || '(missing)'} should be replaced.`), m.verdict.reasons.length ? h('span.st-alert-sub', m.verdict.reasons[0]) : null),
      h('button.primary', { type: 'button', onclick: action(() => replaceDialog(p, m, refresh)) }, icon('refresh-cw'), 'Replace it'))),
    h('div.st-overview-body',
      ring(p.used, p.size, 'lg'),
      h('div.st-overview-side',
        spaceSum(p.used, p.free, p.size),
        h('div.st-overview-notes',
        h('div.st-protect.' + (p.can_lose ? 'ok' : 'warn'),
          icon(p.can_lose ? 'shield-check' : 'shield-alert'),
          h('span', h('strong', `${p.can_lose}`), p.can_lose === 1 ? ' more disk can fail without losing anything.' : ' more disks can fail without losing anything.',
            p.can_lose === 0 ? ' Keep a backup of anything important.' : '')),
        p.health.reasons.length ? reasons(p.health) : h('p.st-fine', icon('circle-check'), 'Everything looks fine.')))),
    p.expanding !== null && p.expanding !== undefined ? h('div.notice', icon('refresh-cw'), h('p', `A disk group is being widened: ${Math.round(p.expanding)}% done. The extra space shows up when it finishes.`)) : null);

  const groups = h('section.card.st-section',
    h('div.card-head', h('div.card-title', h('span.tone-tile', icon('layers')), h('h2', 'Disk groups'), h('span.count-badge', String(p.groups.length)))),
    h('p.st-lead', 'A pool is made of one or more disk groups. Each group protects itself: if a group loses more disks than it can, the whole pool is lost.'),
    p.groups.map((g) => h('div.st-detail-group',
      h('div.st-group-head',
        h('div', h('strong', g.kind), h('div.st-group-sub', g.name)),
        // The group's name already says how many disks can fail; a pill only when that has changed.
        g.status !== 'ONLINE' || g.can_fail !== parityOf(g.type, g.disks.length) ? h('div.st-group-side',
          g.status !== 'ONLINE' ? h('span.pill.warn', g.status) : null,
          h('span.pill.' + (g.can_fail ? 'ok' : 'warn'), canFailText(g.can_fail))) : null),
      g.type !== 'STRIPE' || g.disks.length > 1 ? h('div.st-group-bar', layoutBar(g.type, g.disks.length),
        layoutKey({ prot: parityOf(g.type, g.disks.length) > 0 })) : null,
      memberRows(p, g.disks, refresh))),
    p.spares.length ? h('div.st-detail-group',
      h('div.st-group-head', h('div', h('strong', 'Spares'), h('div.st-group-sub', 'A spare takes over automatically when a disk fails.'))),
      memberRows(p, p.spares, refresh, true)) : null);

  const running = p.scan && p.scan.running;
  const ct = checkTone(p);
  const check = h('section.card.st-section.st-checkcard',
    h('div.card-head', h('div.card-title', h('span.tone-tile' + (ct === 'ok' || ct === 'warn' ? '.' + ct : ''), icon('scan')), h('h2', 'Integrity check'))),
    h('p.st-check-big', checkText(p)),
    running ? meter(p.scan.percent || 0, 100) : null,
    h('p.hint.st-iconline', icon('calendar-clock'), scheduleText(p.schedule)),
    h('div.st-card-actions',
      running && p.scan.kind === 'check'
        ? h('button', { type: 'button', onclick: action(async () => { await post(`/api/storage/pools/${enc(p.name)}/scrub`, { action: 'stop' }); toast('Check stopped.'); refresh(); }) }, icon('square'), 'Stop the check')
        : h('button', { type: 'button', disabled: running, onclick: action(async () => {
          await post(`/api/storage/pools/${enc(p.name)}/scrub`, { action: 'start' });
          toast('Integrity check started. It can take a few hours; the pool stays usable.');
          refresh();
        }) }, icon('scan'), 'Check now'),
      h('button.ghost', { type: 'button', onclick: () => scheduleDialog(p, refresh) }, icon('calendar-clock'), 'Change schedule')));

  const tech = h('section.card.st-section.st-techcard',
    h('div.card-head', h('div.card-title', h('span.tone-tile', icon('terminal')), h('h2', 'Technical details'))),
    h('p.st-lead', 'What ZFS itself reports, for when you ask someone for help.'),
    h('dl.kv.st-kv.st-tech',
      h('dt', 'ZFS status'), h('dd', h('code', p.status + (p.detail ? ` (${p.detail})` : ''))),
      h('dt', 'Layout'), h('dd', p.groups.map((g) => h('code', `${g.role} ${g.type} (${g.name})`))),
      h('dt', 'Disks'), h('dd', String(p.disk_count))));

  const danger = h('section.card.danger-zone.st-danger',
    h('h2', 'Danger zone'),
    h('div.st-danger-row',
      h('span.tone-tile.warn', icon('unplug')),
      h('div', h('strong', 'Disconnect this pool'),
        h('p.muted', 'Stops using the pool but keeps every file on its disks, for example to move them to another NAS. You can bring it back later with "Bring back a pool". Shared folders and apps on it stop working until then.')),
      h('button', { type: 'button', onclick: action(async () => {
        const ok = await confirmDialog({ title: `Disconnect ${p.name}?`, text: 'The files stay on the disks, but nothing can use them until you bring the pool back.', confirm: 'Disconnect', typeToConfirm: p.name });
        if (!ok) return;
        await followJob(await post(`/api/storage/pools/${enc(p.name)}/export`, { destroy: false, confirm: p.name }), 'Disconnecting…');
        toast(`${p.name} is disconnected.`);
        go('/storage');
      }) }, icon('unplug'), 'Disconnect')),
    h('div.st-danger-row',
      h('span.tone-tile.bad', icon('trash-2')),
      h('div', h('strong', 'Delete this pool'),
        h('p.muted', 'Erases every file on it (', size(p.used), ') and frees its disks. Shared folders that use it are removed too. This cannot be undone.')),
      h('button.danger', { type: 'button', onclick: action(async () => {
        const ok = await confirmDialog({ title: `Delete ${p.name} and all its files?`, text: 'Every file, shared folder, app and backup stored in this pool will be gone for good.', confirm: 'Delete forever', danger: true, typeToConfirm: p.name });
        if (!ok) return;
        await followJob(await post(`/api/storage/pools/${enc(p.name)}/export`, { destroy: true, confirm: p.name }), 'Deleting the pool…');
        toast(`${p.name} was deleted.`);
        go('/storage');
      }) }, icon('trash-2'), 'Delete pool')));

  mount(el, head, h('div.st-page', health, groups, h('div.st-pair', check, tech), danger));
}

// One rich row per disk: icon, name and model, size, temperature, errors, health, action.
function memberRows(pool, members, refresh, spares = false) {
  return h('ul.st-members', members.map((m) => {
    const errs = m.read_errors + m.write_errors + m.checksum_errors;
    const btn = spares
      ? h('button.small.ghost', { type: 'button', onclick: action(async () => {
        const ok = await confirmDialog({ title: `Stop using ${m.disk} as a spare?`, text: 'The disk becomes free again. Nothing is erased from the pool.', confirm: 'Remove spare' });
        if (!ok) return;
        await followJob(await del(`/api/storage/pools/${enc(pool.name)}/spares/${enc(m.disk || m.label)}`), 'Removing the spare…');
        refresh();
      }) }, 'Remove')
      : h('button.small' + (m.verdict.replace ? '.primary' : '.ghost'), { type: 'button', onclick: action(() => replaceDialog(pool, m, refresh)) }, icon('refresh-cw'), 'Replace');
    return h('li.st-member',
      diskIcon(m),
      h('div.st-member-main',
        m.disk ? link(`/storage/disks/${enc(m.disk)}`, h('strong', m.disk)) : h('strong.st-missing', 'missing'),
        h('span.st-row-sub', m.size ? size(m.size) : null, m.size && m.model ? ' · ' : null, m.model || null, !m.size && !m.model ? '–' : null),
        m.verdict.reasons.length ? h('span.st-member-why.' + tone(m.verdict), m.verdict.reasons[0]) : null),
      h('div.st-member-facts',
        tempTag(m.temp, m.type),
        h('span.st-errs' + (errs ? '.warn' : ''), { title: `${m.read_errors} read, ${m.write_errors} write, ${m.checksum_errors} damaged blocks` },
          icon(errs ? 'triangle-alert' : 'circle-check'), errs ? `${errs} error${errs === 1 ? '' : 's'}` : 'No errors')),
      h('div.st-member-end', healthPill(m.verdict), btn));
  }));
}
