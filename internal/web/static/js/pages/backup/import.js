// /backup/import: bring files over from an old NAS, a computer, another
// TrueNAS or a USB disk, into a new folder.
import { h, mount, get, post, del, toast, action, field, followJob, link, pill, bytes, ago, empty, confirmDialog, card, icon, notice, list } from '../../ui.js';
import { head, needPool, pairDialog, keyDialog, baseName, buttonLink, jobRow, infoRow } from './common.js';
import { summary } from './plans.js';

const sourceIcons = { 'rsync-module': 'server', 'rsync-ssh': 'laptop', truenas: 'database', smb: 'folder-sync', usb: 'usb' };
const sources = [
  ['rsync-module', 'Another NAS', 'A Synology, QNAP or old server with its “rsync” service turned on.', 'From another NAS'],
  ['rsync-ssh', 'A computer or server over SSH', 'A Mac, a Linux computer or a server you can sign in to with a key.', 'From a computer over SSH'],
  ['truenas', 'Another TrueNAS', 'Copies a whole folder with its undo points, the fastest way between two TrueNAS boxes.', 'From another TrueNAS'],
  ['smb', 'A Windows or Mac shared folder', 'Copied through your computer into a share on this NAS.', 'From a Windows or Mac shared folder'],
  ['usb', 'A USB disk', 'A disk with your files from another computer or NAS.', 'From a USB disk'],
];
const sourceOf = Object.fromEntries(sources.map((x) => [x[0], x]));

export async function renderImport(el, ctx) {
  const data = await get('/api/backup/imports');
  const refresh = () => renderImport(el, ctx);
  const top = head({ title: 'Bring files over' }, 'Copy everything from your old storage into a new folder on this NAS. The old copy is not changed.');
  if (!data.pools.length) { mount(el, top, needPool('Bringing files over')); return; }

  const pick = h('fieldset.bk-sources', h('legend.sr-only', 'Where are your files now?'),
    sources.map(([id, title, text], i) => h('label.bk-source',
      h('span.list-media', icon(sourceIcons[id])),
      h('span.list-text', h('span.list-title', title), h('span.list-sub.wrap', text)),
      h('input', { type: 'radio', name: 'source', value: id, checked: i === 0 }))));
  const detailTitle = h('h2');
  const detailBody = h('div.card-body.bk-detail');
  const detailFoot = h('div.card-foot');
  const detail = h('section.card.bk-detail-card', h('div.card-head', h('div.card-head-text', detailTitle)), detailBody, detailFoot);
  const draw = () => {
    const id = pick.querySelector('input:checked').value;
    detailTitle.textContent = sourceOf[id][3];
    detail.setAttribute('aria-label', sourceOf[id][3]);
    fillSource(detailBody, detailFoot, id, data, refresh);
  };
  pick.addEventListener('change', draw);
  draw();

  const n = data.imports.length;
  mount(el, top,
    h('div.bk-page',
      h('div.bk-import',
        card({ title: 'Where are your files now?', sub: 'Pick one. The copy goes into a new folder.', cls: 'bk-sources-card' }, h('div.flush', pick)),
        detail),
      card({ title: 'Copies so far', sub: n ? `${n} ${n === 1 ? 'copy' : 'copies'}` : null, cls: 'bk-plans-card' },
        n ? list(data.imports.map((i) => importCard(i, refresh)), { cls: 'bk-plans' })
          : empty({ icon: 'folder-input', title: 'Nothing brought over yet' }, 'Pick where your files are and start copying.'))));
}

function destination(data) {
  const pool = h('select', { name: 'pool' }, data.pools.map((p) => h('option', { value: p }, p)));
  const name = h('input', { name: 'folder_name', required: true, placeholder: 'Old NAS photos' });
  return { pool, name, nodes: [h('h3.bk-subhead', 'Into this NAS'),
    h('div.bk-grid2', field('Into pool', pool), field('Name of the new folder', name, 'A new folder is made for the files.'))] };
}

