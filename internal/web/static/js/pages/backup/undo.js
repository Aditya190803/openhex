// /backup/undo           every folder and how often it gets undo points
// /backup/undo/<folder>  one folder's undo points: take, look inside, restore, roll back
import { h, mount, get, post, put, del, modal, confirmDialog, toast, action, field, bytes, ago, pill, link, empty } from '../../ui.js';
import { head, needPool, undoPath, baseName } from './common.js';

export async function renderUndoList(el, ctx) {
  const data = await get('/api/backup/folders');
  const refresh = () => renderUndoList(el, ctx);
  const top = head('Undo points', 'An undo point remembers a folder exactly as it was. It takes almost no space until files change, and nobody can change it, not even ransomware.');
  if (!data.has_pools) { mount(el, top, needPool('Undo points')); return; }
  if (!data.folders.length) { mount(el, top, empty('No folders yet', 'Make a shared folder first.', link('/shares', h('span.button.primary', 'Shared folders')))); return; }
  mount(el, top,
    h('p.notice', 'Setting a pool covers every folder in it. A folder’s own setting adds to its pool’s.'),
    h('div.stack', data.folders.map((f) => folderCard(f, data.presets, refresh))));
}

function folderCard(f, presets, refresh) {
  const p = f.protection;
  return h('section.card.bk-folder',
    h('div.row.spread',
      h('div', h('h3.bk-title', f.is_pool ? `${f.id} (whole pool)` : f.name), h('span.hint', `${f.id}, ${bytes(f.used)}`)),
      p.protected ? pill('Protected', 'ok') : pill('No undo points', 'warn')),
    h('p', p.summary),
    p.preset === 'custom' ? h('p.hint', 'This folder has schedules made outside OpenHex. Picking a setting here adds OpenHex’s own; the others stay.') : null,
    h('div.row.bk-buttons',
      presetSelect(f, presets, refresh),
      h('span.grow'),
      link(undoPath(f.id), h('span.button.small', 'See undo points'))));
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
  return h('label.bk-inline', h('span', 'Undo points: '), sel);
}

export async function renderUndoFolder(el, ctx, folder) {
  let data;
  try { data = await get(`/api/backup/snapshots?folder=${encodeURIComponent(folder)}`); } catch (err) {
    if (err.status !== 404) throw err;
    mount(el, head('Undo points'), empty('Folder not found', err.message, link('/backup/undo', h('span.button', 'All folders'))));
    return;
  }
  const refresh = () => renderUndoFolder(el, ctx, folder);
  const f = data.folder;
  const takeNow = h('button.primary', { type: 'button', onclick: action(async () => {
    const r = await post('/api/backup/snapshots', { folder });
    toast(`Undo point ${r.name} made.`);
    refresh();
  }) }, 'Make an undo point now');
  const top = head(f.is_pool ? `${f.id} (whole pool)` : f.name,
    `${f.protection.summary}. Undo points use ${bytes(data.space)} in total.`, takeNow);
  const list = data.snapshots.length
    ? h('div.bk-table', h('table.table',
      h('thead', h('tr', h('th', 'When'), h('th', 'Kind'), h('th', 'Holds'), h('th', h('span.muted', 'Actions')))),
      h('tbody', data.snapshots.map((s, i) => row(f, s, data.snapshots.slice(0, i), refresh)))))
    : empty('No undo points yet', f.protection.protected
      ? 'The first one is made at the next scheduled time. You can also make one now.'
      : 'Turn on a schedule or make one now.');
  mount(el, top,
    f.protection.protected ? null : h('p.notice.warn', 'This folder gets no undo points on a schedule. ', link('/backup/undo', 'Turn them on')),
    list,
    h('section.card.bk-help',
      h('h3', 'Getting one file back'),
      h('p.muted', 'Use “Look inside” to find it. Then, on a Windows computer, right-click the file or folder in the share and pick Properties → Previous Versions. On a Mac or Linux, open the hidden .zfs/snapshot folder in the share. Or restore the whole undo point as a copy and take what you need.')));
}

