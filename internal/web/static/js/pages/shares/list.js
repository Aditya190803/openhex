// /shares: every shared folder with its space, who can use it and how to
// connect; folders that are not shared; advanced settings (collapsed).
import { h, mount, get, post, empty, link, action, toast, bytes, icon, pageHead } from '../../ui.js';
import { sharePills, spaceBlock, whoLine, connectPanel, folderPath } from './common.js';
import { createDialog, editDialog, stopDialog, deleteDialog, nfsDialog } from './dialogs.js';
import { advancedSection } from './advanced.js';

const intro = 'Folders on your NAS that your computers and phones can open.';

export async function renderList(el, ctx) {
  const data = await get('/api/shares');
  const refresh = () => renderList(el, ctx);

  if (!data.pools.length) {
    mount(el, pageHead({ title: 'Shared folders', icon: 'folder-open', text: intro, help: 'shares' }),
      empty({ icon: 'hard-drive', title: 'No storage yet' }, 'Shared folders live on a storage pool. Set up storage first, then come back to make your first shared folder.',
        link('/setup', h('span.button.primary', icon('sparkles'), 'Set up storage'))));
    return;
  }

  const head = pageHead({
    title: 'Shared folders', icon: 'folder-open', text: intro, help: 'shares',
    actions: [h('button.primary', { type: 'button', onclick: action(() => createDialog(data, refresh)) }, icon('folder-plus'), 'New shared folder')],
  });

  const body = [];
  if (data.shares.length && !data.service.running) {
    body.push(h('div.notice.warn.sh-notice',
      h('span.tone-tile.warn', icon('triangle-alert')),
      h('p', h('strong', 'File sharing is turned off. '), 'Computers and phones cannot open these folders until it runs.'),
      h('button.small', { type: 'button', onclick: action(async () => {
        await post('/api/shares/service');
        toast('File sharing is on.');
        refresh();
      }) }, icon('power'), 'Turn on')));
  }
  if (data.shares.length) body.push(summary(data));
  if (!data.shares.length) {
    body.push(empty({ icon: 'folder-plus', title: 'No shared folders yet' },
      'Make a folder that everyone at home can open, like Family or Photos. You choose who can use it.',
      h('button.primary', { type: 'button', onclick: action(() => createDialog(data, refresh)) }, icon('folder-plus'), 'New shared folder')));
  }
  const cards = data.shares.map((s) => ({ s, el: shareCard(s, data, refresh) }));
  const list = h('div.sh-list', cards.map((c) => c.el));
  if (cards.length > 8) body.push(finder(data, cards, list));
  body.push(list);

  if (data.unshared.length) {
    body.push(h('section.card.sh-section.sh-unshared',
      h('div.card-head',
        h('div.card-title', h('span.tone-tile', icon('folder-lock')),
          h('div', h('h2', 'Folders that are not shared'),
            h('p.sh-sub', 'These folders are on your pools, but no computer can open them. Share one again to use it.'))),
        h('span.count-badge', String(data.unshared.length))),
      h('ul.list.sh-rows', data.unshared.map((f) => h('li',
        h('span.sh-row-ico', icon('folder')),
        h('span.sh-row-text', h('strong', f.name), h('span.muted', `on ${f.pool}, ${bytes(f.used)}`)),
        h('button.small', { type: 'button', onclick: action(() => createDialog(data, refresh, f)) }, icon('share-2'), 'Share'))))));
  }
  body.push(advancedSection(data, refresh));
  mount(el, head, body);
}

// Three numbers across the top: how many folders, how much they hold, and
// whether computers can reach them right now.
function summary(data) {
  const used = data.shares.reduce((n, s) => n + (s.used || 0), 0);
  const free = data.pools.reduce((n, p) => n + (p.free || 0), 0);
  const off = data.shares.filter((s) => !s.enabled).length;
  const running = data.service.running;
  return h('div.sh-stats',
    stat('folder-open', 'accent', 'Shared folders', String(data.shares.length),
      off ? `${off} turned off` : `on ${data.pools.length} pool${data.pools.length === 1 ? '' : 's'}`),
    stat('database', 'violet', 'Space used', bytes(used), `${bytes(free)} free`),
    stat('network', running ? 'ok' : 'warn', 'File sharing', running ? 'On' : 'Off',
      running ? 'Computers and phones can connect' : 'Nothing can connect yet'));
}

