// /backup/undo           every folder and how often it gets undo points
// /backup/undo/<folder>  one folder's undo points: take, look inside, restore, roll back
import { h, mount, get, post, put, del, modal, confirmDialog, toast, action, field, bytes, ago, pill, link, empty, icon, notFound, moreList } from '../../ui.js';
import { head, needPool, undoPath, baseName, tile, cardHead, buttonLink, schedulePills } from './common.js';

function schedules(p) {
  return p.protected ? schedulePills(p.summary) : h('span.hint', p.summary);
}

export async function renderUndoList(el, ctx) {
  const data = await get('/api/backup/folders');
  const refresh = () => renderUndoList(el, ctx);
  const top = head({ title: 'Undo points', icon: 'history' }, 'An undo point remembers a folder exactly as it was. It takes almost no space until files change, and nobody can change it, not even ransomware.');
  if (!data.has_pools) { mount(el, top, needPool('Undo points')); return; }
  if (!data.folders.length) {
    mount(el, top, empty({ icon: 'folder-plus', title: 'No folders yet' }, 'Make a shared folder first.', buttonLink('/shares', 'folder-plus', 'Shared folders', '.primary')));
    return;
  }
  const on = data.folders.filter((f) => f.protection.protected).length;
  const off = data.folders.length - on;
  const stat = (tone, ic, num, label) => h('div.bk-stat', tile(ic, tone), h('div', h('div.bk-stat-num', String(num)), h('div.hint', label)));
  mount(el, top,
    h('div.bk-statrow',
      stat('accent', 'folder', data.folders.length, data.folders.length === 1 ? 'folder and pool' : 'folders and pools'),
      stat('ok', 'shield-check', on, 'get undo points'),
      stat(off ? 'warn' : 'ok', off ? 'shield-alert' : 'circle-check', off, off === 1 ? 'has none yet' : 'have none yet')),
    h('section.card.bk-folders',
      cardHead('folder-open', 'accent', 'Folders'),
      h('p.hint.bk-card-lead', icon('info'), 'Setting a pool covers every folder in it. A folder’s own setting adds to its pool’s.'),
      moreList('div.bk-folder-list', data.folders, (f) => folderCard(f, data.presets, refresh), { shown: 12 })));
}

function folderCard(f, presets, refresh) {
  const p = f.protection;
  return h('div.bk-folder' + (p.protected ? '' : '.bk-off'),
    tile(f.is_pool ? 'layers' : 'folder', p.protected ? 'accent' : 'muted'),
    h('div.bk-folder-main',
      h('div.bk-folder-name', h('h3.bk-title', f.is_pool ? `${f.id} (whole pool)` : f.name),
        p.protected ? pill('Protected', 'ok') : pill('No undo points', 'warn')),
      h('span.hint', `${f.id} · ${bytes(f.used)}`),
      schedules(p),
      p.preset === 'custom' ? h('p.hint.bk-custom', 'This folder has schedules made outside OpenHex. Picking a setting here adds OpenHex’s own; the others stay.') : null),
    h('div.bk-folder-actions',
      presetSelect(f, presets, refresh),
      link(undoPath(f.id), h('span.button.small', 'See undo points', icon('chevron-right')))));
}

function presetSelect(f, presets, refresh) {
  const own = f.protection.preset;
  const sel = h('select', { 'aria-label': `Undo points for ${f.id}` },
    presets.map((pr) => h('option', { value: pr.id, selected: pr.id === own }, pr.title)),
    own === 'custom' ? h('option', { value: 'custom', selected: true, disabled: true }, 'Custom') : null);
  sel.addEventListener('change', action(async () => {
    const preset = sel.value;
    if (preset === 'off' && !await confirmDialog({ title: `Stop undo points for ${f.id}?`, confirm: 'Turn off', danger: true,
      text: 'No new undo points are made. The ones you have are kept until their time runs out, then they are gone.' })) { refresh(); return; }
    try {
      await put('/api/backup/protection', { folder: f.id, preset });
      toast(preset === 'off' ? 'Undo points turned off.' : 'Saved. The first undo point is made at the next scheduled time.');
    } finally { refresh(); }
  }));
  return h('label.bk-select', h('span.bk-end-label', 'Undo points'), sel);
}

