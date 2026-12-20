// /people/groups: simple groups of people.
import { h, mount, empty, link, pageHead, card, list, icon } from '../../ui.js';
import { tabs, personPath, avatar } from './common.js';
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

// Up to three overlapping avatars for the members.
function faces(members, byName) {
  if (!members.length) return null;
  const shown = members.slice(0, 3);
  return h('span.pp-faces', { 'aria-hidden': 'true' },
    shown.map((m) => avatar((byName.get(m) || {}).full_name || m, m, 'sm')),
    members.length > 3 ? h('span.avatar.pp-avatar.pp-avatar-sm.pp-more', `+${members.length - 3}`) : null);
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
    text: 'Give several people the same access at once, like a family group.',
    actions: [h('button.primary', { type: 'button', onclick: newGroup }, icon('plus'), 'New group')],
  });

  const rows = data.groups.map((g) => {
    const m = g.members.length;
    return h('li.pp-group',
      h('span.list-media.pp-group-icon', icon('users')),
      h('span.list-text',
        h('span.list-title', g.name),
        h('span.list-sub.wrap', m ? [`${m} ${m === 1 ? 'person' : 'people'}: `, memberLinks(g.members, byName)] : 'Nobody is in this group yet.')),
      h('span.list-side',
        faces(g.members, byName),
        h('button.sm', { type: 'button', onclick: () => groupDialog(g, people, refresh) }, 'Change'),
        h('button.sm.ghost.danger', { type: 'button', onclick: () => deleteGroupDialog(g, refresh) }, 'Delete')));
  });

  mount(el, head, tabs('groups', true, { people: people.length, groups: n }),
    n ? card({ title: 'Groups on this NAS', sub: `${n} ${n === 1 ? 'group' : 'groups'}`, cls: 'pp-groups-card' }, list(rows, { cls: 'pp-groups' }))
      : card({}, empty({ icon: 'users', title: 'No groups yet' }, 'You don’t need groups to share folders, but they save time when several people should get the same access.',
        h('button', { type: 'button', onclick: newGroup }, 'New group'))));
}
