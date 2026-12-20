// Activity centre: what happened on the NAS. Owned by the system feature.
import { h, mount, empty } from '../ui.js';

export default {
  path: '/activity',
  title: 'Activity',
  icon: 'bell',
  nav: false,
  async render(el) {
    mount(el, h('div.page-head', h('div', h('h1', 'Activity'))), empty({ icon: 'bell', title: 'Nothing yet' }, 'Activity will show here.'));
  },
};
