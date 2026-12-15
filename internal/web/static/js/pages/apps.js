// Apps page. Owned by the apps feature.
import { h, mount, empty } from '../ui.js';

export default {
  path: '/apps',
  title: 'Apps',
  icon: '▦',
  nav: true,
  async render(el) {
    mount(el, h('h1', 'Apps'), empty('Coming soon', 'This part of OpenHex is being built.'));
  },
};