function connectionPicker(data, refresh, purpose) {
  const sel = h('select', { name: 'connection' },
    data.connections.length ? data.connections.map((c) => h('option', { value: String(c.id) }, `${c.name}${c.host ? ' (' + c.host + ')' : ''}`))
      : h('option', { value: '' }, 'Nothing paired yet'));
  const pairBtn = purpose === 'truenas'
    ? h('button', { type: 'button', onclick: () => pairDialog(refresh, 'Sign in to the other TrueNAS once so this NAS can copy from it.') }, 'Pair with it')
    : h('button', { type: 'button', onclick: action(() => keyDialog(refresh, 'computer')) }, 'Add a computer');
  return { sel, node: h('div.bk-from', field('From', sel), pairBtn) };
}

function fillSource(box, foot, source, data, refresh) {
  foot.hidden = false;
  if (source === 'smb') {
    mount(box,
      h('p.bk-text', 'TrueNAS cannot pull files from a Windows or Mac share by itself. The easy way is to copy them through your computer:'),
      h('ol.bk-steps',
        h('li', 'Make a shared folder on this NAS for the files.'),
        h('li', 'On your computer, open both the old share and the new one.'),
        h('li', 'Drag everything across. Big copies can take a few hours; leave the computer on.')),
      h('p.hint', 'If the old box is a NAS with rsync (most Synology and QNAP boxes have it), pick Another NAS instead: it copies directly and is faster.'));
    mount(foot, buttonLink('/shares', 'Make a shared folder', '.primary'));
    return;
  }
  if (source === 'usb') {
    foot.hidden = true;
    mount(box, h('p.loading', h('span.spinner'), 'Looking for disks…'));
    get('/api/backup/imports/usb').then((u) => {
      mount(box,
        notice('warn', u.message),
        u.disks.length ? [h('h3.bk-subhead', 'Disks this NAS sees that are not in use'),
          h('ul.list.dense.bk-inset', u.disks.map((d) => infoRow({ media: 'hard-drive', title: d.name,
            sub: `${d.usb ? 'USB disk, ' : ''}${bytes(d.size)}${d.model ? ', ' + d.model : ''}` })))] : null,
        h('h3.bk-subhead', 'What you can do'),
        h('ul.bk-points',
          h('li', 'If the disk came from another TrueNAS or ZFS system, bring it back as a pool on the ', link('/storage', 'Storage'), ' page.'),
          h('li', 'Otherwise, plug it into a computer and copy the files into a shared folder on this NAS.'),
          h('li', h('strong', 'Do not set up a USB disk with your files as a new pool: '), 'that erases it.')));
    }).catch((err) => mount(box, notice('warn', err.message)));
    return;
  }
  const dest = destination(data);
  const form = h('form.bk-form', { autocomplete: 'off' });
  let read;
  if (source === 'rsync-module') {
    const host = h('input', { name: 'host', placeholder: '192.168.1.30', autocapitalize: 'off' });
    const module = h('input', { name: 'module', placeholder: 'photos', autocapitalize: 'off' });
    form.append(
      h('p.bk-text', 'On the old box, turn on its rsync service and allow this NAS. On a Synology it is under File Services, rsync; on a QNAP under Hybrid Backup Sync, Rsync server. The shared folder name is the “module”.'),
      h('h3.bk-subhead', 'From the old box'), h('div.bk-grid2', field('Address of the old box', host), field('Shared folder (module) name', module)), ...dest.nodes);
    read = () => ({ source, host: host.value.trim(), module: module.value.trim() });
  } else if (source === 'rsync-ssh') {
    const conn = connectionPicker(data, refresh, 'computer');
    const rpath = h('input', { name: 'remote_path', placeholder: '/Users/sam/Pictures', autocapitalize: 'off' });
    form.append(
      h('p.bk-text', 'Turn on Remote Login (Mac) or SSH (Linux) on the computer, then add it here with a key.'),
      h('h3.bk-subhead', 'From the computer'), conn.node, field('Folder on that computer', rpath, 'The full path, starting with /.'), ...dest.nodes);
    read = () => ({ source, connection: Number(conn.sel.value) || 0, remote_path: rpath.value.trim() });
  } else {
    const conn = connectionPicker(data, refresh, 'truenas');
    const remote = h('select', { name: 'remote_dataset' }, h('option', { value: '' }, 'Pick the box first'));
    const look = async () => {
      if (!conn.sel.value) return;
      remote.replaceChildren(h('option', { value: '' }, 'Looking…'));
      try {
        const r = await get(`/api/backup/connections/${conn.sel.value}/datasets`);
        const items = r.folders.length ? r.folders : r.all;
        remote.replaceChildren(...items.map((d) => h('option', { value: d }, d)));
        if (!dest.name.value && items[0]) dest.name.value = baseName(items[0]);
      } catch (err) { remote.replaceChildren(h('option', { value: '' }, err.message)); }
    };
    conn.sel.addEventListener('change', look);
    remote.addEventListener('change', () => { dest.name.value = baseName(remote.value); });
    form.append(h('h3.bk-subhead.bk-first', 'From the other TrueNAS'), conn.node, field('Folder there', remote), ...dest.nodes);
    read = () => ({ source, connection: Number(conn.sel.value) || 0, remote_dataset: remote.value });
    look();
  }
  const go = h('button.primary', { type: 'button', onclick: action(async () => {
    const body = { ...read(), pool: dest.pool.value, folder_name: dest.name.value.trim() };
    const r = await post('/api/backup/imports', body);
    try {
      await followJob(r, 'Bringing files over…');
      const after = await get('/api/backup/imports').catch(() => null);
      const item = after && after.imports.find((i) => i.kind === r.kind && i.id === r.id);
      summary('Files brought over', `Everything is in ${r.folder}${item ? `, ${bytes(item.size)}` : ''}. Share the folder to open it from your computers.`);
    } catch (err) {
      toast(`The copy stopped: ${err.message}`, 'error');
    }
    refresh();
  }) }, 'Start copying');
  mount(foot, h('span.grow', 'The old copy is not changed.'), go);
  mount(box, form);
}

