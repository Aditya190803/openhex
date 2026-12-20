// /shares/<name>[/<sub>...]: one shared folder, its details and its files.
// The file browser (files.js) lists, previews, downloads and uploads files
// and makes folders; TrueNAS's API cannot rename, move or delete files.
import { h, mount, get, put, go, action, toast, bytes, pageHead, notFound } from '../../ui.js';
import { enc, folderPath, problemPills, spaceDetail, accessText, connectPanel, copyButton } from './common.js';
import { renderFiles } from './files.js';
import { editDialog, stopDialog, deleteDialog, nfsDialog } from './dialogs.js';

export async function renderFolder(el, ctx, name, rest) {
  const rel = rest.join('/');
  let info;
  try {
    info = await get(`/api/shares/${enc(name)}`);
  } catch (err) {
    if (err.status === 404) {
      notFound(el, { back: { href: '/shares', label: 'Shared folders' }, title: `There is no shared folder called ${name}`, text: 'It may have been renamed or deleted.' });
      return;
    }
    throw err;
  }
  const s = info.share;
  const reload = () => renderFolder(el, ctx, s.name, rest);
  const afterEdit = (v) => { if (v && v.name && v.name !== s.name) go(folderPath(v.name)); else reload(); };
  const gone = () => go('/shares');

  const head = pageHead({
    title: s.name,
    back: { href: '/shares', label: 'Shared folders' },
    badges: problemPills(s),
    text: s.description || `A shared folder on pool ${s.pool}.`,
    actions: [h('button', { type: 'button', onclick: action(() => editDialog(s, null, afterEdit)) }, 'Edit')],
  });

  // How to connect: a disclosure under the facts, opened from the notes too.
  const how = h('details.sh-how', h('summary', 'How to connect a computer or phone'), connectPanel(s));
  const showHow = () => {
    how.open = true;
    const sum = how.querySelector('summary');
    if (sum.scrollIntoView) sum.scrollIntoView({ block: 'start', behavior: 'smooth' });
    sum.focus({ preventScroll: true });
  };

  const who = accessText(s.access) + (s.readonly ? ' Nobody can change files over the network: the folder is read-only.' : '');
  const facts = h('dl.kv.sh-facts',
    h('dt', 'Space'), h('dd', spaceDetail(s)),
    h('dt', 'Who can use it'), h('dd', who),
    h('dt', 'On the NAS'), h('dd.sh-copy-row', h('code', s.path), copyButton(s.path, 'Copy', 'Path copied.')),
    s.time_machine ? [h('dt', 'Mac backups'), h('dd', 'Macs on your network can use this folder for Time Machine backups.')] : null);

  // A problem gets a message with its fix.
  const problem = s.locked
    ? h('div.notice.bad.sh-notice', h('p', h('strong', `${s.name} is locked. `), 'Its files cannot be read or changed until it is unlocked in TrueNAS.'))
    : !s.enabled
      ? h('div.notice.warn.sh-notice', h('p', h('strong', `${s.name} is turned off. `), 'Computers and phones cannot see it until you turn sharing back on.'),
        h('button.small', { type: 'button', onclick: action(async () => {
          await put(`/api/shares/${enc(s.name)}`, { enabled: true });
          toast(`${s.name} is shared again.`);
          reload();
        }) }, 'Turn on sharing'))
      : null;

  const files = h('section.card.sh-browser', { 'aria-label': 'Files' });

  const nfsOn = s.nfs && s.nfs.enabled;
  const more = h('section.sh-section',
    h('h2', 'Sharing'),
    h('div.card.sh-list-panel', h('ul.list.sh-rows',
      h('li',
        h('span.sh-row-text', h('span.sh-row-name', 'Linux computers (NFS)'),
          h('span.muted', nfsOn ? 'On. Linux servers and media players on the networks you allowed can mount this folder.'
            : 'Off. Linux computers can still open it like any computer; NFS is for Linux servers and media players.')),
        h('button.small', { type: 'button', onclick: action(() => nfsDialog(s, reload)) }, nfsOn ? 'Change NFS' : 'Set up NFS')),
      h('li',
        h('span.sh-row-text', h('span.sh-row-name', 'Stop sharing'),
          h('span.muted', `Computers and phones no longer see ${s.name}. The files stay on pool ${s.pool}, and you can share it again later.`)),
        h('button.small', { type: 'button', onclick: action(() => stopDialog(s, gone)) }, 'Stop sharing')),
      s.own_folder ? h('li',
        h('span.sh-row-text', h('span.sh-row-name', 'Delete the folder'),
          h('span.muted', `Every file in ${s.name} (${bytes(s.used)}) and its snapshots are deleted for good.`)),
        h('button.small.sh-danger-text', { type: 'button', onclick: action(() => deleteDialog(s, gone)) }, 'Delete folder and files')) : null)));

  mount(el, head, problem, facts, how, h('h2.sh-files-title', 'Files'), files, more);
  await renderFiles(files, s, rel, { howTo: showHow });
}
