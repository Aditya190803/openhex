// Shared folders page. Owned by the shares feature.
import { h, mount, empty } from '../ui.js';

export default {
  path: '/shares',
  title: 'Shared folders',
  icon: '▤',
  nav: true,
  async render(el) {
    mount(el, h('h1', 'Shared folders'), empty('Coming soon', 'This part of OpenHex is being built.'));
  },
};