export async function renderUndoFolder(el, ctx, folder) {
  let data;
  try { data = await get(`/api/backup/snapshots?folder=${encodeURIComponent(folder)}`); } catch (err) {
    if (err.status !== 404) throw err;
    notFound(el, { back: { href: '/backup/undo', label: 'Undo points' }, icon: 'folder', title: 'Folder not found', text: err.message });
    return;
  }
  const refresh = () => renderUndoFolder(el, ctx, folder);
  const f = data.folder;
  const takeNow = h('button.primary', { type: 'button', onclick: action(async () => {
    const r = await post('/api/backup/snapshots', { folder });
    toast(`Undo point ${r.name} made.`);
    refresh();
  }) }, icon('plus'), 'Make an undo point now');
  const top = head({ title: f.is_pool ? `${f.id} (whole pool)` : f.name, icon: f.is_pool ? 'layers' : 'folder', back: { href: '/backup/undo', label: 'Undo points' } },
    `${f.protection.summary}. Undo points use ${bytes(data.space)} in total.`, takeNow);
  const snaps = data.snapshots;
  const stat = (tone, ic, num, label) => h('div.bk-stat', tile(ic, tone), h('div', h('div.bk-stat-num', num), h('div.hint', label)));
  const stats = h('div.bk-statrow',
    stat('accent', 'history', String(snaps.length), snaps.length === 1 ? 'undo point' : 'undo points'),
    stat('teal', 'database', bytes(data.space), 'space they use'),
    stat(snaps.length ? 'ok' : 'muted', 'clock', snaps.length ? ago(snaps[0].created) : '–', 'newest one'),
    stat(f.protection.protected ? 'ok' : 'warn', f.protection.protected ? 'shield-check' : 'shield-alert',
      f.protection.protected ? 'On' : 'Off', 'on a schedule'));
  let lastDay = '';
  const list = snaps.length
    ? h('section.card.bk-timeline',
      cardHead('history', 'accent', 'Timeline', h('span.count-badge', String(snaps.length))),
      h('div.bk-table', h('table.table',
        h('thead', h('tr', h('th', 'When'), h('th', 'Kind'), h('th', 'Holds'), h('th', h('span.sr-only', 'Actions')))),
        h('tbody', snaps.map((s, i) => {
          const day = dayLabel(s.created);
          const showDay = day !== lastDay;
          lastDay = day;
          return row(f, s, snaps.slice(0, i), refresh, showDay ? day : null, i === 0, i === snaps.length - 1);
        })))))
    : empty({ icon: 'history', title: 'No undo points yet' }, f.protection.protected
      ? 'The first one is made at the next scheduled time. You can also make one now.'
      : 'Turn on a schedule or make one now.');
  mount(el, top,
    f.protection.protected ? null : h('div.notice.warn', icon('triangle-alert'), h('p', 'This folder gets no undo points on a schedule. ', link('/backup/undo', 'Turn them on'))),
    stats,
    list,
    h('section.card.bk-help',
      cardHead('life-buoy', 'violet', 'Getting one file back'),
      h('p.muted.bk-card-lead', 'Use “Look inside” to find it. Then get it back in one of these ways:'),
      h('div.bk-tips',
        h('div.bk-tip-item', icon('monitor'), h('div', h('strong', 'On a Windows computer'), h('span.hint', 'Right-click the file or folder in the share and pick Properties → Previous Versions.'))),
        h('div.bk-tip-item', icon('laptop'), h('div', h('strong', 'On a Mac or Linux'), h('span.hint', 'Open the hidden .zfs/snapshot folder in the share.'))),
        h('div.bk-tip-item', icon('copy-plus'), h('div', h('strong', 'Or restore a copy'), h('span.hint', 'Restore the whole undo point as a copy and take what you need.'))))));
}

function dayLabel(created) {
  const d = new Date(created);
  const today = new Date();
  const y = new Date(); y.setDate(today.getDate() - 1);
  if (d.toDateString() === today.toDateString()) return 'Today';
  if (d.toDateString() === y.toDateString()) return 'Yesterday';
  return d.toLocaleDateString(undefined, { weekday: 'long', day: 'numeric', month: 'long' });
}

function when(s, day) {
  const d = new Date(s.created);
  return h('div.bk-when',
    day ? h('span.bk-day', day) : null,
    h('strong', ago(s.created)),
    h('span.hint', d.toLocaleString()));
}

function row(folder, s, newer, refresh, day, first, last) {
  return h('tr' + (first ? '.bk-first' : '') + (last ? '.bk-last' : '') + (day ? '.bk-newday' : ''),
    h('td.bk-when-cell', h('span.bk-rail', { 'aria-hidden': 'true' }), h('span.bk-node' + (s.automatic ? '' : '.hand'), { 'aria-hidden': 'true' }), when(s, day)),
    h('td', h('span.bk-kind' + (s.automatic ? '' : '.hand'), icon(s.automatic ? 'calendar-clock' : 'user'), s.automatic ? 'Scheduled' : 'Made by hand'),
      s.held ? h('span', ' ', pill('Kept', 'info')) : null),
    h('td.bk-holds', h('span', { title: 'Space only this undo point uses' }, bytes(s.used))),
    h('td', h('div.bk-row-actions',
      h('button.small', { type: 'button', onclick: action(() => browse(folder, s, '')) }, icon('eye'), 'Look inside'),
      h('button.small', { type: 'button', onclick: () => restoreCopy(folder, s, refresh) }, icon('copy-plus'), 'Restore as copy'),
      h('button.small.ghost', { type: 'button', onclick: action(() => rollback(folder, s, newer, refresh)) }, icon('rotate-ccw'), 'Roll back'),
      h('button.small.ghost.bk-remove', { type: 'button', disabled: s.held, title: s.held ? 'This undo point is kept and cannot be deleted' : null, onclick: action(async () => {
        if (!await confirmDialog({ title: 'Delete this undo point?', confirm: 'Delete', danger: true,
          text: `Older versions of files kept only in the undo point from ${new Date(s.created).toLocaleString()} are gone for good. Your current files are not touched.` })) return;
        await del('/api/backup/snapshots', { id: s.id });
        toast('Undo point deleted.');
        refresh();
      }) }, icon('trash-2'), 'Delete'))));
}

