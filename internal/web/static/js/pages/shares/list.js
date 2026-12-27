// /shares: every shared folder in a kit table inside a card (name, space
// with a small meter, who can use it, status, Open); folders on the pools
// that are not shared; advanced settings (collapsed). What you can do with
// one folder lives on its own page.
import { h, mount, get, post, empty, link, go, action, toast, bytes, icon, pageHead, card, list, notice } from '../../ui.js';
import { whoShort, shareStatus, extrasText, folderPath, names, spaceCell, plainRow } from './common.js';
import { createDialog } from './dialogs.js';
import { folderArt } from '../../shell/objects.js';
import { advancedSection } from './advanced.js';
import { encryptedFolderDialog } from './encryption.js';
import { unlockDialog } from '../storage/encryption.js';

const intro = 'Folders on your NAS that your computers and phones can open.';

export async function renderList(el, ctx) {
  const data = await get('/api/shares');
  const refresh = () => renderList(el, ctx);

  if (!data.pools.length) {
    mount(el, h('div.sh-page',
      pageHead({ title: 'Shared folders', text: intro, help: 'shares' }),
      card({},
        empty({ icon: 'hard-drive', title: 'No storage yet' }, 'Shared folders live on a storage pool. Set up storage first, then come back to make your first shared folder.',
          link('/setup', h('span.button.primary', 'Set up storage'))))));
    return;
  }

  const create = () => h('button.primary', { type: 'button', onclick: action(() => createDialog(data, refresh)) }, icon('folder-plus'), 'New shared folder');
  const head = pageHead({ title: 'Shared folders', text: intro, help: 'shares', actions: [
    h('button', { type: 'button', onclick: action(() => encryptedFolderDialog(data, refresh)) }, icon('folder-lock'), 'New encrypted folder'),
    create()] });

  const body = [];
  if (data.shares.length && !data.service.running) {
    body.push(notice('warn', [h('strong', 'File sharing is turned off. '), 'Computers and phones cannot open these folders until it runs.'],
      h('button.sm', { type: 'button', onclick: action(async () => {
        await post('/api/shares/service');
        toast('File sharing is on.');
        refresh();
      }) }, 'Turn on')));
  }

  if (!data.shares.length) {
    body.push(card({ title: 'Shared folders' },
      empty({ icon: 'folder-plus', title: 'No shared folders yet' },
        'Make a folder that everyone at home can open, like Family or Photos. You choose who can use it.', create())));
  } else {
    const pools = new Map(data.pools.map((p) => [p.name, p]));
    const rows = data.shares.map((s) => ({ s, el: shareRow(s, pools.get(s.pool), refresh) }));
    const table = h('div.table-wrap', h('table.table.sh-shares',
      h('thead', h('tr', h('th', 'Folder'), h('th.sh-space-col', 'Space used'), h('th.sh-who-col', 'Who can use it'), h('th', 'Status'), h('th.sh-act', h('span.sr-only', 'Open')))),
      h('tbody', rows.map((r) => r.el))));
    const many = rows.length > 8;
    const count = h('p.sh-find-count', { 'aria-live': 'polite' }, summary(data));
    const none = h('div.sh-find-none', { hidden: true }, empty({ icon: 'search', title: 'No shared folder matches' }, 'Try another name, or show every pool.'));
    body.push(h('section.card.sh-folders', { 'aria-label': 'Shared folders' },
      h('div.card-head',
        h('div.card-head-text', h('h2', `${data.shares.length} shared folder${data.shares.length === 1 ? '' : 's'}`), count),
        many ? h('div.card-head-actions', finder(data, rows, count, none)) : null),
      table, none));
  }

  if (data.unshared.length) {
    body.push(card({ title: 'Not shared', sub: 'These folders are on your pools, but no computer can open them. Share one again to use it.', cls: 'sh-unshared' },
      list(data.unshared.map((f) => plainRow({
        media: folderArt(32),
        title: f.name,
        sub: `${bytes(f.used)} on pool ${f.pool}`,
        side: h('button.sm', { type: 'button', 'aria-label': `Share ${f.name}`, onclick: action(() => createDialog(data, refresh, f)) }, 'Share'),
      })))));
  }
  body.push(advancedSection(data, refresh));
  mount(el, h('div.sh-page', head, body));
}

