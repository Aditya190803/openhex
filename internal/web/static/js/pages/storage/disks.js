// /storage/disks and /storage/disks/<name>.
import { h, mount, get, post, link, toast, action, confirmDialog, followJob, bytes, ApiError, empty, pageHead } from '../../ui.js';
import { healthPill, reasons, temp, tempText, diskKind, diskLabel, tone, size, goLink } from './common.js';
import { replaceDialog } from './dialogs.js';

const enc = encodeURIComponent;

// What a disk is used for, as words (with a link to its pool).
function usedBy(d) {
  if (d.boot) return 'Boot drive';
  if (d.old_pool) return h('span.muted', `Holds disconnected pool "${d.old_pool}"`);
  if (d.unused) return h('span.muted', 'Not in use');
  const a = link(`/storage/pools/${enc(d.pool)}`, d.pool);
  a.title = d.pool;
  return d.role === 'spare' ? h('span', 'Spare of ', a) : a;
}

// The same in a phrase for a sentence: "in tank", "not in use".
function usedByPhrase(d) {
  if (d.boot) return 'boot drive';
  if (d.old_pool) return `holds "${d.old_pool}"`;
  if (d.unused) return 'not in use';
  return d.role === 'spare' ? `spare of ${d.pool}` : `in ${d.pool}`;
}

export async function renderDisks(el) {
  const disks = await get('/api/storage/disks');
  const look = disks.filter((d) => d.verdict.level !== 'good').length;
  const inPools = disks.filter((d) => d.pool && !d.boot).length;
  const free = disks.filter((d) => d.unused).length;
  const total = disks.reduce((a, d) => a + (d.size || 0), 0);
  const tbody = h('tbody');
  const count = (n, one, many) => `${n} ${n === 1 ? one : many}`;
  const text = disks.length
    ? `${count(disks.length, 'disk', 'disks')} with ${bytes(total)} of raw space: ${inPools} in pools, ${free} free${disks.some((d) => d.boot) ? ', plus the boot drive' : ''}. `
      + (look ? `${look} need${look === 1 ? 's' : ''} a look.` : 'All look healthy.')
    : '';
  mount(el,
    pageHead({
      title: 'Disks', back: { href: '/storage', label: 'Storage' }, text,
      // Only offered when there is something to make a pool from.
      actions: [free ? link('/setup', h('span.button', 'New pool')) : null],
    }),
    disks.length ? h('div.st-page',
      h('section.st-sec',
        filterBar(disks, tbody),
        h('div.card.st-panel.st-table-panel', h('table.table.st-table.st-disks',
          h('thead', h('tr', h('th', 'Disk'), h('th.w', 'Size'), h('th.w', 'Model'), h('th.w', 'Temperature'), h('th', 'Health'), h('th.w', 'Used by'), h('th', h('span.sr-only', 'Open')))),
          tbody))))
      : empty({ title: 'No disks found' }, 'TrueNAS does not see any disks. Connect one and look again.'));
  showDisks(tbody, disks, diskFilter);
}

// On a box with many disks, one menu to narrow the table: all, the ones that
// need a look, free ones and one per pool.
let diskFilter = 'all';
const diskFilters = (disks) => [
  ['all', 'All disks', () => true],
  ['look', 'Need a look', (d) => d.verdict.level !== 'good'],
  ['free', 'Not in a pool', (d) => d.unused],
  ...[...new Set(disks.filter((d) => d.pool && !d.boot).map((d) => d.pool))].map((p) => [`pool:${p}`, `In ${p}`, (d) => d.pool === p && !d.boot]),
];

function filterBar(disks, tbody) {
  if (disks.length < 10) return null;
  const list = diskFilters(disks).filter(([id, , fn]) => id === 'all' || disks.some(fn));
  if (!list.some(([id]) => id === diskFilter)) diskFilter = 'all';
  const select = h('select#st-disk-filter', { onchange: () => { diskFilter = select.value; showDisks(tbody, disks, diskFilter); } },
    list.map(([id, label, fn]) => h('option', { value: id, selected: id === diskFilter }, `${label} (${disks.filter(fn).length})`)));
  return h('div.st-filter', h('label', { for: 'st-disk-filter' }, 'Show'), select);
}

function showDisks(tbody, disks, id) {
  const f = (diskFilters(disks).find(([k]) => k === id) || [])[2] || (() => true);
  mount(tbody, disks.filter(f).map(diskRow));
}

function diskRow(d) {
  const path = `/storage/disks/${enc(d.name)}`;
  const t = tone(d.verdict);
  return h('tr',
    h('td.st-name',
      h('strong', link(path, d.name)),
      // On phones the other columns fold into this line.
      h('span.st-row-sub.n', [diskLabel(d), d.temp ? temp(d.temp) : null, usedByPhrase(d)].filter(Boolean).join(', ')),
      t === 'warn' || t === 'bad' ? h('span.st-why.n.' + t, d.verdict.reasons[0] || d.verdict.title) : null,
      h('span.st-row-sub.w', diskKind(d.type))),
    h('td.w.st-num', size(d.size)),
    h('td.w', h('span.st-model', d.model || '–'), d.serial ? h('span.st-row-sub.st-serial', d.serial) : null),
    h('td.w', tempText(d.temp, d.type)),
    h('td', healthPill(d.verdict), d.verdict.reasons.length && t !== 'ok' ? h('span.st-why.' + t, d.verdict.reasons[0]) : null),
    h('td.w', usedBy(d)),
    h('td.st-act', goLink(path, `Open ${d.name}`)));
}

