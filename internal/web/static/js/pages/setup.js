// Set up storage page. Owned by the storage feature.
import { h, mount, empty } from '../ui.js';

export default {
  path: '/setup',
  title: 'Set up storage',
  icon: '✦',
  nav: false,
  async render(el) {
    mount(el, h('h1', 'Set up storage'), empty('Coming soon', 'This part of OpenHex is being built.'));
  },
};
