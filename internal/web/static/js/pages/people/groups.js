// /people/groups: simple groups of people.
import { h, mount, empty, link, pageHead } from '../../ui.js';
import { tabs, personPath } from './common.js';
import { groupDialog, deleteGroupDialog } from './dialogs.js';
import { loadPeople } from './list.js';

// "Jamie Rivera, Sam Lee and Administrator", each name a link.
// A long group names the first few and counts the rest.
function memberLinks(names, byName, max = 6) {
  const shown = names.length > max ? names.slice(0, max - 1) : names;
  const rest = names.length - shown.length;
  const out = [];
  shown.forEach((m, i) => {
    if (i) out.push(i === shown.length - 1 && !rest ? ' and ' : ', ');
    out.push(link(personPath(m), (byName.get(m) || {}).full_name || m));
  });
  if (rest) out.push(` and ${rest} more`);
  return out;
}

export async function renderGroups(el, ctx) {
  const data = await loadPeople(el);
  if (!data) return;
  const refresh = () => renderGroups(el, ctx);
  const people = data.people;
  const byName = new Map(people.map((p) => [p.username, p]));
  const newGroup = () => groupDialog(null, people, refresh);
  const n = data.groups.length;

  const head = pageHead({
    title: 'Groups', help: 'people',
    text: 'A group gives several people the same access at once, for example a "family" group that can open the Family folder.',
    actions: [h('button.primary', { type: 'button', onclick: newGroup }, 'New group')],
  });

  const rows = data.groups.map((g) => {
    const m = g.members.length;
    return h('li.pp-group',
      h('div.pp-group-text',
        h('strong.pp-group-name', g.name),
        h('p.pp-sub', m ? [`${m} ${m === 1 ? 'person' : 'people'}: `, memberLinks(g.members, byName)] : 'Nobody is in this group yet.')),
      h('div.pp-group-actions',
        h('button.small', { type: 'button', onclick: () => groupDialog(g, people, refresh) }, 'Change'),
        h('button.small.ghost.pp-delete', { type: 'button', onclick: () => deleteGroupDialog(g, refresh) }, 'Delete')));
  });

  mount(el, head, tabs('groups'),
    n ? h('div.card.pp-list-card', h('ul.list.pp-groups', rows))
      : empty('No groups yet', 'You don’t need groups to share folders, but they save time when several people should get the same access.',
        h('button', { type: 'button', onclick: newGroup }, 'New group')));
}
