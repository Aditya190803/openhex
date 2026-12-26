// /storage/disks and /storage/disks/<name>.
import {
  h, mount, get, post, link, toast, action, confirmDialog, followJob, bytes, ApiError, empty, pageHead, card, kvList, segmented, icon, go,
} from '../../ui.js';
import { healthPill, reasons, temp, tempText, diskKind, diskLabel, tone, size, goLink, stateWord } from './common.js';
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
  const sub = h('p');
  mount(el,
    pageHead({
      title: 'Disks', back: { href: '/storage', label: 'Storage' }, text,
      // Only offered when there is something to make a pool from.
      actions: [free ? link('/setup', h('span.button', 'New pool')) : null],
    }),
    disks.length ? h('div.st-page',
      card({ title: 'All disks', cls: 'st-disks-card', actions: filterBar(disks, tbody, sub) },
        h('div.table-wrap', h('table.table.st-disks',
          h('thead', h('tr', h('th', 'Disk'), h('th.w.num', 'Size'), h('th.w', 'Model'), h('th.w.num', 'Temperature'), h('th', 'Health'), h('th.w', 'Used by'), h('th', h('span.sr-only', 'Open')))),
          tbody))))
      : card({}, empty({ icon: 'hard-drive', title: 'No disks found' }, 'TrueNAS does not see any disks. Connect one and look again.')));
  const head = el.querySelector('.st-disks-card .card-head-text');
  if (head) head.append(sub);
  showDisks(tbody, disks, diskFilter, sub);
}

// One switch to narrow the table: all, the ones that need a look, free ones
// and, on a box with many disks, one per pool.
let diskFilter = 'all';
const diskFilters = (disks) => [
  ['all', 'All', () => true],
  ['look', 'Need a look', (d) => d.verdict.level !== 'good'],
  ['free', 'Not in a pool', (d) => d.unused],
  ...[...new Set(disks.filter((d) => d.pool && !d.boot).map((d) => d.pool))].map((p) => [`pool:${p}`, `In ${p}`, (d) => d.pool === p && !d.boot]),
];

function filterBar(disks, tbody, sub) {
  const all = diskFilters(disks).filter(([id, , fn]) => id === 'all' || disks.some(fn));
  if (all.length < 2) return null;
  if (!all.some(([id]) => id === diskFilter)) diskFilter = 'all';
  const pick = (id) => { diskFilter = id; showDisks(tbody, disks, diskFilter, sub); };
  // A few choices fit a segmented switch; many pools need a menu.
  if (all.length <= 4) {
    return segmented(all.map(([id, label, fn]) => ({ id, label: [label, h('span.st-seg-count', String(disks.filter(fn).length))] })), diskFilter, pick, { label: 'Show disks' });
  }
  const select = h('select#st-disk-filter.st-filter', { 'aria-label': 'Show disks', onchange: () => pick(select.value) },
    all.map(([id, label, fn]) => h('option', { value: id, selected: id === diskFilter }, `${label} (${disks.filter(fn).length})`)));
  return select;
}

function showDisks(tbody, disks, id, sub) {
  const f = (diskFilters(disks).find(([k]) => k === id) || [])[2] || (() => true);
  const shown = disks.filter(f);
  mount(tbody, shown.length ? shown.map(diskRow) : h('tr', h('td.st-none', { colspan: '7' }, 'No disk matches.')));
  if (sub) sub.textContent = shown.length === disks.length ? `${disks.length} connected` : `${shown.length} of ${disks.length} shown`;
}