function when(s) {
  const d = new Date(s.created);
  return h('div', h('strong', ago(s.created)), h('br'), h('span.hint', d.toLocaleString()));
}

function row(folder, s, newer, refresh) {
  return h('tr',
    h('td', when(s)),
    h('td', s.automatic ? 'Scheduled' : 'Made by hand', s.held ? h('span', ' ', pill('Kept', 'info')) : null),
    h('td', h('span', { title: 'Space only this undo point uses' }, bytes(s.used))),
    h('td', h('div.bk-row-actions',
      h('button.small', { type: 'button', onclick: action(() => browse(folder, s, '')) }, 'Look inside'),
      h('button.small', { type: 'button', onclick: () => restoreCopy(folder, s, refresh) }, 'Restore as copy'),
      h('button.small', { type: 'button', onclick: action(() => rollback(folder, s, newer, refresh)) }, 'Roll back'),
      h('button.small.danger', { type: 'button', disabled: s.held, onclick: action(async () => {
        if (!await confirmDialog({ title: 'Delete this undo point?', confirm: 'Delete', danger: true,
          text: `Older versions of files kept only in the undo point from ${new Date(s.created).toLocaleString()} are gone for good. Your current files are not touched.` })) return;
        await del('/api/backup/snapshots', { id: s.id });
        toast('Undo point deleted.');
        refresh();
      }) }, 'Delete'))));
}

function restoreCopy(folder, s, refresh) {
  if (folder.is_pool) { toast('A whole pool cannot be copied this way. Open one of its folders instead.', 'error'); return; }
  const name = h('input', { name: 'name', placeholder: `${baseName(folder.id)}-restored-…`, autocapitalize: 'off' });
  modal({ title: 'Restore as a copy', body: [
    h('p', `A new folder appears next to ${folder.name}, holding the files as they were ${ago(s.created)}. Your current files are not touched.`),
    field('Name of the new folder (optional)', name, 'Share it to open it from your computer. Delete it when you are done.')],
  actions: [{ label: 'Make the copy', primary: true, onclick: async () => {
    const r = await post('/api/backup/snapshots/restore-copy', { id: s.id, name: name.value.trim() });
    toast(`Copy made: ${r.folder}`);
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
  const body = h('div.bk-browse', h('p', 'Loading…'));
  const dlg = modal({ title: `${folder.name}, ${ago(s.created)}`, wide: true, body });
  const show = async (p) => {
    let r;
    try { r = await get(`/api/backup/snapshots/browse?id=${encodeURIComponent(s.id)}&path=${encodeURIComponent(p)}`); } catch (err) {
      mount(body, h('p.notice.warn', err.message)); return;
    }
    if (!r.supported) {
      mount(body, h('p.notice.warn', r.message),
        h('p.muted', `You can still look inside from a computer: in the share for ${folder.name}, open the hidden folder .zfs/snapshot/${s.name}. On Windows, use Properties → Previous Versions.`));
      return;
    }
    const crumbs = [h('button.link', { type: 'button', onclick: () => show('') }, folder.name)];
    let acc = '';
    for (const part of r.path.split('/').filter(Boolean)) {
      acc += '/' + part;
      const to = acc;
      crumbs.push(' / ', h('button.link', { type: 'button', onclick: () => show(to) }, part));
    }
    mount(body,
      h('p.bk-crumbs', crumbs),
      r.entries.length ? h('ul.list.bk-files', r.entries.map((e) => h('li',
        e.dir ? h('button.link', { type: 'button', onclick: () => show(e.path) }, `📁 ${e.name}`) : h('span', `📄 ${e.name}`),
        h('span.grow'), e.dir ? null : h('span.hint', bytes(e.size))))) : h('p.muted', 'This folder was empty.'),
      h('p.hint', `To copy a file back, open the share from a computer and go to the hidden folder ${r.hidden_folder}${r.path}.`));
  };
  await show(path);
  return dlg;
}
