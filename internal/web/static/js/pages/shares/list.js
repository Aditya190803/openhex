// /shares: every shared folder in one table (name, space, who can use it,
// status); folders on the pools that are not shared; advanced settings
// (collapsed). What you can do with one folder lives on its own page.
import { h, mount, get, post, empty, link, action, toast, bytes, icon, pageHead } from '../../ui.js';
import { whoShort, shareStatus, extrasText, folderPath, names } from './common.js';
import { createDialog } from './dialogs.js';
import { advancedSection } from './advanced.js';

const intro = 'Folders on your NAS that your computers and phones can open.';

export async function renderList(el, ctx) {
  const data = await get('/api/shares');
  const refresh = () => renderList(el, ctx);

  if (!data.pools.length) {
    mount(el, pageHead({ title: 'Shared folders', text: intro, help: 'shares' }),
      empty('No storage yet', 'Shared folders live on a storage pool. Set up storage first, then come back to make your first shared folder.',
        link('/setup', h('span.button.primary', 'Set up storage'))));
    return;
  }

  const create = () => h('button.primary', { type: 'button', onclick: action(() => createDialog(data, refresh)) }, icon('folder-plus'), 'New shared folder');
  const head = pageHead({ title: 'Shared folders', text: headline(data), help: 'shares', actions: [create()] });

  const body = [];
  if (data.shares.length && !data.service.running) {
    body.push(h('div.notice.warn.sh-notice',
      h('p', h('strong', 'File sharing is turned off. '), 'Computers and phones cannot open these folders until it runs.'),
      h('button.small', { type: 'button', onclick: action(async () => {
        await post('/api/shares/service');
        toast('File sharing is on.');
        refresh();
      }) }, 'Turn on')));
  }

  if (!data.shares.length) {
    body.push(empty('No shared folders yet',
      'Make a folder that everyone at home can open, like Family or Photos. You choose who can use it.', create()));
  } else {
    const rows = data.shares.map((s) => ({ s, el: shareRow(s) }));
    const table = h('table.table.sh-shares',
      h('thead', h('tr', h('th', 'Folder'), h('th.sh-num', 'Space used'), h('th', 'Who can use it'), h('th', 'Status'), h('th.sh-act', h('span.sr-only', 'Open')))),
      h('tbody', rows.map((r) => r.el)));
    const panel = h('div.card.sh-table-panel', table);
    if (rows.length > 8) body.push(finder(data, rows));
    body.push(panel);
  }

  if (data.unshared.length) {
    body.push(h('section.sh-section',
      h('h2', 'Folders that are not shared'),
      h('p.muted.sh-section-text', 'These folders are on your pools, but no computer can open them. Share one again to use it.'),
      h('div.card.sh-list-panel', h('ul.list.sh-rows', data.unshared.map((f) => h('li',
        h('span.sh-row-text', h('span.sh-row-name', f.name), h('span.muted', `${bytes(f.used)} on pool ${f.pool}`)),
        h('button.small', { type: 'button', onclick: action(() => createDialog(data, refresh, f)) }, 'Share')))))));
  }
  body.push(advancedSection(data, refresh));
  mount(el, head, body);
}

// The page head's sentence: how many folders, how much they hold, what is free.
function headline(data) {
  if (!data.shares.length) return intro;
  const n = data.shares.length;
  const used = data.shares.reduce((a, s) => a + (s.used || 0), 0);
  const free = data.pools.reduce((a, p) => a + (p.free || 0), 0);
  const where = data.pools.length === 1 ? `on pool ${data.pools[0].name}` : `across ${data.pools.length} pools`;
  const off = data.shares.filter((s) => !s.enabled).length;
  return `${n} shared folder${n === 1 ? '' : 's'} using ${bytes(used)}, with ${bytes(free)} free ${where}.`
    + (off ? ` ${off === 1 ? 'One is' : `${off} are`} turned off.` : '')
    + ' Open a folder to see its files and how to connect to it.';
}

function shareRow(s) {
  const href = folderPath(s.name);
  const extra = [s.description, extrasText(s)].filter(Boolean).map((t) => t.replace(/\.$/, '')).join('. ');
  // On phones the two lines run together: "655 GB of 2.2 TB", "51.5 GB, no limit".
  const space = [h('span.sh-cell-main', bytes(s.used)), h('span.sh-sep', s.limit ? ' ' : ', '),
    h('span.sh-cell-sub', s.limit ? `of ${bytes(s.limit)}` : 'no limit')];
  const who = whoShort(s.access);
  const full = s.access && s.access.mode === 'people' ? names(s.access.people.map((p) => p.name), 99) : null;
  return h('tr.sh-share' + (!s.enabled || s.locked ? '.sh-off' : ''),
    h('td.sh-share-name',
      h('span.sh-cell-main', link(href, s.name)),
      extra ? h('span.sh-cell-sub', extra) : null),
    h('td.sh-num.sh-share-space', space),
    h('td.sh-share-who', { title: full }, who),
    h('td.sh-share-status', shareStatus(s)),
    h('td.sh-act', openLink(href, s.name)));
}

function openLink(href, name) {
  const a = link(href, 'Open');
  a.className = 'button small sh-open';
  a.setAttribute('aria-label', `Open ${name}`);
  return a;
}

// With many folders: find one by name, or show one pool's folders.
// The choice survives the page's quiet refreshes.
const find = { text: '', pool: '' };

function finder(data, rows) {
  const none = h('p.muted.sh-find-none', { hidden: true }, 'No shared folder matches.');
  const count = h('span.hint.sh-find-count', { 'aria-live': 'polite' });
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
    count.textContent = n === rows.length ? `${rows.length} folders` : `${n} of ${rows.length} folders`;
  };
  const input = h('input.sh-find-input', { type: 'search', placeholder: 'Find a folder', 'aria-label': 'Find a shared folder', value: find.text,
    oninput: (e) => { find.text = e.target.value; apply(); } });
  const pools = [...new Set(data.shares.map((s) => s.pool).filter(Boolean))];
  if (!pools.includes(find.pool)) find.pool = '';
  const select = pools.length > 1 ? h('select.sh-find-pool', { 'aria-label': 'Pool', onchange: (e) => { find.pool = e.target.value; apply(); } },
    h('option', { value: '' }, 'All pools'),
    pools.map((p) => h('option', { value: p, selected: find.pool === p }, p))) : null;
  setTimeout(apply, 0);
  return h('div.sh-find', h('label.sh-search', icon('search'), input), select, count, none);
}
