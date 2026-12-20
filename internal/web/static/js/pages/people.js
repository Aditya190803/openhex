// People pages. Owned by the people feature.
//   /people                    everyone with an account
//   /people/person/<username>  change one person
//   /people/groups             simple groups
//   /people/me                 my own password and two-step sign-in
import { h, mount, empty, link, icon, notFound } from '../ui.js';
import { renderPeople } from './people/list.js';
import { renderPerson } from './people/person.js';
import { renderGroups } from './people/groups.js';
import { renderMe } from './people/me.js';

export default {
  path: '/people',
  title: 'People',
  icon: 'users',
  nav: true,
  async render(el, ctx) {
    const [section, name] = ctx.parts || [];
    if (!section) return renderPeople(el, ctx);
    if (section === 'person' && name) return renderPerson(el, ctx, name);
    if (section === 'groups' && !name) return renderGroups(el, ctx);
    if (section === 'me' && !name) return renderMe(el, ctx);
    notFound(el, { back: { href: '/people', label: 'People' }, icon: 'users', text: 'This people page does not exist.' });
  },
};
