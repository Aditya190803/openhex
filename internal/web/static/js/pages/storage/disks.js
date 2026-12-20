// /storage/disks and /storage/disks/<name>.
import { h, mount, get, post, link, toast, action, confirmDialog, followJob, bytes, ApiError, empty, icon, pageHead } from '../../ui.js';
import { healthPill, reasons, temp, tempTag, tempTone, diskKind, diskIcon, tone, stat, size } from './common.js';
import { replaceDialog } from './dialogs.js';

const enc = encodeURIComponent;

function usedBy(d) {
  if (d.boot) return h('span.st-use', icon('server'), 'Boot drive (TrueNAS itself)');
  if (d.old_pool) return h('span.st-use.muted', icon('archive'), `Holds disconnected pool "${d.old_pool}"`);
  if (d.unused) return h('span.st-use.muted', icon('circle-dot'), 'Not in use');
  const role = d.role === 'spare' ? 'spare of ' : '';
  const a = link(`/storage/pools/${enc(d.pool)}`, d.pool);
  a.title = d.pool;
  return h('span.st-use', icon(d.role === 'spare' ? 'life-buoy' : 'database'), role, a);
}

export async function renderDisks(el) {
  const disks = await get('/api/storage/disks');
  const bad = disks.filter((d) => d.verdict.level !== 'good').length;
  const inPools = disks.filter((d) => d.pool && !d.boot).length;
  const total = disks.reduce((a, d) => a + (d.size || 0), 0);
  const free = disks.filter((d) => d.unused).length;
  const tbody = h('tbody');
  mount(el,
    pageHead({
      title: 'Disks', icon: 'hard-drive', back: { href: '/storage', label: 'Storage' },
      text: bad ? `${bad} of ${disks.length} disks need a look.` : `All ${disks.length} disks look healthy.`,
      // Only offered when there is something to make a pool from.
      actions: [free ? link('/setup', h('span.button', icon('plus'), 'New pool')) : null],
    }),
    disks.length ? h('div.st-page',
      h('div.card.st-strip',
        stat(String(disks.length), disks.length === 1 ? 'disk connected' : 'disks connected'),
        stat(size(total), 'raw space'),
        stat(String(inPools), 'in pools'),
        stat(String(free), 'free'),
        stat(h('span.st-stat-prot.' + (bad ? 'warn' : 'ok'), icon(bad ? 'triangle-alert' : 'shield-check'), String(bad)), bad === 1 ? 'needs a look' : 'need a look')),
      filterBar(disks, tbody),
      h('div.card.st-section.st-tablecard', h('table.table.st-disks',
        h('thead', h('tr', h('th', 'Disk'), h('th', 'Health'), h('th', 'Size'), h('th', 'Temperature'), h('th', 'Used by'), h('th', h('span.sr-only', 'Open')))),
        tbody)))
      : empty({ icon: 'hard-drive', title: 'No disks found' }, 'TrueNAS does not see any disks.'));
  showDisks(tbody, disks, diskFilter);
}

// On a box with many disks, a row of filters: all, the ones that need a look,
// free ones and one per pool.
let diskFilter = 'all';
const diskFilters = (disks) => [
  ['all', 'All', () => true],
  ['look', 'Need a look', (d) => d.verdict.level !== 'good'],
  ['free', 'Not in a pool', (d) => d.unused],
  ...[...new Set(disks.filter((d) => d.pool && !d.boot).map((d) => d.pool))].map((p) => [`pool:${p}`, p, (d) => d.pool === p && !d.boot]),
];

function filterBar(disks, tbody) {
  if (disks.length < 10) return null;
  const list = diskFilters(disks).filter(([id, , fn]) => id === 'all' || disks.some(fn));
  if (!list.some(([id]) => id === diskFilter)) diskFilter = 'all';
  const bar = h('div.act-filters.st-filters', { role: 'toolbar', 'aria-label': 'Show disks' });
  const paint = () => mount(bar, list.map(([id, label, fn]) => h('button.act-filter', { type: 'button', 'aria-pressed': String(diskFilter === id), title: label,
    onclick: () => { diskFilter = id; paint(); showDisks(tbody, disks, id); } }, h('span.st-filter-label', label), ' ', h('span.act-count', String(disks.filter(fn).length)))));
  paint();
  return bar;
}

