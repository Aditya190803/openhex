// Apps pages. Owned by the apps feature.
//   /apps                     where apps live, installed apps and their actions
//   /apps/catalog             browse and search the TrueNAS app catalog
//   /apps/catalog/<name>      one catalog app with a friendly install form
//   /apps/installed/<name>    one installed app: state, parts, folders, problems
//   /apps/custom              install a custom app from Docker Compose YAML
//   /apps/remote              access from anywhere (Tailscale or WireGuard)
import { h, mount, empty, link, icon } from '../ui.js';
import { renderOverview } from './apps/overview.js';
import { renderCatalog, renderCatalogApp } from './apps/catalog.js';
import { renderInstalled } from './apps/installed.js';
import { renderCustom } from './apps/custom.js';
import { renderRemote } from './apps/remote.js';

export default {
  path: '/apps',
  title: 'Apps',
  icon: 'layout-grid',
  nav: true,
  async render(el, ctx) {
    const [section, name] = ctx.parts || [];
    if (!section) return renderOverview(el, ctx);
    if (section === 'catalog' && !name) return renderCatalog(el, ctx);
    if (section === 'catalog') return renderCatalogApp(el, ctx, name);
    if (section === 'installed' && name) return renderInstalled(el, ctx, name);
    if (section === 'custom') return renderCustom(el, ctx);
    if (section === 'remote') return renderRemote(el, ctx);
    mount(el, h('h1', 'Not found'), empty({ icon: 'layout-grid', title: 'There is nothing here' }, null, link('/apps', h('span.button', icon('arrow-left'), 'Back to Apps'))));
  },
};