// The card head's line: how much the folders hold and what is free.
function summary(data) {
  const used = data.shares.reduce((a, s) => a + (s.used || 0), 0);
  const free = data.pools.reduce((a, p) => a + (p.free || 0), 0);
  const where = data.pools.length === 1 ? `on pool ${data.pools[0].name}` : `across ${data.pools.length} pools`;
  const off = data.shares.filter((s) => !s.enabled).length;
  return `${bytes(used)} used, ${bytes(free)} free ${where}.` + (off ? ` ${off === 1 ? 'One is' : `${off} are`} turned off.` : '');
}

function shareRow(s, pool, refresh) {
  const href = folderPath(s.name);
  const extra = [s.description, extrasText(s)].filter(Boolean).map((t) => t.replace(/\.$/, '')).join('. ');
  const who = whoShort(s.access);
  const full = s.access && s.access.mode === 'people' ? names(s.access.people.map((p) => p.name), 99) : who;
  const name = link(href, s.name);
  name.className = 'sh-share-link';
  name.title = s.name;
  return h('tr.sh-share' + (!s.enabled || s.locked ? '.sh-off' : ''), {
    onclick: (e) => { if (e.target.closest('a, button') || (window.getSelection && String(window.getSelection()))) return; go(href); },
  },
  h('td.sh-share-name',
    h('div.cell-media',
      folderArt(34, { locked: s.locked }),
      h('div.sh-cell-text', name, extra ? h('span.sh-cell-sub', { title: extra }, extra) : null))),
  h('td.sh-share-space', spaceCell(s, pool)),
  h('td.sh-share-who', h('span.sh-who', { title: full }, who)),
  h('td.sh-share-status', shareStatus(s)),
  // A locked folder's one action is to unlock it.
  h('td.sh-act', s.locked && (s.dataset || s.pool)
    ? h('button.sm.sh-unlock', { type: 'button', 'aria-label': `Unlock ${s.name}`, onclick: action(() => unlockDialog(s.dataset || s.pool, refresh)) }, 'Unlock')
    : openLink(href, s.name)));
}

function openLink(href, name) {
  const a = link(href, 'Open');
  a.className = 'button sm sh-open';
  a.setAttribute('aria-label', `Open ${name}`);
  return a;
}

// With many folders: find one by name, or show one pool's folders.
// The choice survives the page's quiet refreshes.
const find = { text: '', pool: '' };

function finder(data, rows, count, none) {
  const table = () => rows[0] && rows[0].el.closest('.table-wrap');
  const apply = () => {
    const q = find.text.trim().toLowerCase();
    let n = 0;
    for (const r of rows) {
      const hit = (!find.pool || r.s.pool === find.pool) &&
        (!q || `${r.s.name} ${r.s.description || ''} ${r.s.path || ''}`.toLowerCase().includes(q));
      r.el.hidden = !hit;
      if (hit) n++;
    }
    none.hidden = n > 0;
    if (table()) table().hidden = n === 0;
    count.textContent = n === rows.length ? summary(data) : `${n} of ${rows.length} folders shown.`;
  };
  const input = h('input.sh-find-input', { type: 'search', placeholder: 'Find a folder', 'aria-label': 'Find a shared folder', value: find.text,
    oninput: (e) => { find.text = e.target.value; apply(); } });
  const pools = [...new Set(data.shares.map((s) => s.pool).filter(Boolean))];
  if (!pools.includes(find.pool)) find.pool = '';
  const select = pools.length > 1 ? h('select.sh-find-pool', { 'aria-label': 'Pool', onchange: (e) => { find.pool = e.target.value; apply(); } },
    h('option', { value: '' }, 'All pools'),
    pools.map((p) => h('option', { value: p, selected: find.pool === p }, p))) : null;
  setTimeout(apply, 0);
  return h('div.sh-find', h('label.sh-search', icon('search'), input), select);
}
