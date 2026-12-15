// /people/groups: simple groups of people.
import { h, mount, empty, link } from '../../ui.js';
import { tabs, personPath } from './common.js';
import { groupDialog, deleteGroupDialog } from './dialogs.js';
import { loadPeople } from './list.js';

export async function renderGroups(el, ctx) {
  const data = await loadPeople(el);
  if (!data) return;
  const refresh = () => renderGroups(el, ctx);
  const people = data.people;
  const byName = new Map(data.people.map((p) => [p.username, p]));
  const newGroup = () => groupDialog(null, people, refresh);

  const head = h('div.page-head',
    h('div', h('h1', 'Groups'), h('p.muted', 'A group gives several people the same access at once. For example, open a "Family" folder to everyone in a family group.')),
    h('div.actions', h('button.primary', { type: 'button', onclick: newGroup }, 'New group')));

  const list = data.groups.map((g) => h('li.card.pp-group',
    h('div.row.spread',
      h('h2.pp-group-name', g.name),
      h('div.row',
        h('button.small', { type: 'button', onclick: () => groupDialog(g, people, refresh) }, 'Change'),
        h('button.small.danger', { type: 'button', onclick: () => deleteGroupDialog(g, refresh) }, 'Delete'))),
    g.members.length
      ? h('ul.pp-chips', g.members.map((m) => h('li.pp-chip', link(personPath(m), (byName.get(m) || {}).full_name || m))))
      : h('p.muted', 'Nobody is in this group yet.')));

  mount(el, head, tabs('groups'),
    data.groups.length ? h('ul.pp-groups', list)
      : empty('No groups yet', 'You don\'t need groups to share folders, but they save time when several people should get the same access.',
        h('button.primary', { type: 'button', onclick: newGroup }, 'New group')));
}
