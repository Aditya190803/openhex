// /people: everyone with an account.
import { h, mount, get, link, empty, ApiError } from '../../ui.js';
import { tabs, avatar, personPills, accessLabels, personPath } from './common.js';
import { addPersonDialog } from './dialogs.js';

// Load /api/people; on a permission error show a short note instead.
export async function loadPeople(el) {
  try {
    return await get('/api/people');
  } catch (err) {
    if (err instanceof ApiError && err.status === 403) {
      mount(el, h('h1', 'People'), tabs('people', false),
        empty('Only administrators can manage people', err.message, link('/people/me', h('span.button.primary', 'Open My account'))));
      return null;
    }
    throw err;
  }
}

export function folderText(p, sharesKnown) {
  if (!sharesKnown) return null;
  if (p.locked) return h('p.pp-line.muted', 'Locked: can\'t sign in or open shared folders.');
  if (!p.smb) return h('p.pp-line.muted', 'File sharing is off for this person.');
  if (!p.folders.length) return h('p.pp-line.muted', 'No shared folders open to them yet.');
  return h('p.pp-line', h('span.muted', 'Shared folders: '),
    p.folders.map((f, i) => [i ? ', ' : '', h('strong', f.name), h('span.muted', ` (${accessLabels[f.access] || f.access})`)]));
}

export async function renderPeople(el, ctx) {
  const data = await loadPeople(el);
  if (!data) return;
  const refresh = () => renderPeople(el, ctx);
  const head = h('div.page-head',
    h('div', h('h1', 'People'), h('p.muted', 'Everyone who can sign in to this NAS or open its shared folders.')),
    h('div.actions', h('button.primary', { type: 'button', onclick: () => addPersonDialog(data, refresh) }, 'Add a person')));

  const cards = data.people.map((p) => h('li.card.pp-person',
    h('div.pp-person-head',
      avatar(p.full_name || p.username),
      h('div.pp-person-name', h('strong', p.full_name || p.username), h('span.muted', p.username)),
      link(personPath(p.username), h('span.button.small', { 'aria-label': `Edit ${p.username}` }, 'Edit'))),
    h('div.pp-pills', personPills(p)),
    folderText(p, data.shares_known),
    p.groups.length ? h('p.pp-line', h('span.muted', 'Groups: '), p.groups.join(', ')) : null));

  const only = data.people.length === 1;
  mount(el, head, tabs('people'),
    h('ul.pp-people', cards),
    only ? empty('Only you so far', 'Add the people in your home so each of them has their own username and password, and you can choose which shared folders they can open.',
      h('button.primary', { type: 'button', onclick: () => addPersonDialog(data, refresh) }, 'Add a person')) : null,
    !data.shares_known ? h('p.hint', 'Shared folder access is not shown because OpenHex could not read the file-sharing settings.') : null);
}
