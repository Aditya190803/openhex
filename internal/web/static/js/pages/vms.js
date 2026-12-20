// Virtual machine pages. Owned by the vms feature.
//   /vms         every virtual machine (and Linux containers on TrueNAS 27)
//   /vms/new     step-by-step wizard to make one
//   /vms/<id>    one virtual machine: power, screen, size, disc, hardware
import { h, mount, empty, link, icon } from '../ui.js';
import { renderList } from './vms/list.js';
import { renderWizard } from './vms/wizard.js';
import { renderDetail } from './vms/detail.js';

export default {
  path: '/vms',
  title: 'Virtual machines',
  icon: 'monitor',
  nav: true,
  async render(el, ctx) {
    const [section, extra] = ctx.parts || [];
    if (!section) return renderList(el, ctx);
    if (section === 'new' && !extra) return renderWizard(el, ctx);
    if (/^\d+$/.test(section) && !extra) return renderDetail(el, ctx, section);
    mount(el, h('div.page-head', h('div', h('h1', 'Not found'))),
      empty({ icon: 'monitor', title: 'There is nothing here' }, null, link('/vms', h('span.button', icon('arrow-left'), 'Back to Virtual machines'))));
  },
};
