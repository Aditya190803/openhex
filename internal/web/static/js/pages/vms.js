// Virtual machines page. Owned by the vms feature.
import { h, mount, empty } from '../ui.js';

export default {
  path: '/vms',
  title: 'Virtual machines',
  icon: '▣',
  nav: true,
  async render(el) {
    mount(el, h('h1', 'Virtual machines'), empty('Coming soon', 'This part of OpenHex is being built.'));
  },
};