function showDisks(tbody, disks, id) {
  const f = (diskFilters(disks).find(([k]) => k === id) || [])[2] || (() => true);
  mount(tbody, disks.filter(f).map(diskRow));
}

function diskRow(d) {
  return h('tr' + (d.unused ? '.st-unused' : ''),
          h('td.st-disk-td', h('div.st-disk-cell', diskIcon(d), h('div',
            link(`/storage/disks/${enc(d.name)}`, h('strong', d.name)),
            h('div.st-row-sub', [d.model, d.serial].filter(Boolean).join(' · '))))),
          h('td', { 'data-label': 'Health' }, healthPill(d.verdict), d.verdict.reasons.length ? h('div.st-why.' + tone(d.verdict), d.verdict.reasons[0]) : null),
          h('td', { 'data-label': 'Size' }, h('strong.st-num', size(d.size)), h('div.st-row-sub', diskKind(d.type))),
          h('td', { 'data-label': 'Temperature' }, tempTag(d.temp, d.type)),
          h('td', { 'data-label': 'Used by' }, usedBy(d)),
          h('td.st-go', link(`/storage/disks/${enc(d.name)}`, h('span.button.small.ghost', 'Open', icon('chevron-right')))));
}

export async function renderDisk(el, ctx, name) {
  const data = await get(`/api/storage/disks/${enc(name)}`);
  const d = data.disk;
  const refresh = () => renderDisk(el, ctx, name);
  const errs = (d.read_errors || 0) + (d.write_errors || 0) + (d.checksum_errors || 0);
  const facts = [
    ['Model', d.model || '–'], ['Serial number', d.serial || '–'], ['Size', size(d.size)],
    ['Kind', d.type === 'SSD' ? 'SSD' : `Hard drive${d.rotation ? `, ${d.rotation} rpm` : ''}`],
    ['Connected by', d.bus || '–'], ['Temperature', temp(d.temp)], ['Used by', usedBy(d)],
  ];
  if (d.group && d.role !== 'spare') facts.push(['Disk group', d.group]);
  if (d.pool && !d.boot) {
    facts.push(['Status in pool', d.status || '–'],
      ['Errors', `${d.read_errors} read, ${d.write_errors} write, ${d.checksum_errors} damaged blocks`]);
  }

  const actions = [];
  const row = (ic, t, title, text, btn) => h('div.st-action-row',
    h('span.tone-tile' + (t ? '.' + t : ''), icon(ic)), h('div', h('strong', title), h('p.muted', text)), btn);
  if (data.member && data.pool) {
    actions.push(row('refresh-cw', d.verdict.replace ? 'bad' : '', 'Replace this disk', 'Swap it for a new disk. Your files stay available while the new disk is filled in.',
      h('button' + (d.verdict.replace ? '.primary' : ''), { type: 'button', onclick: action(() => replaceDialog(data.pool, data.member, refresh)) }, icon('refresh-cw'), 'Replace')));
  }
  if (d.old_pool) {
    actions.push(row('hard-drive-download', '', 'Bring back its pool', `This disk holds pool "${d.old_pool}", which is not connected. Bring it back to use its files again.`,
      link('/storage', h('span.button', 'Go to Storage', icon('arrow-right')))));
  }
  if (d.unused) {
    actions.push(row('plus', '', 'Put it to use', 'Make a new pool with it, or open a pool to add it as space or a spare.',
      link('/setup', h('span.button', icon('plus'), 'New pool'))));
  }
  const wipe = d.unused || d.old_pool ? h('section.card.danger-zone.st-danger',
    h('h2', 'Danger zone'),
    h('div.st-danger-row',
      h('span.tone-tile.bad', icon('trash-2')),
      h('div', h('strong', 'Wipe this disk'), h('p.muted', 'Erases everything on it, including any old pool, so it can be used again.')),
      h('button.danger', { type: 'button', onclick: action(async () => {
        const ok = await confirmDialog({ title: `Wipe ${d.name}?`, text: `Everything on disk ${d.name} (${d.model || 'unknown model'}, serial ${d.serial || 'unknown'}) will be erased for good.`, confirm: 'Wipe disk', danger: true, typeToConfirm: d.name });
        if (!ok) return;
        await followJob(await post(`/api/storage/disks/${enc(d.name)}/wipe`, { confirm: d.name, mode: 'QUICK' }), 'Wiping the disk…');
        toast(`${d.name} was wiped.`);
        refresh();
      }) }, icon('trash-2'), 'Wipe'))) : null;

  const sub = [`${bytes(d.size)} ${diskKind(d.type).toLowerCase()}`, d.model].filter(Boolean).join(' · ');
  const vt = tone(d.verdict);
  mount(el,
    pageHead({
      title: `Disk ${d.name}`, icon: d.type === 'SSD' ? 'microchip' : 'hard-drive', tone: vt === 'warn' || vt === 'bad' ? vt : null,
      back: { href: '/storage/disks', label: 'Disks' }, badges: [healthPill(d.verdict)], text: sub,
    }),
    h('div.st-page',
      h('div.card.st-strip',
        stat(size(d.size), 'size'),
        stat(h('span.st-temp-num.' + tempTone(d.temp, d.type), temp(d.temp)), 'temperature'),
        d.pool && !d.boot ? stat(String(errs), errs === 1 ? 'error' : 'errors') : stat(diskKind(d.type), d.rotation ? `${d.rotation} rpm` : 'kind'),
        d.boot ? stat('Boot', 'TrueNAS lives here')
          : d.pool ? stat(link(`/storage/pools/${enc(d.pool)}`, d.pool), d.role === 'spare' ? 'spare of pool' : 'pool')
            : d.old_pool ? stat(d.old_pool, 'disconnected pool') : stat('Free', 'not in a pool')),
      h('div.st-pair.wide-left',
        h('section.card.st-section',
          h('div.card-head', h('div.card-title', h('span.tone-tile' + (vt === 'muted' ? '' : '.' + vt), icon(vt === 'ok' ? 'shield-check' : 'shield-alert')), h('h2', 'Health'))),
          d.verdict.reasons.length ? reasons(d.verdict)
            : h('p.st-fine', icon('circle-check'), d.unused ? 'Nothing wrong is known about this disk. It is not in use.' : 'Nothing wrong found.'),
          h('dl.kv.st-kv', facts.map(([k, v]) => [h('dt', k), h('dd', v)]))),
        h('div.stack',
          selfTest(d, data.smart, refresh),
          actions.length ? h('section.card.st-section.st-actions',
            h('div.card-head', h('div.card-title', h('span.tone-tile', icon('wrench')), h('h2', 'Actions'))), actions) : null)),
      wipe));
}

