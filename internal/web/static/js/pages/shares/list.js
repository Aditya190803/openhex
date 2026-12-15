// /shares: every shared folder with its space, who can use it and how to
// connect; folders that are not shared; advanced settings (collapsed).
import { h, mount, get, post, empty, link, action, toast, bytes } from '../../ui.js';
import { accessText, sharePills, spaceBlock, connectPanel, folderPath } from './common.js';
import { createDialog, editDialog, stopDialog, deleteDialog, nfsDialog } from './dialogs.js';
import { advancedSection } from './advanced.js';

export async function renderList(el, ctx) {
  const data = await get('/api/shares');
  const refresh = () => renderList(el, ctx);

  if (!data.pools.length) {
    mount(el, h('div.page-head', h('div', h('h1', 'Shared folders'), h('p.muted', 'Folders on your NAS that your computers and phones can open.'))),
      empty('No storage yet', 'Shared folders live on a storage pool. Set up storage first, then come back to make your first shared folder.',
        link('/setup', h('span.button.primary', 'Set up storage'))));
    return;
  }

  const head = h('div.page-head',
    h('div', h('h1', 'Shared folders'), h('p.muted', 'Folders on your NAS that your computers and phones can open.')),
    h('div.actions', h('button.primary', { type: 'button', onclick: action(() => createDialog(data, refresh)) }, 'New shared folder')));

  const body = [];
  if (data.shares.length && !data.service.running) {
    body.push(h('div.notice.warn',
      h('span', h('strong', 'File sharing is turned off. '), 'Computers and phones cannot open these folders until it runs.'),
      h('button.small', { type: 'button', onclick: action(async () => {
        await post('/api/shares/service');
        toast('File sharing is on.');
        refresh();
      }) }, 'Turn on')));
  }
  if (!data.shares.length) {
    body.push(empty('No shared folders yet',
      'Make a folder that everyone at home can open, like Family or Photos. You choose who can use it.',
      h('button.primary', { type: 'button', onclick: action(() => createDialog(data, refresh)) }, 'New shared folder')));
  }
  body.push(h('div.sh-list', data.shares.map((s) => shareCard(s, data, refresh))));

  if (data.unshared.length) {
    body.push(h('section.card.sh-section',
      h('h2', 'Folders that are not shared'),
      h('p.muted', 'These folders are on your pools, but no computer can open them. Share one again to use it.'),
      h('ul.list', data.unshared.map((f) => h('li',
        h('strong', f.name), h('span.muted', `on ${f.pool}, ${bytes(f.used)}`), h('span.grow'),
        h('button.small', { type: 'button', onclick: action(() => createDialog(data, refresh, f)) }, 'Share'))))));
  }
  body.push(advancedSection(data, refresh));
  mount(el, head, body);
}

function shareCard(s, data, refresh) {
  const details = h('details.sh-how', h('summary', 'How to connect'), connectPanel(s));
  return h('section.card.sh-card',
    h('div.row.spread',
      h('div.row', h('h2.sh-title', link(folderPath(s.name), s.name)), sharePills(s)),
      h('div.row.sh-buttons',
        link(folderPath(s.name), h('span.button.small', 'Open')),
        h('button.small', { type: 'button', onclick: action(() => editDialog(s, data, refresh)) }, 'Edit'),
        h('button.small', { type: 'button', onclick: action(() => nfsDialog(s, refresh)) }, 'Linux (NFS)'),
        h('button.small', { type: 'button', onclick: action(() => stopDialog(s, refresh)) }, 'Stop sharing'),
        s.own_folder ? h('button.small.sh-danger-text', { type: 'button', onclick: action(() => deleteDialog(s, refresh)) }, 'Delete') : null)),
    s.description ? h('p.sh-desc', s.description) : null,
    spaceBlock(s),
    h('p.sh-who', h('strong', 'Who can use it: '), accessText(s.access)),
    details);
}
