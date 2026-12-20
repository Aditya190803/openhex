// Dialogs for the risky storage tasks: replace a disk, grow a pool, spares,
// integrity check schedule, bring back (import) a pool.
import { h, get, post, put, modal, confirmDialog, followJob, toast, field, bytes, formData, icon } from '../../ui.js';
import { diskLabel, dayNames } from './common.js';

// A short lead paragraph with an icon tile, at the top of a dialog.
function intro(ic, t, ...text) {
  // Only a warning colours the tile; otherwise it stays neutral.
  return h('div.st-intro', h('span.tone-tile' + (t === 'warn' || t === 'bad' ? '.' + t : ''), icon(ic)), h('p', ...text));
}

// Disk names as small mono tags.
function diskTags(names) {
  return h('span.st-tags', names.map((n) => h('span.st-tag', icon('hard-drive'), n)));
}

const enc = encodeURIComponent;

function diskOption(d) {
  return h('option', { value: d.name }, `${d.name}: ${diskLabel(d)}${d.model ? ', ' + d.model : ''}`);
}

// Replace one disk of a pool. member: {disk, label, size}; group: its disk group (for sizes).
export async function replaceDialog(pool, member, onDone) {
  const sizes = ((pool.groups || []).find((g) => (g.disks || []).some((m) => m.label === member.label)) || { disks: [] })
    .disks.filter((m) => m.status === 'ONLINE' && m.size).map((m) => m.size);
  const need = Math.min(...(sizes.length ? sizes : [member.size || 0]));
  const list = h('div');
  let select = null;

  async function load() {
    const disks = await get('/api/storage/disks');
    const fit = disks.filter((d) => d.unused && d.size >= need);
    if (!fit.length) {
      select = null;
      list.replaceChildren(h('div.notice.warn', icon('triangle-alert'), h('p', `No free disk of at least ${bytes(need)} is connected yet. Plug in the new disk, then press "Look again".`)));
      return;
    }
    select = h('select', { name: 'disk' }, fit.map(diskOption));
    list.replaceChildren(field('New disk', select, `It must be at least ${bytes(need)}.`));
  }
  const body = [
    intro('refresh-cw', 'accent', `Disk ${member.disk || '(missing)'} will be swapped for a new one. Your files stay available while TrueNAS copies everything onto the new disk; that can take several hours.`),
    h('ol.st-steps',
      h('li', 'If the box has a free slot, connect the new disk and leave the old one in for now (it helps the copy).'),
      h('li', 'If there is no free slot, shut down the NAS, swap the disks, and start it again.'),
      h('li', 'Pick the new disk below.')),
    list,
  ];
  await load();
  modal({ title: `Replace disk ${member.disk || ''}`.trim(), body, wide: true, actions: [
    { label: 'Look again', onclick: async () => { await load(); return false; } },
    { label: 'Replace', primary: true, onclick: async () => {
      if (!select) { toast('Connect a new disk first.', 'error'); return false; }
      const disk = select.value;
      const ok = await confirmDialog({ title: `Erase ${disk}?`, text: `Everything on disk ${disk} will be erased and it becomes part of pool ${pool.name}.`, confirm: 'Erase and replace', danger: true, typeToConfirm: disk });
      if (!ok) return false;
      await followJob(await post(`/api/storage/pools/${enc(pool.name)}/replace`, { member: member.label, disk, force: true }), 'Replacing the disk…');
      toast(`Disk ${disk} is now part of ${pool.name}. TrueNAS is filling it in.`);
      onDone && onDone();
      return true;
    } },
  ] });
}

// Grow a pool: pick one of the server's options.
export async function growDialog(pool, onDone) {
  const data = await get(`/api/storage/pools/${enc(pool.name)}/grow`);
  if (!data.options.length) {
    modal({ title: 'Add space', body: [
      intro('hard-drive', 'warn', data.unused.length
        ? 'The free disks are too few or too small to grow this pool. Connect more disks of the same size as the ones in the pool.'
        : 'There is no free disk. Connect one or more new disks first.'),
    ] });
    return;
  }
  const choices = data.options.map((o, i) => h('label.choice.st-opt',
    h('input', { type: 'radio', name: 'grow', value: String(i), checked: i === 0 }),
    h('div.st-opt-body',
      h('div.st-opt-head', h('strong', o.title),
        o.gain ? h('span.pill.ok', `+${bytes(o.gain)}`) : h('span.pill.info', 'More safety')),
      h('div.st-opt-text', o.explain),
      h('div.st-opt-uses', h('span.hint', 'Uses'), diskTags(o.disks)),
      o.warning ? h('div.st-warning', icon('triangle-alert'), o.warning) : null)));
  const form = h('form.st-opts', choices);
  modal({ title: `Add space to ${pool.name}`, body: [form], wide: true, actions: [
    { label: 'Continue', primary: true, onclick: async () => {
      const o = data.options[Number(formData(form).grow || 0)];
      const ok = await confirmDialog({ title: 'Use these disks?', text: `Everything on ${o.disks.join(', ')} will be erased. This cannot be undone: a disk group cannot be taken out of a pool again.`, confirm: 'Erase and add', danger: true, typeToConfirm: pool.name });
      if (!ok) return false;
      await followJob(await post(`/api/storage/pools/${enc(pool.name)}/grow`, { id: o.id, disks: o.disks, target: o.target || '' }), 'Adding the disks…');
      toast(o.id === 'expand' ? 'Disk added. TrueNAS spreads your files over it in the background.' : 'Done. The pool has been updated.');
      onDone && onDone();
      return true;
    } },
  ] });
}

