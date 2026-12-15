// /storage/disks and /storage/disks/<name>.
import { h, mount, get, post, link, toast, action, confirmDialog, followJob, bytes, ApiError, empty } from '../../ui.js';
import { healthPill, reasons, temp, diskKind } from './common.js';
import { replaceDialog } from './dialogs.js';

const enc = encodeURIComponent;

function usedBy(d) {
  if (d.boot) return 'Boot drive (TrueNAS itself)';
  if (d.old_pool) return h('span.muted', `Holds disconnected pool "${d.old_pool}"`);
  if (d.unused) return h('span.muted', 'Not in use');
  const role = d.role === 'spare' ? 'spare of ' : '';
  return [role, link(`/storage/pools/${enc(d.pool)}`, d.pool)];
}

export async function renderDisks(el) {
  const disks = await get('/api/storage/disks');
  const bad = disks.filter((d) => d.verdict.level !== 'good').length;
  mount(el,
    h('div.page-head', h('div', link('/storage', '← Storage'), h('h1', 'Disks'),
      h('p.muted', bad ? `${bad} of ${disks.length} disks need a look.` : `All ${disks.length} disks look healthy.`))),
    disks.length ? h('div.card.st-section', h('table.table.st-disks',
      h('thead', h('tr', h('th', 'Disk'), h('th', 'Health'), h('th', 'Size'), h('th', 'Temperature'), h('th', 'Used by'))),
      h('tbody', disks.map((d) => h('tr' + (d.unused ? '.st-unused' : ''),
        h('td', link(`/storage/disks/${enc(d.name)}`, h('strong', d.name)), h('div.hint', [d.model, d.serial].filter(Boolean).join(' · '))),
        h('td', healthPill(d.verdict), d.verdict.reasons.length ? h('div.hint', d.verdict.reasons[0]) : null),
        h('td', `${bytes(d.size)} ${diskKind(d.type).toLowerCase()}`),
        h('td', temp(d.temp)),
        h('td', usedBy(d)))))))
      : empty('No disks found', 'TrueNAS does not see any disks.'));
}

export async function renderDisk(el, ctx, name) {
  const data = await get(`/api/storage/disks/${enc(name)}`);
  const d = data.disk;
  const refresh = () => renderDisk(el, ctx, name);
  const facts = [
    ['Model', d.model || '–'], ['Serial number', d.serial || '–'], ['Size', bytes(d.size)],
    ['Kind', d.type === 'SSD' ? 'SSD' : `Hard drive${d.rotation ? `, ${d.rotation} rpm` : ''}`],
    ['Connected by', d.bus || '–'], ['Temperature', temp(d.temp)], ['Used by', usedBy(d)],
  ];
  if (d.group && d.role !== 'spare') facts.push(['Disk group', d.group]);
  if (d.pool && !d.boot) {
    facts.push(['Status in pool', d.status || '–'],
      ['Errors', `${d.read_errors} read, ${d.write_errors} write, ${d.checksum_errors} damaged blocks`]);
  }

  const actions = [];
  if (data.member && data.pool) {
    actions.push(h('div.st-danger-row',
      h('div', h('strong', 'Replace this disk'), h('p.muted', 'Swap it for a new disk. Your files stay available while the new disk is filled in.')),
      h('button' + (d.verdict.replace ? '.primary' : ''), { type: 'button', onclick: action(() => replaceDialog(data.pool, data.member, refresh)) }, 'Replace')));
  }
  if (d.old_pool) {
    actions.push(h('div.st-danger-row',
      h('div', h('strong', 'Bring back its pool'), h('p.muted', `This disk holds pool "${d.old_pool}", which is not connected. Bring it back to use its files again.`)),
      link('/storage', h('span.button', 'Go to Storage'))));
  }
  if (d.unused) {
    actions.push(h('div.st-danger-row',
      h('div', h('strong', 'Put it to use'), h('p.muted', 'Make a new pool with it, or open a pool to add it as space or a spare.')),
      link('/setup', h('span.button', 'New pool'))));
  }
  if (d.unused || d.old_pool) {
    actions.push(h('div.st-danger-row',
      h('div', h('strong', 'Wipe this disk'), h('p.muted', 'Erases everything on it, including any old pool, so it can be used again.')),
      h('button.danger', { type: 'button', onclick: action(async () => {
        const ok = await confirmDialog({ title: `Wipe ${d.name}?`, text: `Everything on disk ${d.name} (${d.model || 'unknown model'}, serial ${d.serial || 'unknown'}) will be erased for good.`, confirm: 'Wipe disk', danger: true, typeToConfirm: d.name });
        if (!ok) return;
        await followJob(await post(`/api/storage/disks/${enc(d.name)}/wipe`, { confirm: d.name, mode: 'QUICK' }), 'Wiping the disk…');
        toast(`${d.name} was wiped.`);
        refresh();
      }) }, 'Wipe')));
  }

  mount(el,
    h('div.page-head', h('div', link('/storage/disks', '← Disks'), h('div.row', h('h1', `Disk ${d.name}`), healthPill(d.verdict)))),
    h('section.card.st-section',
      h('h2', 'Health'),
      d.verdict.reasons.length ? reasons(d.verdict) : h('p', d.unused ? 'Nothing wrong is known about this disk. It is not in use.' : 'Nothing wrong found.'),
      h('table.table', h('tbody', facts.map(([k, v]) => h('tr', h('th', k), h('td', v)))))),
    selfTest(d, data.smart, refresh),
    actions.length ? h('section.card.st-danger', h('h2', 'Actions'), actions) : null);
}

function selfTest(d, smart, refresh) {
  if (d.boot) return null;
  if (!smart || !smart.supported) {
    return h('section.card.st-section', h('h2', 'Self-test'),
      h('p.muted', 'This TrueNAS version does not run disk self-tests (S.M.A.R.T.) on request. It still watches every disk for errors and temperature, and OpenHex shows that above.'));
  }
  const last = smart.last;
  return h('section.card.st-section', h('h2', 'Self-test'),
    h('p', last ? `Last test (${last.kind}): ${last.status === 'SUCCESS' ? 'passed' : last.detail || last.status}.` : 'No self-test has run yet.'),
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