function stat(ico, tone, label, value, note) {
  return h('div.card.sh-stat',
    h('span.tone-tile.' + tone, icon(ico)),
    h('div.sh-stat-text', h('span.sh-stat-label', label), h('span.sh-stat-value', value), h('span.sh-stat-note', note)));
}

// The folder's icon tile is a link to it too, out of the tab order (the name is the real link).
function tile(a) {
  a.classList.add('sh-folder-tile');
  a.setAttribute('tabindex', '-1');
  a.setAttribute('aria-hidden', 'true');
  return a;
}

function shareCard(s, data, refresh) {
  const details = h('details.sh-how', h('summary', icon('monitor-smartphone'), 'How to connect'), connectPanel(s));
  const off = !s.enabled || s.locked;
  return h('section.card.sh-card' + (off ? '.sh-off' : ''),
    h('div.sh-card-top',
      tile(link(folderPath(s.name), icon(s.time_machine ? 'history' : 'folder'))),
      h('div.sh-card-name',
        h('h2.sh-title', link(folderPath(s.name), s.name)),
        h('p.sh-desc', s.description || h('span.sh-path', s.path))),
      h('div.sh-pills', sharePills(s))),
    spaceBlock(s),
    whoLine(s.access),
    details,
    h('div.sh-card-foot',
      link(folderPath(s.name), h('span.button.small.sh-open', icon('folder-open'), 'Open')),
      h('button.small', { type: 'button', onclick: action(() => editDialog(s, data, refresh)) }, icon('pencil'), 'Edit'),
      h('span.grow'),
      h('div.sh-buttons',
        h('button.small.ghost', { type: 'button', onclick: action(() => nfsDialog(s, refresh)) }, 'Linux (NFS)'),
        h('button.small.ghost', { type: 'button', onclick: action(() => stopDialog(s, refresh)) }, 'Stop sharing'),
        s.own_folder ? h('button.small.ghost.sh-danger-text', { type: 'button', onclick: action(() => deleteDialog(s, refresh)) }, 'Delete') : null)));
}

// With many folders: find one by name, or show one pool's folders.
// The choice survives the page's quiet refreshes.
const find = { text: '', pool: '' };

function finder(data, cards, list) {
  const none = h('p.muted.sh-find-none', { hidden: true }, 'No shared folder matches.');
  const count = h('span.hint.sh-find-count');
  const apply = () => {
    const q = find.text.trim().toLowerCase();
    let n = 0;
    for (const c of cards) {
      const hit = (!find.pool || c.s.pool === find.pool) &&
        (!q || `${c.s.name} ${c.s.description || ''} ${c.s.path || ''}`.toLowerCase().includes(q));
      c.el.hidden = !hit;
      if (hit) n++;
    }
    none.hidden = n > 0;
    count.textContent = n === cards.length ? `${cards.length} folders` : `${n} of ${cards.length} folders`;
  };
  const input = h('input', { type: 'search', placeholder: 'Find a folder', 'aria-label': 'Find a shared folder', value: find.text,
    oninput: (e) => { find.text = e.target.value; apply(); } });
  const pools = [...new Set(data.shares.map((s) => s.pool).filter(Boolean))];
  const select = pools.length > 1 ? h('select', { 'aria-label': 'Pool', onchange: (e) => { find.pool = e.target.value; apply(); } },
    h('option', { value: '' }, 'All pools'),
    pools.map((p) => h('option', { value: p, selected: find.pool === p }, p))) : null;
  if (!pools.includes(find.pool)) find.pool = '';
  setTimeout(apply, 0);
  return h('div.sh-find', h('label.sh-find-box', icon('search'), input), select, count, none);
}
