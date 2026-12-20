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
import { h, mount, empty, link, get, icon } from '../ui.js';
import { sections, tile, uptimeText } from './system/common.js';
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
    if (!section) return renderOverview(el, ctx);
    const fn = routes[section];
    if (fn) return fn(el, ctx);
    mount(el, h('h1', 'Not found'), empty({ icon: 'circle-question-mark', title: 'There is nothing here' }, null,
      link('/system', h('span.button', icon('arrow-left'), 'Back to Settings'))));
  },
};

// Each section's one-line status on the overview. Every read is optional:
// when one fails the tile shows its usual description instead.
const reads = {
  general: '/api/system/general',
  network: '/api/system/network',
  update: '/api/system/update',
  services: '/api/system/services',
  ups: '/api/system/ups',
  alerts: '/api/system/alerts',
  email: '/api/system/email',
  about: '/api/system/about',
};

function statuses(d, meta) {
  const out = {};
  const port = d.network && (d.network.ports.find((p) => p.openhex) || d.network.ports.find((p) => p.link));
  if (d.general) out.general = { text: `${d.general.hostname} · ${d.general.timezone}` };
  if (d.network) {
    const up = d.network.ports.filter((p) => p.link).length;
    out.network = port && port.addresses.length
      ? { text: `${port.addresses[0].split('/')[0]} · ${port.dhcp ? 'automatic address' : 'fixed address'}` }
      : { text: `${up} of ${d.network.ports.length} ports connected` };
    if (d.network.pending) out.network.badge = ['Testing', 'warn'];
  }
  if (d.update) out.updates = { text: `TrueNAS ${d.update.current || 'unknown'}${d.update.autocheck ? ' · checks nightly' : ''}` };
  if (d.services) {
    const on = d.services.filter((s) => s.enabled);
    out.services = { text: on.length ? `${on.length} of ${d.services.length} on` : 'All off' };
  }
  if (d.alerts) {
    const open = d.alerts.filter((a) => !a.dismissed);
    const worst = open.some((a) => a.tone === 'bad') ? 'bad' : open.some((a) => a.tone === 'warn') ? 'warn' : 'info';
    out.alerts = open.length ? { text: `${open.length} open`, badge: [String(open.length), worst] } : { text: 'Nothing open' };
  }
  if (d.email) out.email = d.email.configured && d.email.send_to ? { text: `Sending to ${d.email.send_to}` } : { text: 'Not set up yet' };
  if (d.ups) {
    out.ups = !d.ups.configured ? { text: 'Not set up' }
      : d.ups.status ? { text: d.ups.status.text, badge: [d.ups.status.tone === 'ok' ? 'OK' : 'Check', d.ups.status.tone] }
        : { text: d.ups.running ? 'Monitoring' : 'Monitoring is off' };
  }
  if (d.about && d.about.uptime_seconds) out.power = { text: `Running for ${uptimeText(d.about.uptime_seconds)}` };
  out.about = { text: [meta.version ? `OpenHex ${meta.version}` : null, d.about ? d.about.product || d.about.hostname : null].filter(Boolean).join(' · ') || null };
  return out;
}

async function renderOverview(el, ctx) {
  const keys = Object.keys(reads);
  const got = await Promise.allSettled(keys.map((k) => get(reads[k])));
  const d = {};
  keys.forEach((k, i) => { if (got[i].status === 'fulfilled') d[k] = got[i].value; });
  const meta = (ctx && ctx.meta) || {};
  const st = statuses(d, meta);

  const tileFor = (s) => {
    const status = st[s.id] || {};
    return link(`/system/${s.id}`,
      h('div.sys-tile',
        tile(s.icon, s.tone),
        h('div.sys-tile-text',
          h('h3', s.title),
          h('p.sys-tile-status', status.text || s.about)),
        status.badge ? h('span.count-badge.' + status.badge[1], status.badge[0]) : null,
        h('span.sys-chev', icon('chevron-right'))));
  };
  const groups = [...new Set(sections.map((s) => s.group))];

  mount(el,
    h('div.page-head',
      h('div', h('h1', 'Settings'), h('p.muted', 'Everything about the NAS itself. Pick a section.'))),
    hero(d, meta),
    h('div.sys-overview', groups.map((g) => h('section.sys-group',
      h('h2.sys-group-title', g),
      h('div.sys-tiles', sections.filter((s) => s.group === g).map(tileFor))))));
}

// The NAS at a glance, above the sections.
function hero(d, meta) {
  const a = d.about || {};
  const g = d.general || {};
  const port = d.network && (d.network.ports.find((p) => p.openhex) || d.network.ports.find((p) => p.link));
  const name = g.hostname || a.hostname;
  if (!name) return null;
  const chip = (ic, text) => (text ? h('span.sys-chip', icon(ic), text) : null);
  return h('section.card.sys-hero',
    h('div.sys-hero-icon', icon('server')),
    h('div.sys-hero-text',
      h('h2', name),
      h('p.muted', [a.manufacturer, a.product].filter(Boolean).join(' ') || 'Your NAS'),
      h('div.sys-chips',
        chip('package', a.truenas_version || (d.update && d.update.current) ? `TrueNAS ${a.truenas_version || d.update.current}` : null),
        chip('globe', port && port.addresses[0] ? port.addresses[0].split('/')[0] : null),
        chip('clock', g.timezone),
        chip('activity', a.uptime_seconds ? `Up ${uptimeText(a.uptime_seconds)}` : null),
        chip('sparkles', meta.version ? `OpenHex ${meta.version}` : null))),
    h('div.sys-hero-actions',
      link('/system/general', h('span.button', icon('pencil'), 'Rename')),
      link('/system/about', h('span.button.ghost', icon('info'), 'About'))));
}
