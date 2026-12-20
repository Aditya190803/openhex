// Settings pages. Owned by the system feature.
//   /system             overview of every section
//   /system/general     NAS name and time zone
//   /system/network     ports, automatic or fixed address (test-and-confirm)
//   /system/updates     check for and install TrueNAS updates
//   /system/services    SMB, NFS, SSH and UPS on or off
//   /system/ups         battery backup setup and status
//   /system/alerts      every alert, dismiss or bring back
//   /system/email       email alerts
//   /system/backup      download the TrueNAS settings file
//   /system/power       restart or shut down
//   /system/about       versions and hardware
import { h, mount, empty, link } from '../ui.js';
import { sections, head } from './system/common.js';
import { renderGeneral } from './system/general.js';
import { renderNetwork } from './system/network.js';
import { renderUpdates } from './system/updates.js';
import { renderServices } from './system/services.js';
import { renderUPS } from './system/ups.js';
import { renderAlerts, renderEmail } from './system/alerts.js';
import { renderBackup } from './system/backup.js';
import { renderPower, renderAbout } from './system/power.js';

const routes = {
  general: renderGeneral,
  network: renderNetwork,
  updates: renderUpdates,
  services: renderServices,
  ups: renderUPS,
  alerts: renderAlerts,
  email: renderEmail,
  backup: renderBackup,
  power: renderPower,
  about: renderAbout,
};

export default {
  path: '/system',
  title: 'Settings',
  icon: 'settings',
  nav: true,
  async render(el, ctx) {
    const [section] = ctx.parts || [];
    if (!section) return renderOverview(el);
    const fn = routes[section];
    if (fn) return fn(el, ctx);
    mount(el, h('h1', 'Not found'), empty('There is nothing here', null, link('/system', h('span.button', 'Back to Settings'))));
  },
};

function renderOverview(el) {
  mount(el,
    head('', 'Settings', 'Everything about the NAS itself. Pick a section.'),
    h('div.cards.sys-overview', sections.map((s) => link(`/system/${s.id}`,
      h('div.card.sys-tile', h('h3', s.title), h('p.muted', s.about))))));
}
