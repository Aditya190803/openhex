// /people: everyone with an account.
import { h, mount, get, link, empty, icon, ApiError, pageHead } from '../../ui.js';
import { tabs, avatar, rolePill, statusPills, folderChip, personPath } from './common.js';
import { addPersonDialog } from './dialogs.js';

// Load /api/people; on a permission error show a short note instead.
export async function loadPeople(el) {
  try {
    return await get('/api/people');
  } catch (err) {
    if (err instanceof ApiError && err.status === 403) {
      mount(el,
        pageHead({ title: 'People', icon: 'users', text: 'Everyone who can sign in to this NAS or open its shared folders.', help: 'people' }),
        tabs('people', false),
        empty({ icon: 'lock-keyhole', title: 'Only administrators can manage people' }, err.message,
          link('/people/me', h('span.button.primary', icon('user-cog'), 'Open My account'))));
      return null;
    }
    throw err;
  }
}

// What shared folders someone can open, as chips (or a short muted line).
export function folderText(p, sharesKnown) {
  if (!sharesKnown) return null;
  const line = (ic, text) => h('p.pp-line.muted', icon(ic), text);
  if (p.locked) return line('lock', 'Locked: can\'t sign in or open shared folders.');
  if (!p.smb) return line('folder-lock', 'File sharing is off for this person.');
  if (!p.folders.length) return line('folder', 'No shared folders open to them yet.');
  // A few chips, then a count: someone who can open forty folders gets one line, not forty.
  const shown = p.folders.slice(0, 4);
  const more = p.folders.length - shown.length;
  return h('ul.pp-folder-chips', { 'aria-label': 'Shared folders' }, shown.map(folderChip),
    more > 0 ? h('li.pp-folder-more', link(personPath(p.username), `+${more} more`)) : null);
}

function stat(ic, tone, value, label) {
  return h('div.pp-stat',
    h('span.tone-tile.' + tone, icon(ic)),
    h('div', h('span.pp-stat-num', String(value)), h('span.pp-stat-label', label)));
}

export async function renderPeople(el, ctx) {
  const data = await loadPeople(el);
  if (!data) return;
  const refresh = () => renderPeople(el, ctx);
  const add = () => addPersonDialog(data, refresh);
  const head = pageHead({
    title: 'People', icon: 'users', text: 'Everyone who can sign in to this NAS or open its shared folders.', help: 'people',
    actions: [h('button.primary', { type: 'button', onclick: add }, icon('user-plus'), 'Add a person')],
  });

  const people = data.people;
  const admins = people.filter((p) => p.admin).length;
  const sharing = people.filter((p) => p.smb && !p.locked).length;
  const stats = h('div.pp-stats',
    stat('users', 'accent', people.length, people.length === 1 ? 'person' : 'people'),
    stat('shield-check', 'ok', admins, 'can manage this NAS'),
    stat('folder-open', 'teal', sharing, 'can open shared folders'),
    stat('users-round', 'violet', data.groups.length, data.groups.length === 1 ? 'group' : 'groups'));

  const cards = people.map((p) => {
    const name = p.full_name || p.username;
    const folders = p.smb && !p.locked ? p.folders.length : 0;
    return h('li.card.pp-person' + (p.locked ? '.locked' : ''),
      h('div.pp-person-head',
        avatar(name, p.username, 'md'),
        h('div.pp-person-name',
          link(personPath(p.username), h('strong', name)),
          h('span.muted', icon('at-sign'), p.username))),
      h('div.pp-pills', rolePill(p), statusPills(p)),
      data.shares_known ? h('div.pp-person-section',
        h('span.pp-eyebrow', 'Shared folders'),
        folderText(p, data.shares_known)) : null,
      h('div.pp-person-foot',
        h('span.pp-foot-facts',
          p.groups.length
            ? h('span.pp-foot-groups', { title: p.groups.join(', ') }, icon('users-round'), h('span.pp-foot-text', p.groups.join(', ')))
            : h('span.muted', icon('users-round'), 'No groups'),
          data.shares_known && folders ? h('span.muted', `${folders} folder${folders === 1 ? '' : 's'}`) : null),
        link(personPath(p.username), h('span.button.small', { 'aria-label': `Edit ${p.username}` }, icon('pencil'), 'Edit'))));
  });

  const only = people.length === 1;
  if (!only) {
    cards.push(h('li.pp-add-tile',
      h('button', { type: 'button', onclick: add, 'aria-label': 'Add another person' },
        h('span.pp-add-ico', icon('user-plus')),
        h('strong', 'Add someone'),
        h('span.muted', 'Give them their own sign-in and choose their folders.'))));
  }

  mount(el, head, tabs('people'),
    stats,
    h('ul.pp-people', cards),
    only ? empty({ icon: 'user-plus', title: 'Only you so far' }, 'Add the people in your home so each of them has their own username and password, and you can choose which shared folders they can open.',
      h('button.primary', { type: 'button', onclick: add }, icon('user-plus'), 'Add a person')) : null,
    !data.shares_known ? h('div.notice.warn', h('p', 'Shared folder access is not shown because OpenHex could not read the file-sharing settings.')) : null);
}