// Add a hot spare.
export async function spareDialog(pool, onDone) {
  const disks = (await get('/api/storage/disks')).filter((d) => d.unused);
  if (!disks.length) {
    modal({ title: 'Add a spare', body: [intro('hard-drive', 'warn', 'There is no free disk. Connect one first.')] });
    return;
  }
  const select = h('select', disks.map(diskOption));
  modal({ title: 'Add a spare disk', body: [
    intro('life-buoy', 'ok', 'A spare sits ready in the box. When a disk in this pool fails, TrueNAS uses the spare in its place straight away, so your files are protected again before you have bought a new disk.'),
    field('Disk', select, 'It should be at least as big as the disks in the pool.'),
  ], actions: [{ label: 'Add spare', primary: true, onclick: async () => {
    const ok = await confirmDialog({ title: `Erase ${select.value}?`, text: `Everything on disk ${select.value} will be erased.`, confirm: 'Erase and add', danger: true, typeToConfirm: select.value });
    if (!ok) return false;
    await followJob(await post(`/api/storage/pools/${enc(pool.name)}/spares`, { disk: select.value }), 'Adding the spare…');
    toast('Spare added.');
    onDone && onDone();
    return true;
  } }] });
}

const frequencies = [[7, 'Every week'], [14, 'Every 2 weeks'], [35, 'About once a month (TrueNAS default)'], [63, 'About every 2 months']];

// Change the automatic integrity check.
export function scheduleDialog(pool, onDone) {
  const s = pool.schedule || { enabled: true, every_days: 35, day: '7', hour: '00' };
  const freq = h('select', { name: 'every_days' }, frequencies.map(([d, l]) => h('option', { value: String(d), selected: d === s.every_days }, l)));
  if (!frequencies.some(([d]) => d === s.every_days)) freq.prepend(h('option', { value: String(s.every_days), selected: true }, `Every ${s.every_days} days`));
  const day = h('select', { name: 'day' }, ['1', '2', '3', '4', '5', '6', '7', '*'].map((d) =>
    h('option', { value: d, selected: String(s.day) === d || (d === '7' && String(s.day) === '0') }, d === '*' ? 'Any day' : dayNames[d].replace(/s$/, ''))));
  const hour = h('select', { name: 'hour' }, Array.from({ length: 24 }, (_, i) =>
    h('option', { value: String(i), selected: Number(s.hour) === i }, `${String(i).padStart(2, '0')}:00`)));
  const enabled = h('input', { type: 'checkbox', name: 'enabled', checked: s.enabled });
  const form = h('form',
    intro('scan', 'teal', 'An integrity check reads every file and repairs any damage it finds using the pool\'s protection. It slows the NAS down a little while it runs, so pick a quiet time.'),
    h('label.check.st-toggle', enabled, h('span', h('strong', 'Check this pool automatically'), h('small.muted', 'Recommended. Finds silent damage before it spreads.'))),
    h('div.st-fields', field('How often', freq), field('Day', day), field('Time', hour)),
    h('p.hint.st-iconline', icon('info'), 'TrueNAS only starts a check on this day if the last one is old enough.'));
  modal({ title: `Automatic check of ${pool.name}`, body: [form], actions: [{ label: 'Save', primary: true, onclick: async () => {
    const v = formData(form);
    await put(`/api/storage/pools/${enc(pool.name)}/schedule`, { enabled: v.enabled, every_days: Number(v.every_days), day: v.day, hour: v.hour });
    toast('Saved.');
    onDone && onDone();
  } }] });
}

// Find pools on connected disks that TrueNAS does not use yet, and bring one back.
export async function importDialog(onDone) {
  const found = await followJob(await post('/api/storage/import/find'), 'Looking for pools on your disks…');
  if (!found || !found.length) {
    modal({ title: 'Bring back a pool', body: [intro('search', 'warn', 'No pool was found on the connected disks. If you moved disks from another NAS, check that they are all plugged in.')] });
    return;
  }
  const form = h('form',
    intro('hard-drive-download', 'violet', 'These pools are on disks connected to this NAS but not in use. Bringing one back keeps all its files.'),
    h('div.st-opts', found.map((p, i) => h('label.choice.st-opt',
      h('input', { type: 'radio', name: 'guid', value: p.guid, checked: i === 0 }),
      h('div.st-opt-body',
        h('div.st-opt-head', h('span.st-opt-name', icon('database'), h('strong', p.name)), h('span.pill' + (p.status === 'ONLINE' ? '.ok' : '.warn'), p.status)),
        h('div.st-opt-text', `Last used on ${p.hostname || 'an unknown system'}`))))),
    field('New name (optional)', h('input', { name: 'name', placeholder: 'Keep the old name', autocomplete: 'off' }),
      'Only needed if you already have a pool with the same name.'));
  modal({ title: 'Bring back a pool', body: [form], wide: true, actions: [{ label: 'Bring it back', primary: true, onclick: async () => {
    const v = formData(form);
    await followJob(await post('/api/storage/import', { guid: v.guid, name: v.name.trim() }), 'Bringing the pool back…');
    toast('The pool is back.');
    onDone && onDone();
  } }] });
}

