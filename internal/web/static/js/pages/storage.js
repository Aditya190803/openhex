// Storage pages. Owned by the storage feature.
//   /storage                 pools, free disks, boot drive
//   /storage/pools/<name>    one pool: repair, grow, spares, danger zone
//   /storage/disks           every disk with a plain health verdict
//   /storage/disks/<name>    one disk
import { h, mount, empty, link, icon } from '../ui.js';
import { renderOverview } from './storage/overview.js';
import { renderPool } from './storage/pool.js';
import { renderDisks, renderDisk } from './storage/disks.js';

export default {
  path: '/storage',
  title: 'Storage',
  icon: 'hard-drive',
  nav: true,
  async render(el, ctx) {
    const [section, name] = ctx.parts || [];
    if (!section) return renderOverview(el, ctx);
    if (section === 'disks' && !name) return renderDisks(el, ctx);
    if (section === 'disks') return renderDisk(el, ctx, name);
    if (section === 'pools' && name) return renderPool(el, ctx, name);
    mount(el, h('h1', 'Not found'), empty({ icon: 'search', title: 'There is nothing here' }, null, link('/storage', h('span.button', icon('arrow-left'), 'Back to Storage'))));
  },
};
