// Settings page. Owned by the system feature.
import { h, mount, empty } from '../ui.js';

export default {
  path: '/system',
  title: 'Settings',
  icon: '⚙',
  nav: true,
  async render(el) {
    mount(el, h('h1', 'Settings'), empty('Coming soon', 'This part of OpenHex is being built.'));
  },
};
