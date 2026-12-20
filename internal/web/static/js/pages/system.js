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
import { h, mount, link, get, icon, notFound, pageHead, pill } from '../ui.js';
import { sections, uptimeText } from './system/common.js';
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
    notFound(el, { back: { href: '/system', label: 'Settings' } });
  },
};

// Each section's current value on the overview. Every read is optional:
// when one fails the row shows the section's usual description instead.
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

// The port OpenHex reaches the NAS through, or the first one with a cable in.
const mainPort = (d) => d.network && (d.network.ports.find((p) => p.openhex) || d.network.ports.find((p) => p.link));

// { text, status } per section: text is the current value in a few words,
// status a dot and a word shown only when something needs a look.
function statuses(d, meta) {
  const out = {};
  const port = mainPort(d);
  if (d.general) out.general = { text: `Called ${d.general.hostname}, time zone ${d.general.timezone}` };
  if (d.network) {
    const up = d.network.ports.filter((p) => p.link).length;
    out.network = port && port.addresses.length
      ? { text: `${port.addresses[0].split('/')[0]}, ${port.dhcp ? 'automatic address' : 'fixed address'}` }
      : { text: `${up} of ${d.network.ports.length} ports connected` };
    if (d.network.pending) out.network.status = pill('Testing a change', 'warn');
  }
  if (d.update) out.updates = { text: `TrueNAS ${d.update.current || 'version unknown'}${d.update.autocheck ? ', checked every night' : ''}` };
  if (d.services) {
    const on = d.services.filter((s) => s.enabled);
    out.services = { text: on.length ? `${on.length} of ${d.services.length} turned on` : 'All turned off' };
  }
  if (d.alerts) {
    const open = d.alerts.filter((a) => !a.dismissed);
    const worst = open.some((a) => a.tone === 'bad') ? 'bad' : open.some((a) => a.tone === 'warn') ? 'warn' : '';
    out.alerts = { text: open.length ? `${open.length} open` : 'Nothing open' };
    if (worst) out.alerts.status = pill(worst === 'bad' ? 'Problem' : 'Needs a look', worst);
  }
  if (d.email) out.email = { text: d.email.configured && d.email.send_to ? `Sending to ${d.email.send_to}` : 'Not set up yet' };
  if (d.ups) {
    const s = d.ups.status;
    out.ups = { text: !d.ups.configured ? 'Not set up' : s ? s.text : d.ups.running ? 'Watching the UPS' : 'Monitoring is off' };
    if (s && (s.tone === 'warn' || s.tone === 'bad')) out.ups.status = pill('Check', s.tone);
  }
  if (d.about && d.about.uptime_seconds) out.power = { text: `Running for ${uptimeText(d.about.uptime_seconds)}` };
  const product = d.about ? d.about.product || d.about.hostname : null;
  if (meta.version) out.about = { text: `OpenHex ${meta.version}${product ? ` on ${product}` : ''}` };
  return out;
}

// One sentence about the NAS for the page head.
function nasSentence(d) {
  const a = d.about || {};
  const g = d.general || {};
  const name = g.hostname || a.hostname;
  const version = a.truenas_version || (d.update && d.update.current);
  const port = mainPort(d);
  const ip = port && port.addresses[0] ? port.addresses[0].split('/')[0] : null;
  if (!name) return 'Everything about the NAS itself.';
  const on = a.uptime_seconds ? ` and has been on for ${uptimeText(a.uptime_seconds)}` : '';
  return `Your NAS, ${name}, runs ${version ? `TrueNAS ${version}` : 'TrueNAS'}${ip ? ` at ${ip}` : ''}${on}.`;
}

async function renderOverview(el, ctx) {
  const keys = Object.keys(reads);
  const got = await Promise.allSettled(keys.map((k) => get(reads[k])));
  const d = {};
  keys.forEach((k, i) => { if (got[i].status === 'fulfilled') d[k] = got[i].value; });
  const meta = (ctx && ctx.meta) || {};
  const st = statuses(d, meta);

  const row = (s) => {
    const status = st[s.id] || {};
    return h('li', link(`/system/${s.id}`,
      h('span.sys-nav-text', h('span.sys-nav-title', s.title), h('span.sys-nav-value', status.text || s.about)),
      status.status || null,
      h('span.sys-chev', icon('chevron-right'))));
  };
  const groups = [...new Set(sections.map((s) => s.group))];

  mount(el, h('div.sys-page',
    pageHead({ title: 'Settings', text: nasSentence(d) }),
    groups.map((g) => h('section.sys-block',
      h('h2', g),
      h('div.card.sys-panel.sys-menu', h('ul', sections.filter((s) => s.group === g).map(row)))))));
}