function diskRow(d) {
  const path = `/storage/disks/${enc(d.name)}`;
  const t = tone(d.verdict);
  const tr = h('tr.st-click',
    h('td',
      h('div.cell-media',
        h('span.list-media', icon(d.boot ? 'server' : 'hard-drive')),
        h('span.st-cell-text',
          h('span.st-cell-title', link(path, d.name)),
          // On phones the other columns fold into this line.
          h('span.st-cell-sub.n', [diskLabel(d), d.temp ? temp(d.temp) : null, usedByPhrase(d)].filter(Boolean).join(', ')),
          h('span.st-cell-sub.w', diskKind(d.type)),
          t === 'warn' || t === 'bad' ? h('span.st-why.n.' + t, d.verdict.reasons[0] || d.verdict.title) : null))),
    h('td.w.num', size(d.size)),
    h('td.w', h('span.st-cell-text', h('span.st-model', { title: d.model || null }, d.model || '–'), d.serial ? h('span.st-cell-sub.st-serial', d.serial) : null)),
    h('td.w.num', tempText(d.temp, d.type)),
    h('td', healthPill(d.verdict), d.verdict.reasons.length && (t === 'warn' || t === 'bad') ? h('span.st-why.w.' + t, d.verdict.reasons[0]) : null),
    h('td.w.st-used', usedBy(d)),
    h('td.st-act', goLink(path, `Open ${d.name}`)));
  // The whole row opens the disk; links and buttons inside keep their own click.
  tr.addEventListener('click', (e) => { if (!e.target.closest('a, button')) go(path); });
  return tr;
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
    facts.push(['Status in pool', d.status ? stateWord(d.status) : '–'],
      ['Errors', `${d.read_errors} read, ${d.write_errors} write, ${d.checksum_errors} damaged blocks`]);
  }
  if (!d.boot && data.smart && !data.smart.supported) facts.push(['Self-test', 'Not available on this TrueNAS version']);

  const replace = member ? h('button.sm' + (d.verdict.replace ? '.primary' : ''), { type: 'button', onclick: action(() => replaceDialog(data.pool, data.member, refresh)) }, 'Replace') : null;

  // Things to do with this disk, one row each.
  const row = (ic, title, text, btn) => h('li.st-action-row',
    h('span.list-media', icon(ic)),
    h('span.list-text', h('span.list-title', title), h('span.list-sub.wrap', text)),
    h('span.list-side', btn));
  const rows = [];
  if (member) rows.push(row('refresh-cw', 'Replace this disk', 'Swap it for a new disk. Your files stay available while the new disk is filled in.', replace));
  const test = selfTest(d, data.smart, refresh, row);
  if (test) rows.push(test);
  if (d.old_pool) {
    rows.push(row('hard-drive-download', 'Bring back its pool', `This disk holds pool "${d.old_pool}", which is not connected. Bring it back from the Storage page to use its files again.`,
      link('/storage', h('span.button.sm', 'Open Storage'))));
  }
  if (d.unused) {
    rows.push(row('database', 'Put it to use', 'Make a new pool with it, or open a pool to add it as space or a spare.',
      link('/setup', h('span.button.sm', 'New pool'))));
  }

  const wipe = d.unused || d.old_pool ? card({ title: 'Danger zone', cls: 'danger-zone' }, h('ul.list',
    h('li.st-danger-row',
      h('span.list-text', h('span.list-title', 'Wipe this disk'), h('span.list-sub.wrap', 'Erases everything on it, including any old pool, so it can be used again.')),
      h('span.list-side', h('button.danger', { type: 'button', onclick: action(async () => {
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
      h('div.grid.st-disk-grid',
        card({ title: 'Details', cls: 'st-details' }, t === 'ok' || t === 'muted' ? reasons(d.verdict) : null, kvList(facts)),
        h('div.st-col',
          rows.length ? card({ title: 'Actions', cls: 'st-actions' }, h('ul.list', rows)) : null,
          wipe))));
}

// A row for the S.M.A.R.T. self-test, when this TrueNAS version can run one.
function selfTest(d, smart, refresh, row) {
  if (d.boot || !smart || !smart.supported) return null;
  const last = smart.last;
  const passed = last && last.status === 'SUCCESS';
  const text = last ? `The last test (${last.kind}) ${passed ? 'passed' : `did not pass: ${last.detail || last.status}`}.` : 'No self-test has run yet. A quick test takes about two minutes.';
  return row('activity', 'Run a self-test', last && !passed ? h('span.st-warn-text', text) : text,
    h('button.sm', { type: 'button', onclick: action(async () => {
      try {
        await post(`/api/storage/disks/${enc(d.name)}/smart-test`);
        toast('Quick self-test started. It takes about two minutes.');
        setTimeout(refresh, 1000);
      } catch (e) {
        if (e instanceof ApiError && e.status === 501) toast(e.message, 'error'); else throw e;
      }
    }) }, 'Run a quick self-test'));
}
