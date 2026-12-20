// /backup/import: bring files over from an old NAS, a computer, another
// TrueNAS or a USB disk, into a new folder.
import { h, mount, get, post, del, toast, action, field, followJob, link, pill, bytes, ago, empty, confirmDialog, icon } from '../../ui.js';
import { head, needPool, pairDialog, keyDialog, baseName, tile, cardHead, sectionHead, buttonLink } from './common.js';
import { summary } from './plans.js';

const sources = [
  ['rsync-module', 'Another NAS (Synology, QNAP, an old server…)', 'Copies a shared folder from a box that has its “rsync” service turned on.', 'server', 'accent'],
  ['rsync-ssh', 'A computer or server over SSH', 'Copies a folder from a Mac, a Linux computer or a server you can sign in to with a key.', 'laptop', 'violet'],
  ['truenas', 'Another TrueNAS', 'Copies a whole folder with its undo points, the fastest way between two TrueNAS boxes.', 'hard-drive', 'teal'],
  ['smb', 'A Windows or Mac shared folder', 'Copy from your computer into a share on this NAS.', 'folder-sync', 'accent'],
  ['usb', 'A USB disk', 'Disks with your files from another computer or NAS.', 'usb', 'violet'],
];
const sourceOf = Object.fromEntries(sources.map((x) => [x[0], x]));

export async function renderImport(el, ctx) {
  const data = await get('/api/backup/imports');
  const refresh = () => renderImport(el, ctx);
  const top = head({ title: 'Bring files over', icon: 'folder-input', tone: 'teal' }, 'Copy everything from your old storage into a new folder on this NAS. The old copy is not changed.');
  if (!data.pools.length) { mount(el, top, needPool('Bringing files over')); return; }

  const pick = h('div.bk-sources', { role: 'radiogroup', 'aria-label': 'Where are your files now?' }, sources.map(([id, title, text, ic, tone], i) => h('label.bk-source',
    h('input', { type: 'radio', name: 'source', value: id, checked: i === 0 }),
    h('span.bk-source-check', { 'aria-hidden': 'true' }, icon('check')),
    tile(ic, tone, true),
    h('strong', title), h('span.hint', text))));
  const detail = h('div.stack.bk-detail');
  const draw = () => fillSource(detail, pick.querySelector('input:checked').value, data, refresh);
  pick.addEventListener('change', draw);
  draw();

  mount(el, top,
    h('section.card.bk-pickcard', h('div.card-head', h('div.card-title', h('span.bk-step-num', '1'), h('h2', 'Where are your files now?'))), pick),
    h('section.card.bk-detailcard', detail),
    sectionHead('Copies so far', data.imports.length ? `${data.imports.length} cop${data.imports.length === 1 ? 'y' : 'ies'}` : null),
    data.imports.length ? h('div.stack', data.imports.map((i) => importCard(i, refresh)))
      : empty({ icon: 'folder-input', title: 'Nothing brought over yet' }, 'Pick where your files are, above.'));
}

// The header of the detail card for one source.
function sourceHead(source, title) {
  const [, , , ic, tone] = sourceOf[source];
  return h('div.card-head', h('div.card-title', h('span.bk-step-num', '2'), tile(ic, tone), h('h2', title)));
}

function destination(data) {
  const pool = h('select', { name: 'pool' }, data.pools.map((p) => h('option', { value: p }, p)));
  const name = h('input', { name: 'folder_name', required: true, placeholder: 'Old NAS photos' });
  return { pool, name, nodes: [h('fieldset.bk-fieldset', h('legend', 'Into this NAS'),
    h('div.bk-grid2', field('Into pool', pool), field('Name of the new folder', name, 'A new folder is made for the files.')))] };
}

function connectionPicker(data, refresh, purpose) {
  const sel = h('select', { name: 'connection' },
    data.connections.length ? data.connections.map((c) => h('option', { value: String(c.id) }, `${c.name}${c.host ? ' (' + c.host + ')' : ''}`))
      : h('option', { value: '' }, 'Nothing paired yet'));
  const pairBtn = purpose === 'truenas'
    ? h('button.small', { type: 'button', onclick: () => pairDialog(refresh, 'Sign in to the other TrueNAS once so this NAS can copy from it.') }, icon('link'), 'Pair with it')
    : h('button.small', { type: 'button', onclick: action(() => keyDialog(refresh, 'computer')) }, icon('plus'), 'Add a computer');
  return { sel, node: h('div.bk-from', field('From', sel), pairBtn) };
}