export async function renderDisk(el, ctx, name) {
  const data = await get(`/api/storage/disks/${enc(name)}`);
  const d = data.disk;
  const refresh = () => renderDisk(el, ctx, name);
  const member = data.member && data.pool;
  const facts = [
    ['Model', d.model || '–'], ['Serial number', d.serial ? h('span.st-serial', d.serial) : '–'], ['Size', size(d.size)],
    ['Kind', d.type === 'SSD' ? 'SSD' : `Hard drive${d.rotation ? `, ${d.rotation} rpm` : ''}`],
    ['Connected by', d.bus || '–'], ['Temperature', tempText(d.temp, d.type)], ['Used by', usedBy(d)],
  ];
  if (d.group && d.role !== 'spare') facts.push(['Disk group', d.group]);
  if (d.pool && !d.boot) {
    facts.push(['Status in pool', d.status || '–'],
      ['Errors', `${d.read_errors} read, ${d.write_errors} write, ${d.checksum_errors} damaged blocks`]);
  }
  if (!d.boot && data.smart && !data.smart.supported) facts.push(['Self-test', 'Not available on this TrueNAS version']);

  const replace = member ? h('button' + (d.verdict.replace ? '.primary' : ''), { type: 'button', onclick: action(() => replaceDialog(data.pool, data.member, refresh)) }, 'Replace') : null;

  // Things to do with this disk, one row each.
  const row = (title, text, btn) => h('li.st-row', h('div.st-row-main', h('strong', title), h('span.st-row-text', text)), btn);
  const rows = [];
  if (member) rows.push(row('Replace this disk', 'Swap it for a new disk. Your files stay available while the new disk is filled in.', replace));
  const test = selfTest(d, data.smart, refresh);
  if (test) rows.push(test);
  if (d.old_pool) {
    rows.push(row('Bring back its pool', `This disk holds pool "${d.old_pool}", which is not connected. Bring it back from the Storage page to use its files again.`,
      link('/storage', h('span.button', 'Open Storage'))));
  }
  if (d.unused) {
    rows.push(row('Put it to use', 'Make a new pool with it, or open a pool to add it as space or a spare.',
      link('/setup', h('span.button', 'New pool'))));
  }

  const wipe = d.unused || d.old_pool ? h('section.st-sec.st-danger',
    h('h2', 'Danger zone'),
    h('div.card.st-panel', h('ul.list.st-rows', row('Wipe this disk', 'Erases everything on it, including any old pool, so it can be used again.',
      h('button.danger', { type: 'button', onclick: action(async () => {
        const ok = await confirmDialog({ title: `Wipe ${d.name}?`, text: `Everything on disk ${d.name} (${d.model || 'unknown model'}, serial ${d.serial || 'unknown'}) will be erased for good.`, confirm: 'Wipe disk', danger: true, typeToConfirm: d.name });
        if (!ok) return;
        await followJob(await post(`/api/storage/disks/${enc(d.name)}/wipe`, { confirm: d.name, mode: 'QUICK' }), 'Wiping the disk…');
        toast(`${d.name} was wiped.`);
        refresh();
      }) }, 'Wipe'))))) : null;

  const where = d.boot ? 'TrueNAS itself lives on it.' : d.pool ? (d.role === 'spare' ? `It is a spare of pool ${d.pool}.` : `It is part of pool ${d.pool}.`)
    : d.old_pool ? `It holds the disconnected pool "${d.old_pool}".` : 'It is not in use.';
  const t = tone(d.verdict);
  mount(el,
    pageHead({
      title: `Disk ${d.name}`, back: { href: '/storage/disks', label: 'Disks' }, badges: [healthPill(d.verdict)],
      text: `${diskLabel(d)}${d.model ? `, ${d.model}` : ''}. ${where}`,
    }),
    h('div.st-page',
      t === 'warn' || t === 'bad' ? reasons(d.verdict, d.verdict.replace && member
        ? h('button.primary', { type: 'button', onclick: action(() => replaceDialog(data.pool, data.member, refresh)) }, 'Replace it') : null) : null,
      h('section.st-sec',
        h('h2', 'Details'),
        t === 'ok' || t === 'muted' ? reasons(d.verdict) : null,
        h('div.card.st-panel', h('dl.st-facts', facts.map(([k, v]) => [h('dt', k), h('dd', v)])))),
      rows.length ? h('section.st-sec', h('h2', 'Actions'), h('div.card.st-panel', h('ul.list.st-rows', rows))) : null,
      wipe));
}

// A row for the S.M.A.R.T. self-test, when this TrueNAS version can run one.
function selfTest(d, smart, refresh) {
  if (d.boot || !smart || !smart.supported) return null;
  const last = smart.last;
  const passed = last && last.status === 'SUCCESS';
  return h('li.st-row',
    h('div.st-row-main', h('strong', 'Run a self-test'),
      h('span.st-row-text' + (last && !passed ? '.st-warn-text' : ''),
        last ? `The last test (${last.kind}) ${passed ? 'passed' : `did not pass: ${last.detail || last.status}`}.` : 'No self-test has run yet. A quick test takes about two minutes.')),
    h('button', { type: 'button', onclick: action(async () => {
      try {
        await post(`/api/storage/disks/${enc(d.name)}/smart-test`);
        toast('Quick self-test started. It takes about two minutes.');
        setTimeout(refresh, 1000);
      } catch (e) {
        if (e instanceof ApiError && e.status === 501) toast(e.message, 'error'); else throw e;
      }
    }) }, 'Run a quick self-test'));
}