function selfTest(d, smart, refresh) {
  if (d.boot) return null;
  const head = h('div.card-head', h('div.card-title', h('span.tone-tile', icon('activity')), h('h2', 'Self-test')));
  if (!smart || !smart.supported) {
    return h('section.card.st-section', head,
      h('p.muted.st-small', 'This TrueNAS version does not run disk self-tests (S.M.A.R.T.) on request. It still watches every disk for errors and temperature, and OpenHex shows that here.'));
  }
  const last = smart.last;
  const passed = last && last.status === 'SUCCESS';
  return h('section.card.st-section', head,
    h('p.st-iconline' + (last ? (passed ? '.ok' : '.warn') : ''), icon(last ? (passed ? 'circle-check' : 'triangle-alert') : 'circle-dot'),
      last ? `Last test (${last.kind}): ${passed ? 'passed' : last.detail || last.status}.` : 'No self-test has run yet.'),
    h('div.st-card-actions', h('button', { type: 'button', onclick: action(async () => {
      try {
        await post(`/api/storage/disks/${enc(d.name)}/smart-test`);
        toast('Quick self-test started. It takes about two minutes.');
        setTimeout(refresh, 1000);
      } catch (e) {
        if (e instanceof ApiError && e.status === 501) toast(e.message, 'error'); else throw e;
      }
    }) }, icon('play'), 'Run a quick self-test')));
}
