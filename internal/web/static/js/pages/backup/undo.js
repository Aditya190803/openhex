// /backup/undo           every folder and how often it gets undo points
// /backup/undo/<folder>  one folder's undo points: take, look inside, restore, roll back
import { h, mount, get, post, put, del, modal, confirmDialog, toast, action, field, bytes, ago, pill, link, icon, notFound, card, list, notice, iconButton, openMenu } from '../../ui.js';
import { head, needPool, undoPath, baseName, buttonLink, scheduleText, emptyCard, infoRow } from './common.js';

export async function renderUndoList(el, ctx) {
  const data = await get('/api/backup/folders');
  const refresh = () => renderUndoList(el, ctx);
  const intro = 'An undo point remembers a folder exactly as it was. It takes almost no space until files change, and nobody can change it, not even ransomware.';
  if (!data.has_pools) { mount(el, head({ title: 'Undo points' }, intro), needPool('Undo points')); return; }
  if (!data.folders.length) {
    mount(el, head({ title: 'Undo points' }, intro),
      emptyCard({ icon: 'folder', title: 'No folders yet' }, 'Make a shared folder first. Then choose how often it gets undo points.', buttonLink('/shares', 'Go to shared folders', '.primary')));
    return;
  }
  const total = data.folders.length;
  const on = data.folders.filter((f) => f.protection.protected).length;
  const count = on === total ? `All ${total} folders and pools get undo points` : `${on} of ${total} folders and pools get undo points`;
  mount(el, head({ title: 'Undo points' }, intro),
    card({ title: 'Folders', sub: `${count}. Setting a pool covers every folder in it; a folder’s own setting adds to its pool’s.`, cls: 'bk-undo-card' },
      h('div.table-wrap', h('table.table.bk-folders',
        h('thead', h('tr', h('th', 'Folder'), h('th.bk-col-size', 'Size'), h('th', 'Undo points'), h('th', 'Status'), h('th.bk-col-go', h('span.sr-only', 'Open')))),
        h('tbody', data.folders.map((f) => folderRow(f, data.presets, refresh)))))));
}

function folderRow(f, presets, refresh) {
  const p = f.protection;
  const title = f.is_pool ? `${f.id} (whole pool)` : f.name;
  const go = link(undoPath(f.id), icon('chevron-right'));
  go.className = 'button ghost icon-btn';
  go.setAttribute('aria-label', `See undo points for ${title}`);
  return h('tr.bk-folder' + (p.protected ? '' : '.bk-off'),
    h('td.bk-cell-name',
      h('span.cell-media', h('span.bk-cell-icon', icon(f.is_pool ? 'database' : 'folder')),
        h('span.bk-cell-text', link(undoPath(f.id), title), h('span.bk-cell-sub', f.id)))),
    h('td.num.bk-col-size', bytes(f.used)),
    h('td.bk-cell-select', presetSelect(f, presets, refresh),
      p.preset === 'custom' ? h('span.bk-cell-sub.bk-custom', 'Has schedules made outside OpenHex. Picking a setting adds OpenHex’s own; the others stay.') : null),
    h('td.bk-cell-state', p.protected ? pill('Protected', 'ok') : pill('No undo points', 'warn')),
    h('td.bk-col-go', go));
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
  return sel;
}

export async function renderUndoFolder(el, ctx, folder) {
  let data;
  try { data = await get(`/api/backup/snapshots?folder=${encodeURIComponent(folder)}`); } catch (err) {
    if (err.status !== 404) throw err;
    notFound(el, { back: { href: '/backup/undo', label: 'Undo points' }, title: 'Folder not found', text: err.message });
    return;
  }
  const refresh = () => renderUndoFolder(el, ctx, folder);
  const f = data.folder;
  const snaps = data.snapshots;
  const takeNow = h('button.primary', { type: 'button', onclick: action(async () => {
    const r = await post('/api/backup/snapshots', { folder });
    toast(`Undo point ${r.name} made.`);
    refresh();
  }) }, icon('plus'), 'Make an undo point now');
  const n = snaps.length;
  const lead = f.protection.protected ? `${scheduleText(f.protection.summary)}.` : 'None are made on a schedule.';
  const top = head({ title: f.is_pool ? `${f.id} (whole pool)` : f.name, back: { href: '/backup/undo', label: 'Undo points' } },
    `${f.id}. ${lead}`, takeNow);
  top.querySelector('.page-head-name').append(f.protection.protected ? pill('On a schedule', 'ok') : pill('No schedule', 'warn'));
  const table = n
    ? h('div.table-wrap', h('table.table.bk-snaps',
      h('thead', h('tr', h('th', 'When'), h('th', 'Made'), h('th.num', 'Holds'), h('th.bk-col-actions', h('span.sr-only', 'Actions')))),
      h('tbody', snaps.map((s, i) => row(f, s, snaps.slice(0, i), refresh)))))
    : null;
  const pointsCard = n
    ? card({ title: 'Undo points', sub: `${n} ${n === 1 ? 'undo point' : 'undo points'}, the newest ${ago(snaps[0].created)}, using ${bytes(data.space)}`, cls: 'bk-snaps-card' }, table)
    : emptyCard({ icon: 'history', title: 'No undo points yet' }, f.protection.protected
      ? 'The first one is made at the next scheduled time. You can also make one now.'
      : 'Turn on a schedule on the Undo points page, or make one now.');
  const help = card({ title: 'Getting one file back', sub: 'Use Look inside to find it. Then get it back in one of these ways.', cls: 'bk-help-card' },
    list([
      infoRow({ media: 'monitor', title: 'On a Windows computer', sub: h('span', 'Right-click the file or folder in the share, pick Properties, then Previous Versions.'), cls: 'bk-wrap-row' }),
      infoRow({ media: 'laptop', title: 'On a Mac or Linux', sub: 'Open the hidden .zfs/snapshot folder in the share.', cls: 'bk-wrap-row' }),
      infoRow({ media: 'copy', title: 'Anywhere', sub: 'Restore the whole undo point as a copy and take what you need.', cls: 'bk-wrap-row' }),
    ], { dense: true }));
  const warn = f.protection.protected ? null
    : notice('warn', 'This folder gets no undo points on a schedule, so a mistake today can’t be undone tomorrow.',
      buttonLink('/backup/undo', 'Turn on undo points', '.sm'));
  mount(el, top, warn, h('div.bk-page', pointsCard, help));
}

