// /shares/<name>[/<sub>...]: one shared folder, its details and its files.
// The file browser (files.js) lists, previews, downloads and uploads files
// and makes folders; TrueNAS's API cannot rename, move or delete files.
import { h, mount, get, link, go, modal, action, bytes, empty, icon } from '../../ui.js';
import { enc, folderPath, sharePills, spaceBlock, whoLine, connectPanel, copyButton } from './common.js';
import { renderFiles } from './files.js';
import { editDialog, stopDialog, deleteDialog, nfsDialog } from './dialogs.js';

export async function renderFolder(el, ctx, name, rest) {
  const rel = rest.join('/');
  let info;
  try {
    info = await get(`/api/shares/${enc(name)}`);
  } catch (err) {
    if (err.status === 404) {
      mount(el, backLink(), h('h1', 'Not found'), empty({ icon: 'folder', title: `There is no shared folder called ${name}` }, 'It may have been renamed or deleted.',
        link('/shares', h('span.button', icon('arrow-left'), 'Back to Shared folders'))));
      return;
    }
    throw err;
  }
  const s = info.share;
  const reload = () => renderFolder(el, ctx, s.name, rest);
  const afterEdit = (v) => { if (v && v.name && v.name !== s.name) go(folderPath(v.name)); else reload(); };
  const gone = () => go('/shares');

  const head = h('div.page-head.sh-head',
    h('div.sh-head-main',
      backLink(),
      h('div.sh-head-title',
        h('span.sh-folder-tile.sh-folder-big', icon(s.time_machine ? 'history' : 'folder')),
        h('div',
          h('div.row.sh-title-row', h('h1', s.name), sharePills(s)),
          h('p.muted', s.description || `On pool ${s.pool}`)))),
    h('div.actions',
      h('button', { type: 'button', onclick: action(() => connectDialog(s)) }, icon('monitor-smartphone'), 'How to connect'),
      h('button.primary', { type: 'button', onclick: action(() => editDialog(s, null, afterEdit)) }, icon('pencil'), 'Edit')));

  const nfsOn = s.nfs && s.nfs.enabled;
  const facts = h('div.sh-facts',
    h('section.card.sh-fact',
      factHead('hard-drive', 'accent', 'Space'),
      spaceBlock(s)),
    h('section.card.sh-fact',
      factHead('users', 'violet', 'Who can use it'),
      whoLine(s.access),
      s.readonly ? h('p.hint.sh-fact-note', icon('lock'), 'Read-only for everyone over the network.') : null),
    h('section.card.sh-fact',
      factHead('server', 'teal', 'On the NAS'),
      h('div.sh-path-chip', h('code', s.path), copyButton(s.path)),
      h('div.sh-fact-foot',
        h('span.sh-nfs-state', h('span.dot' + (nfsOn ? '.ok' : '')), nfsOn ? 'Linux computers can mount it (NFS)' : 'NFS is off for this folder'),
        h('button.small', { type: 'button', onclick: action(() => nfsDialog(s, reload)) }, icon('square-terminal'), 'Linux (NFS)'))));

  const files = h('section.card.sh-section.sh-browser');
  const danger = h('section.card.danger-zone.sh-danger',
    h('div.card-head', h('div.card-title', h('span.tone-tile.bad', icon('triangle-alert')), h('h2', 'Stop sharing or delete'))),
    h('div.sh-danger-row',
      h('div', h('strong', 'Stop sharing'), h('p.hint', `Computers and phones no longer see ${s.name}. The files stay on pool ${s.pool}, and you can share it again later.`)),
      h('button', { type: 'button', onclick: action(() => stopDialog(s, gone)) }, icon('unplug'), 'Stop sharing')),
    s.own_folder ? h('div.sh-danger-row',
      h('div', h('strong', 'Delete the folder'), h('p.hint', `Every file in ${s.name} (${bytes(s.used)}) and its snapshots are deleted for good.`)),
      h('button.danger', { type: 'button', onclick: action(() => deleteDialog(s, gone)) }, icon('trash-2'), 'Delete folder and files')) : null);
  mount(el, head, facts, files, danger);
  await renderFiles(files, s, rel, { howTo: () => connectDialog(s) });
}

function backLink() {
  const a = link('/shares', icon('arrow-left'), 'Shared folders');
  a.classList.add('back-link');
  return a;
}

function factHead(ico, _tone, title) {
  return h('div.card-title.sh-fact-head', h('span.tone-tile', icon(ico)), h('h2', title));
}

function connectDialog(s) {
  modal({ title: `Open ${s.name} from a device`, wide: true, body: [
    h('p.muted.sh-dialog-intro', 'Pick the kind of device, then follow the steps. Sign in with your NAS username and password.'),
    connectPanel(s)] });
}