function fillSource(box, source, data, refresh) {
  if (source === 'smb') {
    mount(box, sourceHead(source, 'From a Windows or Mac shared folder'),
      h('p.muted', 'TrueNAS cannot pull files from a Windows or Mac share by itself. The easy way is to copy them through your computer:'),
      h('ol.bk-steps.bk-steps-row',
        h('li', h('strong', 'Make a folder'), h('span.hint', 'Make a shared folder on this NAS for the files.')),
        h('li', h('strong', 'Open both'), h('span.hint', 'On your computer, open both the old share and the new one.')),
        h('li', h('strong', 'Drag across'), h('span.hint', 'Drag everything across. Big copies can take a few hours; leave the computer on.'))),
      h('div.bk-footnote', icon('lightbulb'), h('span', 'If the old box is a NAS with rsync (most Synology and QNAP boxes have it), pick “Another NAS” instead: it copies directly and is faster.')),
      h('div.bk-form-foot', h('span.grow'), buttonLink('/shares', 'folder-plus', 'Make a shared folder', '.primary')));
    return;
  }
  if (source === 'usb') {
    mount(box, sourceHead(source, 'From a USB disk'), h('p.loading', h('span.spinner'), 'Looking for disks…'));
    get('/api/backup/imports/usb').then((u) => {
      mount(box, sourceHead(source, 'From a USB disk'),
        h('div.notice.warn', icon('triangle-alert'), h('p', u.message)),
        u.disks.length ? [h('h3.bk-subhead', 'Disks this NAS sees that are not in use:'),
          h('ul.list.bk-rows', u.disks.map((d) => h('li', tile(d.usb ? 'usb' : 'hard-drive', 'muted'),
            h('div.bk-row-main', h('strong', d.name), h('span.hint', `${bytes(d.size)}${d.model ? ', ' + d.model : ''}`)), d.usb ? pill('USB', 'info') : null)))] : null,
        h('h3.bk-subhead', 'What you can do'),
        h('ul.bk-points',
          h('li', h('span.bk-point-ico', icon('layers')), h('span', 'If the disk came from another TrueNAS or ZFS system, bring it back as a pool: ', link('/storage', 'Storage → Bring back a pool'), '.')),
          h('li', h('span.bk-point-ico', icon('laptop')), h('span', 'Otherwise, plug it into a computer and copy the files into a shared folder on this NAS.'))),
        h('div.bk-footnote.warn', icon('triangle-alert'), h('span', 'Do not set up a USB disk with your files as a new pool: that erases it.')));
    }).catch((err) => mount(box, sourceHead(source, 'From a USB disk'), h('div.notice.warn', h('p', err.message))));
    return;
  }
  const dest = destination(data);
  const form = h('form.stack.bk-form', { autocomplete: 'off' });
  let read;
  if (source === 'rsync-module') {
    const host = h('input', { name: 'host', placeholder: '192.168.1.30', autocapitalize: 'off' });
    const module = h('input', { name: 'module', placeholder: 'photos', autocapitalize: 'off' });
    form.append(sourceHead(source, 'From another NAS'),
      h('p.muted', 'On the old box, turn on its rsync service (Synology: File Services → rsync; QNAP: Hybrid Backup Sync → Rsync server) and allow this NAS. The shared folder name is the “module”.'),
      h('fieldset.bk-fieldset', h('legend', 'From the old box'), h('div.bk-grid2', field('Address of the old box', host), field('Shared folder (module) name', module))), ...dest.nodes);
    read = () => ({ source, host: host.value.trim(), module: module.value.trim() });
  } else if (source === 'rsync-ssh') {
    const conn = connectionPicker(data, refresh, 'computer');
    const rpath = h('input', { name: 'remote_path', placeholder: '/Users/sam/Pictures', autocapitalize: 'off' });
    form.append(sourceHead(source, 'From a computer over SSH'),
      h('p.muted', 'Turn on Remote Login (Mac) or SSH (Linux) on the computer, then add it here with a key.'),
      h('fieldset.bk-fieldset', h('legend', 'From the computer'), conn.node, field('Folder on that computer', rpath, 'The full path, starting with /.')), ...dest.nodes);
    read = () => ({ source, connection: Number(conn.sel.value) || 0, remote_path: rpath.value.trim() });
  } else {
    const conn = connectionPicker(data, refresh, 'truenas');
    const remote = h('select', { name: 'remote_dataset' }, h('option', { value: '' }, 'Pick the box first'));
    const look = async () => {
      if (!conn.sel.value) return;
      remote.replaceChildren(h('option', { value: '' }, 'Looking…'));
      try {
        const r = await get(`/api/backup/connections/${conn.sel.value}/datasets`);
        const list = r.folders.length ? r.folders : r.all;
        remote.replaceChildren(...list.map((d) => h('option', { value: d }, d)));
        if (!dest.name.value && list[0]) dest.name.value = baseName(list[0]);
      } catch (err) { remote.replaceChildren(h('option', { value: '' }, err.message)); }
    };
    conn.sel.addEventListener('change', look);
    remote.addEventListener('change', () => { dest.name.value = baseName(remote.value); });
    form.append(sourceHead(source, 'From another TrueNAS'),
      h('fieldset.bk-fieldset', h('legend', 'From the other TrueNAS'), conn.node, field('Folder there', remote)), ...dest.nodes);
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
  }) }, icon('play'), 'Start copying');
  form.append(h('div.bk-form-foot', h('span.hint', icon('shield-check'), 'The old copy is not changed.'), h('span.grow'), go));
  mount(box, form);
}

