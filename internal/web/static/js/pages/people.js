// People page. Owned by the people feature.
import { h, mount, empty } from '../ui.js';

export default {
  path: '/people',
  title: 'People',
  icon: '☺',
  nav: true,
  async render(el) {
    mount(el, h('h1', 'People'), empty('Coming soon', 'This part of OpenHex is being built.'));
  },
};
