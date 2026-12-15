// Storage page. Owned by the storage feature.
import { h, mount, empty } from '../ui.js';

export default {
  path: '/storage',
  title: 'Storage',
  icon: '◫',
  nav: true,
  async render(el) {
    mount(el, h('h1', 'Storage'), empty('Coming soon', 'This part of OpenHex is being built.'));
  },
};
