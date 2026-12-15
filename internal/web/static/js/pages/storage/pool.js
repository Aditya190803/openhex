// /storage/pools/<name>: one pool in detail, with repair, growth and the danger zone.
import { h, mount, get, post, del, meter, link, toast, action, confirmDialog, followJob, go, bytes } from '../../ui.js';
import { healthPill, reasons, checkText, scheduleText, poolSpace, temp } from './common.js';
import { replaceDialog, growDialog, spareDialog, scheduleDialog } from './dialogs.js';

const enc = encodeURIComponent;

export async function renderPool(el, ctx, name) {
  const data = await get(`/api/storage/pools/${enc(name)}`);
  const p = data.pool;
  const refresh = () => renderPool(el, ctx, name);
  const failing = p.groups.flatMap((g) => g.disks).filter((m) => m.verdict.replace);

  const head = h('div.page-head',
    h('div', link('/storage', '← Storage'), h('div.row', h('h1', p.name), healthPill(p.health), p.apps_pool ? h('span.pill.info', 'Apps live here') : null)),
    h('div.actions',
      h('button', { type: 'button', onclick: action(() => growDialog(p, refresh)) }, 'Add space'),
      h('button', { type: 'button', onclick: action(() => spareDialog(p, refresh)) }, 'Add a spare')));

  const health = h('section.card.st-section',
    h('h2', 'Health'),
    p.health.reasons.length ? reasons(p.health) : h('p', 'Everything looks fine.'),
    failing.map((m) => h('div.notice.bad',
      h('span.grow', `Disk ${m.disk || '(missing)'} should be replaced.`),
      h('button.primary', { type: 'button', onclick: action(() => replaceDialog(p, m, refresh)) }, 'Replace it'))),
    h('p', h('strong', `${p.can_lose}`), p.can_lose === 1 ? ' more disk can fail without losing anything.' : ' more disks can fail without losing anything.',
      p.can_lose === 0 ? ' Keep a backup of anything important.' : ''),
    h('div.st-space', meter(p.used, p.size), h('span.muted', poolSpace(p))),
    p.expanding !== null && p.expanding !== undefined ? h('p.notice', `A disk group is being widened: ${Math.round(p.expanding)}% done. The extra space shows up when it finishes.`) : null);

  const groups = h('section.card.st-section',
    h('h2', 'Disk groups'),
    h('p.muted', 'A pool is made of one or more disk groups. Each group protects itself: if a group loses more disks than it can, the whole pool is lost.'),
    p.groups.map((g) => h('div.st-detail-group',
      h('div.row', h('strong', g.kind), g.status !== 'ONLINE' ? h('span.pill.warn', g.status) : null,
        h('span.muted', g.can_fail === 1 ? '1 more disk can fail' : `${g.can_fail} more disks can fail`)),
      memberTable(p, g.disks, refresh))),
    p.spares.length ? h('div.st-detail-group', h('strong', 'Spares'),
      h('p.hint', 'A spare takes over automatically when a disk fails.'),
      memberTable(p, p.spares, refresh, true)) : null);

  const running = p.scan && p.scan.running;
  const check = h('section.card.st-section',
    h('h2', 'Integrity check'),
    h('p', checkText(p)),
    h('p.hint', scheduleText(p.schedule)),
    h('div.row',
      running && p.scan.kind === 'check'
        ? h('button', { type: 'button', onclick: action(async () => { await post(`/api/storage/pools/${enc(p.name)}/scrub`, { action: 'stop' }); toast('Check stopped.'); refresh(); }) }, 'Stop the check')
        : h('button', { type: 'button', disabled: running, onclick: action(async () => {
          await post(`/api/storage/pools/${enc(p.name)}/scrub`, { action: 'start' });
          toast('Integrity check started. It can take a few hours; the pool stays usable.');
          refresh();
        }) }, 'Check now'),
      h('button', { type: 'button', onclick: () => scheduleDialog(p, refresh) }, 'Change schedule')));

  const danger = h('section.card.st-danger',
    h('h2', 'Danger zone'),
    h('div.st-danger-row',
      h('div', h('strong', 'Disconnect this pool'),
        h('p.muted', 'Stops using the pool but keeps every file on its disks, for example to move them to another NAS. You can bring it back later with "Bring back a pool". Shared folders and apps on it stop working until then.')),
      h('button', { type: 'button', onclick: action(async () => {
        const ok = await confirmDialog({ title: `Disconnect ${p.name}?`, text: 'The files stay on the disks, but nothing can use them until you bring the pool back.', confirm: 'Disconnect', typeToConfirm: p.name });
        if (!ok) return;
        await followJob(await post(`/api/storage/pools/${enc(p.name)}/export`, { destroy: false, confirm: p.name }), 'Disconnecting…');
        toast(`${p.name} is disconnected.`);
        go('/storage');
      }) }, 'Disconnect')),
    h('div.st-danger-row',
      h('div', h('strong', 'Delete this pool'),
        h('p.muted', `Erases every file on it (${bytes(p.used)}) and frees its disks. Shared folders that use it are removed too. This cannot be undone.`)),
      h('button.danger', { type: 'button', onclick: action(async () => {
        const ok = await confirmDialog({ title: `Delete ${p.name} and all its files?`, text: 'Every file, shared folder, app and backup stored in this pool will be gone for good.', confirm: 'Delete forever', danger: true, typeToConfirm: p.name });
        if (!ok) return;
        await followJob(await post(`/api/storage/pools/${enc(p.name)}/export`, { destroy: true, confirm: p.name }), 'Deleting the pool…');
        toast(`${p.name} was deleted.`);
        go('/storage');
      }) }, 'Delete pool')));

  const tech = h('details.st-tech',
    h('summary', 'Technical details'),
    h('table.table', h('tbody',
      h('tr', h('th', 'ZFS status'), h('td', p.status + (p.detail ? ` (${p.detail})` : ''))),
      h('tr', h('th', 'Layout'), h('td', p.groups.map((g) => `${g.role} ${g.type} (${g.name})`).join(', '))),
      h('tr', h('th', 'Disks'), h('td', String(p.disk_count))))));

  mount(el, head, health, groups, check, danger, tech);
}

function memberTable(pool, members, refresh, spares = false) {
  return h('table.table.st-members',
    h('thead', h('tr', h('th', 'Disk'), h('th', 'Health'), h('th', 'Size'), h('th', 'Temperature'), h('th', 'Errors'), h('th', ''))),
    h('tbody', members.map((m) => h('tr',
      h('td', m.disk ? link(`/storage/disks/${enc(m.disk)}`, m.disk) : h('span.muted', 'missing'), m.model ? h('div.hint', m.model) : null),
      h('td', healthPill(m.verdict), m.verdict.reasons.length ? h('div.hint', m.verdict.reasons[0]) : null),
      h('td', m.size ? bytes(m.size) : '–'),
      h('td', temp(m.temp)),
      h('td', `${m.read_errors + m.write_errors + m.checksum_errors}`),
      h('td.st-right', spares
        ? h('button.small', { type: 'button', onclick: action(async () => {
          const ok = await confirmDialog({ title: `Stop using ${m.disk} as a spare?`, text: 'The disk becomes free again. Nothing is erased from the pool.', confirm: 'Remove spare' });
          if (!ok) return;
          await followJob(await del(`/api/storage/pools/${enc(pool.name)}/spares/${enc(m.disk || m.label)}`), 'Removing the spare…');
          refresh();
        }) }, 'Remove')
        : h('button.small' + (m.verdict.replace ? '.primary' : ''), { type: 'button', onclick: action(() => replaceDialog(pool, m, refresh)) }, 'Replace'))))));
}
