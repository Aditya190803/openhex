// /people: everyone with an account, as a kit table in a card.
import { h, mount, get, link, go, empty, badge, notice, ApiError, pageHead, icon, card } from '../../ui.js';
import { tabs, avatar, roleText, roleBadge, folderSentence, personPath } from './common.js';
import { addPersonDialog } from './dialogs.js';

// Load /api/people; on a permission error show a short note instead.
export async function loadPeople(el) {
  try {
    return await get('/api/people');
  } catch (err) {
    if (err instanceof ApiError && err.status === 403) {
      mount(el,
        pageHead({ title: 'People', text: 'Everyone who can sign in to this NAS or open its shared folders.', help: 'people' }),
        tabs('people', false),
        card({}, empty({ icon: 'lock', title: 'Only administrators can manage people' }, err.message,
          link('/people/me', h('span.button', 'Open my account')))));
      return null;
    }
    throw err;
  }
}

// "2 people have an account. 1 can manage this NAS and 1 can open shared folders."
function summary(people) {
  const n = people.length;
  const admins = people.filter((p) => p.admin).length;
  const sharing = people.filter((p) => p.smb && !p.locked).length;
  const locked = people.filter((p) => p.locked).length;
  return `${n} ${n === 1 ? 'person has' : 'people have'} an account. `
    + `${admins} can manage this NAS and ${sharing} can open shared folders`
    + (locked ? `; ${locked} ${locked === 1 ? 'is' : 'are'} locked.` : '.');
}

function personRow(p, sharesKnown) {
  const name = p.full_name || p.username;
  const path = personPath(p.username);
  const row = h('tr.pp-person' + (p.locked ? '.pp-locked' : ''),
    h('td.pp-cell-who',
      h('span.cell-media', avatar(name, p.username),
        h('span.pp-who-text',
          link(path, name),
          h('span.pp-who-sub', p.me ? `${p.username}, that’s you` : p.username,
            h('span.pp-phone', `, ${roleText(p).toLowerCase()}`))))),
    h('td.pp-cell-role', roleBadge(p)),
    sharesKnown ? h('td.pp-cell-folders', h('span.pp-folders-text', { title: folderSentence(p, sharesKnown) }, folderSentence(p, sharesKnown))) : null,
    h('td.pp-cell-status', p.locked ? badge('bad', 'Locked') : badge('ok', 'Active')),
    h('td.pp-cell-go', { 'aria-hidden': 'true' }, icon('chevron-right')));
  // The whole row opens the person; the name stays the link for keyboards.
  row.addEventListener('click', (e) => { if (!e.target.closest('a, button')) go(path); });
  return row;
}

export async function renderPeople(el, ctx) {
  const data = await loadPeople(el);
  if (!data) return;
  const refresh = () => renderPeople(el, ctx);
  const add = () => addPersonDialog(data, refresh);
  const people = data.people;
  const known = data.shares_known;
  const n = people.length;

  const table = h('div.table-wrap', h('table.table.pp-people',
    h('thead', h('tr',
      h('th', 'Name'), h('th.pp-cell-role', 'Role'), known ? h('th.pp-cell-folders', 'Shared folders') : null, h('th.pp-cell-status', 'Status'),
      h('th.pp-cell-go', h('span.sr-only', 'Open')))),
    h('tbody', people.map((p) => personRow(p, known)))));

  const lonely = n === 1
    ? [icon('info'), h('span.grow', 'Only you so far. Add the people in your home so each of them has their own username and password.')]
    : null;

  mount(el,
    pageHead({
      title: 'People', text: summary(people), help: 'people',
      actions: [h('button.primary', { type: 'button', onclick: add }, icon('user-plus'), 'Add a person')],
    }),
    tabs('people', true, { people: n, groups: data.groups.length }),
    !known ? notice('warn', 'Shared folder access is not shown because OpenHex could not read the file-sharing settings.') : null,
    card({ title: 'Everyone with an account', sub: `${n} ${n === 1 ? 'person' : 'people'}`, cls: 'pp-people-card', foot: lonely }, table));
}