const stateTone = { never: ['Not run yet', 'muted'], running: ['Copying', 'info'], done: ['Done', 'ok'], failed: ['Stopped', 'warn'] };

function importCard(i, refresh) {
  const [label, tone] = stateTone[i.state] || [i.state, 'muted'];
  const tileTone = { ok: 'ok', warn: 'warn' }[tone] || 'teal';
  return h('section.card.bk-plan',
    h('div.bk-plan-head',
      tile('folder-input', tileTone),
      h('div.bk-plan-title', h('h3.bk-title', i.title), h('span.hint', i.kind === 'truenas' ? 'TrueNAS copy' : 'rsync copy')),
      pill(label, tone)),
    i.error ? h('div.notice.warn', h('p', i.error)) : null,
    h('div.bk-route',
      h('div.bk-end', tile(i.kind === 'truenas' ? 'hard-drive' : 'server', 'violet'),
        h('div.bk-end-text', h('span.bk-end-label', 'From'), h('strong.bk-end-value', i.from || '–'))),
      h('div.bk-arrow', { 'aria-hidden': 'true' }, h('span.bk-arrow-line'), h('span.bk-arrow-head', icon('arrow-right'))),
      h('div.bk-end', tile('folder', 'accent'),
        h('div.bk-end-text', h('span.bk-end-label', 'Into'), h('strong.bk-end-value', i.folder), h('span.hint', 'on this NAS')))),
    h('dl.bk-stats',
      h('dt', icon('database'), 'Size'), h('dd', bytes(i.size)),
      h('dt', icon('clock'), 'Finished'), h('dd', i.finished ? ago(i.finished) : '–')),
    h('div.bk-buttons',
      h('button.small.primary', { type: 'button', disabled: i.state === 'running', onclick: action(async () => {
        const r = await post(`/api/backup/imports/${i.kind}/${i.id}/run`);
        try { await followJob(r, 'Copying again…'); toast('Copied. Only what changed was sent.'); } finally { refresh(); }
      }) }, icon(i.state === 'failed' ? 'rotate-cw' : 'refresh-cw'), i.state === 'failed' ? 'Try again' : 'Copy again'),
      h('span.grow'),
      h('button.small.ghost.bk-remove', { type: 'button', onclick: action(async () => {
        if (!await confirmDialog({ title: 'Remove from this list?', confirm: 'Remove', text: `The files in ${i.folder} stay. Only this copy job is removed.` })) return;
        await del(`/api/backup/imports/${i.kind}/${i.id}`);
        refresh();
      }) }, icon('trash-2'), 'Remove')));
}
