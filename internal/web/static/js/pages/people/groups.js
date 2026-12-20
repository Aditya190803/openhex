// /people/groups: simple groups of people.
import { h, mount, empty, link, icon, pageHead } from '../../ui.js';
import { tabs, personPath, avatar } from './common.js';
import { groupDialog, deleteGroupDialog } from './dialogs.js';
import { loadPeople } from './list.js';

export async function renderGroups(el, ctx) {
  const data = await loadPeople(el);
  if (!data) return;
  const refresh = () => renderGroups(el, ctx);
  const people = data.people;
  const byName = new Map(data.people.map((p) => [p.username, p]));
  const newGroup = () => groupDialog(null, people, refresh);

  const head = pageHead({
    title: 'Groups', icon: 'users-round', help: 'people',
    text: 'A group gives several people the same access at once. For example, open a "Family" folder to everyone in a family group.',
    actions: [h('button.primary', { type: 'button', onclick: newGroup }, icon('plus'), 'New group')],
  });

  const list = data.groups.map((g) => {
    const n = g.members.length;
    return h('li.card.pp-group',
      h('div.pp-group-head',
        h('span.tone-tile.violet', icon('users-round')),
        h('div.pp-group-titles',
          h('h2.pp-group-name', g.name),
          h('p.pp-card-sub', n ? `${n} ${n === 1 ? 'person' : 'people'}` : 'Empty')),
        n ? h('div.pp-avatar-stack', { 'aria-hidden': 'true' },
          g.members.slice(0, 4).map((m) => avatar((byName.get(m) || {}).full_name || m, m, 'sm')),
          n > 4 ? h('span.avatar.pp-avatar.pp-avatar-sm.pp-more', `+${n - 4}`) : null) : null),
      n
        ? h('ul.pp-chips', { 'aria-label': `People in ${g.name}` }, g.members.map((m) => {
          const name = (byName.get(m) || {}).full_name || m;
          return h('li.pp-chip', link(personPath(m), avatar(name, m, 'xs'), name));
        }))
        : h('p.pp-line.muted', icon('user-plus'), 'Nobody is in this group yet.'),
      h('div.pp-group-foot',
        h('button.small', { type: 'button', onclick: () => groupDialog(g, people, refresh) }, icon('pencil'), 'Change'),
        h('button.small.ghost.pp-delete', { type: 'button', onclick: () => deleteGroupDialog(g, refresh) }, icon('trash-2'), 'Delete')));
  });

  mount(el, head, tabs('groups'),
    data.groups.length ? h('ul.pp-groups', list)
      : empty({ icon: 'users-round', title: 'No groups yet' }, 'You don\'t need groups to share folders, but they save time when several people should get the same access.',
        h('button.primary', { type: 'button', onclick: newGroup }, icon('plus'), 'New group')));
}
