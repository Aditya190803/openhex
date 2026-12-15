// Home page. Owned by the system feature.
import { h, mount, empty } from '../ui.js';

export default {
  path: '/',
  title: 'Home',
  icon: '⌂',
  nav: true,
  async render(el) {
    mount(el, h('h1', 'Home'), empty('Coming soon', 'This part of OpenHex is being built.'));
  },
};