// "Today, 07:00", "Yesterday, 00:00", "Friday 18 December, 00:00"
function whenLabel(created) {
  const d = new Date(created);
  const today = new Date();
  const y = new Date(); y.setDate(today.getDate() - 1);
  const time = d.toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' });
  if (d.toDateString() === today.toDateString()) return `Today, ${time}`;
  if (d.toDateString() === y.toDateString()) return `Yesterday, ${time}`;
  const sameYear = d.getFullYear() === today.getFullYear();
  return `${d.toLocaleDateString(undefined, { weekday: 'long', day: 'numeric', month: 'long', year: sameYear ? undefined : 'numeric' })}, ${time}`;
}

function row(folder, s, newer, refresh) {
  const remove = async () => {
    if (!await confirmDialog({ title: 'Delete this undo point?', confirm: 'Delete', danger: true,
      text: `Older versions of files kept only in the undo point from ${new Date(s.created).toLocaleString()} are gone for good. Your current files are not touched.` })) return;
    try {
      await del('/api/backup/snapshots', { id: s.id });
      toast('Undo point deleted.');
      refresh();
    } catch (err) { toast(err.message, 'error'); }
  };
  const back = async () => { try { await rollback(folder, s, newer, refresh); } catch (err) { toast(err.message, 'error'); } };
  const more = iconButton('ellipsis', `More for the undo point from ${whenLabel(s.created)}`, (e) => openMenu(e.currentTarget, [
    { label: 'Restore as copy', icon: 'copy-plus', onclick: () => restoreCopy(folder, s, refresh) },
    { label: 'Roll back', icon: 'rotate-ccw', onclick: back },
    'sep',
    s.held ? { label: 'Kept, can’t be deleted', icon: 'lock', onclick: () => toast('This undo point is kept and cannot be deleted.', 'info') }
      : { label: 'Delete', icon: 'trash-2', danger: true, onclick: remove },
  ]));
  more.setAttribute('aria-haspopup', 'menu');
  return h('tr.bk-snap',
    h('td.bk-cell-when', h('span.bk-cell-text', h('span.bk-cell-title', whenLabel(s.created)), h('span.bk-cell-sub', ago(s.created)))),
    h('td.bk-cell-kind', h('span.bk-kind', s.automatic ? 'On schedule' : 'By hand'), s.held ? pill('Kept', 'info') : null),
    h('td.num', h('span', { title: 'Space only this undo point uses' }, bytes(s.used))),
    h('td.bk-col-actions', h('div.bk-row-actions',
      h('button.sm', { type: 'button', onclick: action(() => browse(folder, s, '')) }, 'Look inside'),
      more)));
}

function restoreCopy(folder, s, refresh) {
  if (folder.is_pool) { toast('A whole pool cannot be copied this way. Open one of its folders instead.', 'error'); return; }
  const name = h('input', { name: 'name', placeholder: `${baseName(folder.id)}-restored-…`, autocapitalize: 'off' });
  modal({ title: 'Restore as a copy', body: [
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
      mount(body, notice('warn', err.message)); return;
    }
    if (!r.supported) {
      mount(body, notice('warn', r.message),
        h('p.muted', `You can still look inside from a computer: in the share for ${folder.name}, open the hidden folder .zfs/snapshot/${s.name}. On Windows, use Properties → Previous Versions.`));
      return;
    }
    const crumbs = [h('button.link', { type: 'button', onclick: () => show('') }, folder.name)];
    let acc = '';
    for (const part of r.path.split('/').filter(Boolean)) {
      acc += '/' + part;
      const to = acc;
      crumbs.push(h('span.bk-crumb-sep', { 'aria-hidden': 'true' }, '/'), h('button.link', { type: 'button', onclick: () => show(to) }, part));
    }
    mount(body,
      h('p.bk-crumbs', crumbs),
      r.entries.length ? h('ul.list.dense.bk-files', r.entries.map((e) => h('li',
        e.dir ? h('button.link.bk-file', { type: 'button', onclick: () => show(e.path) }, icon('folder'), e.name)
          : h('span.bk-file', icon('file'), e.name),
        h('span.bk-file-meta', e.dir ? 'Folder' : bytes(e.size))))) : h('p.muted', 'This folder was empty.'),
      h('p.hint.bk-browse-note', `To copy a file back, open the share from a computer and go to the hidden folder ${r.hidden_folder}${r.path}.`));
  };
  await show(path);
  return dlg;
}
