// /shares/<name>[/<sub>...]: one shared folder. A page head with its
// actions, a facts card beside a how-to-connect card, the file browser card
// and the folder's sharing options. The file browser (files.js) lists,
// previews, downloads and uploads files and makes folders; TrueNAS's API
// cannot rename, move or delete files.
import { h, mount, get, put, go, action, toast, bytes, pageHead, notFound, card, kvList, list, notice, badge } from '../../ui.js';
import { enc, folderPath, problemPills, spaceDetail, accessText, connectPanel, copyField, plainRow } from './common.js';
import { renderFiles } from './files.js';
import { editDialog, stopDialog, deleteDialog, nfsDialog } from './dialogs.js';
import { folderLockNotice, lockRow, encryptionRoots } from './encryption.js';

export async function renderFolder(el, ctx, name, rest) {
  const rel = rest.join('/');
  let info;
  const roots = encryptionRoots();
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

  // A problem gets a message with its fix.
  const problem = s.locked
    ? folderLockNotice(s, reload)
    : !s.enabled
      ? notice('warn', [h('strong', `${s.name} is turned off. `), 'Computers and phones cannot see it until you turn sharing back on.'],
        h('button.sm', { type: 'button', onclick: action(async () => {
          await put(`/api/shares/${enc(s.name)}`, { enabled: true });
          toast(`${s.name} is shared again.`);
          reload();
        }) }, 'Turn on sharing'))
      : null;

  const nfsOn = s.nfs && s.nfs.enabled;
  const facts = card({ title: 'About this folder', cls: 'sh-facts' },
    kvList([
      ['Space used', h('div.sh-dd', spaceDetail(s))],
      ['Who can use it', h('div.sh-dd', h('span', accessText(s.access)),
        s.readonly ? h('span.sh-dd-sub', 'Read-only: nobody can change files over the network.') : null)],
      ['Path on the NAS', copyField(s.path, 'Path copied.')],
      ['Linux (NFS)', nfsOn ? badge('ok', 'On') : badge('neutral', 'Off')],
      s.time_machine ? ['Mac backups', 'Macs on your network can use it for Time Machine.'] : null,
    ]));

  // How to connect: always in view beside the facts; the notes link to it.
  const ways = connectPanel(s);
  const how = ways ? card({ title: 'Connect a computer or phone', sub: 'Pick the device, then follow the steps.', cls: 'sh-how' }, ways) : null;
  const showHow = () => {
    if (!how) return;
    if (how.scrollIntoView) how.scrollIntoView({ block: 'start', behavior: 'smooth' });
    const cur = how.querySelector('.sh-tab[aria-pressed="true"]') || how.querySelector('.sh-tab');
    if (cur) cur.focus({ preventScroll: true });
  };

  const files = h('section.card.sh-browser', { 'aria-label': 'Files' });

  const lock = lockRow(s, await roots, reload);
  const more = card({ title: 'Sharing', cls: 'sh-more-card' },
    list([
      lock,
      plainRow({
        media: 'square-terminal',
        title: 'Linux computers (NFS)',
        sub: nfsOn ? 'On. Linux servers and media players on the networks you allowed can mount this folder.'
          : 'Off. Linux computers can still open it like any computer; NFS is for servers and media players.',
        side: h('button.sm', { type: 'button', onclick: action(() => nfsDialog(s, reload)) }, nfsOn ? 'Change NFS' : 'Set up NFS'),
      }),
      plainRow({
        media: 'share-2',
        title: 'Stop sharing',
        sub: `Computers and phones no longer see ${s.name}. The files stay on pool ${s.pool}.`,
        side: h('button.sm', { type: 'button', onclick: action(() => stopDialog(s, gone)) }, 'Stop sharing'),
      }),
      s.own_folder ? plainRow({
        media: 'trash-2',
        title: 'Delete the folder',
        sub: `Every file in ${s.name} (${bytes(s.used)}) and its snapshots are deleted for good.`,
        side: h('button.sm.danger', { type: 'button', onclick: action(() => deleteDialog(s, gone)) }, 'Delete folder and files'),
        cls: 'sh-danger-row',
      }) : null,
    ]));

  mount(el, h('div.sh-page.sh-folder',
    head, problem,
    h('div.grid.stretch.sh-top', facts, how),
    files, more));
  await renderFiles(files, s, rel, { howTo: how ? showHow : null });
}