function restoreCopy(folder, s, refresh) {
  if (folder.is_pool) { toast('A whole pool cannot be copied this way. Open one of its folders instead.', 'error'); return; }
  const name = h('input', { name: 'name', placeholder: `${baseName(folder.id)}-restored-…`, autocapitalize: 'off' });
  modal({ title: 'Restore as a copy', body: [
    h('div.bk-mini-route',
      h('span.bk-mini-end', icon('history'), h('span', h('strong', 'Undo point'), h('span.hint', new Date(s.created).toLocaleString()))),
      h('span.bk-mini-arrow', icon('arrow-right')),
      h('span.bk-mini-end', icon('folder-plus'), h('span', h('strong', 'New folder'), h('span.hint', `next to ${folder.name}`)))),
    h('p', `A new folder appears next to ${folder.name}, holding the files as they were ${ago(s.created)}. Your current files are not touched.`),
    field('Name of the new folder (optional)', name, 'Share it to open it from your computer. Delete it when you are done.')],
  actions: [{ label: 'Make the copy', primary: true, onclick: async () => {
    const r = await post('/api/backup/snapshots/restore-copy', { id: s.id, name: name.value.trim() });
    toast(`Copy made in ${r.folder}.`);
    refresh();
  } }] });
}

async function rollback(folder, s, newer, refresh) {
  const n = newer.length;
  const ok = await confirmDialog({ title: `Roll ${folder.name} back?`, danger: true, confirm: 'Roll back', typeToConfirm: baseName(folder.id),
    text: `${folder.id} goes back to how it was ${ago(s.created)} (${new Date(s.created).toLocaleString()}). Every change since then is lost: new files disappear and changed files go back. `
      + (n ? `The ${n} newer undo point${n === 1 ? '' : 's'} ${n === 1 ? 'is' : 'are'} deleted too. ` : '')
      + 'If you only need some files, use “Restore as copy” instead.' });
  if (!ok) return;
  await post('/api/backup/snapshots/rollback', { id: s.id, confirm: baseName(folder.id) });
  toast(`${folder.name} is back to ${new Date(s.created).toLocaleString()}.`);
  refresh();
}

async function browse(folder, s, path) {
  const body = h('div.bk-browse', h('p.loading', h('span.spinner'), 'Loading…'));
  const dlg = modal({ title: `${folder.name}, ${ago(s.created)}`, wide: true, body });
  const show = async (p) => {
    let r;
    try { r = await get(`/api/backup/snapshots/browse?id=${encodeURIComponent(s.id)}&path=${encodeURIComponent(p)}`); } catch (err) {
      mount(body, h('div.notice.warn', h('p', err.message))); return;
    }
    if (!r.supported) {
      mount(body, h('div.notice.warn', h('p', r.message)),
        h('p.muted', `You can still look inside from a computer: in the share for ${folder.name}, open the hidden folder .zfs/snapshot/${s.name}. On Windows, use Properties → Previous Versions.`));
      return;
    }
    const crumbs = [h('button.link', { type: 'button', onclick: () => show('') }, icon('folder-open'), folder.name)];
    let acc = '';
    for (const part of r.path.split('/').filter(Boolean)) {
      acc += '/' + part;
      const to = acc;
      crumbs.push(h('span.bk-crumb-sep', icon('chevron-right')), h('button.link', { type: 'button', onclick: () => show(to) }, part));
    }
    mount(body,
      h('p.bk-crumbs', crumbs),
      r.entries.length ? h('ul.list.bk-files', r.entries.map((e) => h('li',
        e.dir ? h('button.link.bk-file', { type: 'button', onclick: () => show(e.path) }, h('span.bk-file-ico.dir', icon('folder')), e.name)
          : h('span.bk-file', h('span.bk-file-ico', icon('file')), e.name),
        h('span.grow'), e.dir ? h('span.bk-file-chev', icon('chevron-right')) : h('span.hint', bytes(e.size))))) : h('p.muted', 'This folder was empty.'),
      h('p.hint', `To copy a file back, open the share from a computer and go to the hidden folder ${r.hidden_folder}${r.path}.`));
  };
  await show(path);
  return dlg;
}