const stateTone = { never: ['Not run yet', 'muted'], running: ['Copying', 'info'], done: ['Done', 'ok'], failed: ['Stopped', 'warn'] };

function importCard(i, refresh) {
  const [label, tone] = stateTone[i.state] || [i.state, 'muted'];
  const how = i.kind === 'truenas' ? 'TrueNAS replication' : 'rsync';
  const again = h('button.sm', { type: 'button', disabled: i.state === 'running', onclick: action(async () => {
    const r = await post(`/api/backup/imports/${i.kind}/${i.id}/run`);
    try { await followJob(r, 'Copying again…'); toast('Copied again. Only what changed was sent.'); } finally { refresh(); }
  }) }, i.state === 'failed' ? 'Try again' : 'Copy again');
  const remove = async () => {
    if (!await confirmDialog({ title: 'Remove from this list?', confirm: 'Remove', text: `The files in ${i.folder} stay. Only this copy job is removed.` })) return;
    try {
      await del(`/api/backup/imports/${i.kind}/${i.id}`);
      toast('Removed from the list.');
      refresh();
    } catch (err) { toast(err.message, 'error'); }
  };
  return jobRow({ kind: 'import', name: i.title,
    sentence: `Copies from ${i.from || 'an old box'} into ${i.folder} on this NAS, using ${how}.`,
    facts: `${bytes(i.size)}${i.finished ? `, finished ${ago(i.finished)}` : ''}`,
    badge: pill(label, tone), warning: i.error || null, button: again,
    menu: [{ label: 'Remove from list', icon: 'trash-2', danger: true, onclick: remove }] });
}
