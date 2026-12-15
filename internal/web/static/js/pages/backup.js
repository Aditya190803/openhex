// Backups page. Owned by the backup feature.
import { h, mount, empty } from '../ui.js';

export default {
  path: '/backup',
  title: 'Backups',
  icon: '⟲',
  nav: true,
  async render(el) {
    mount(el, h('h1', 'Backups'), empty('Coming soon', 'This part of OpenHex is being built.'));
  },
};
