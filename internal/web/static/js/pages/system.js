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
import { h, mount, link, get, put, notFound, badge, card, list, listRow, modal, field, toast, icon } from '../ui.js';
import { sections, groups, uptimeText, page, mainPort } from './system/common.js';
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

// { text, status } per section: text is the current value in a few words,
// status a dot and a word shown only when something needs a look.
function statuses(d, meta) {
  const out = {};
  const port = mainPort(d.network);
  if (d.general) out.general = { text: `Called ${d.general.hostname}, time zone ${d.general.timezone}` };
  if (d.network) {
    const up = d.network.ports.filter((p) => p.link).length;
    out.network = port && port.addresses.length
      ? { text: `${port.addresses[0].split('/')[0]}, ${port.dhcp ? 'automatic address' : 'fixed address'}` }
      : { text: `${up} of ${d.network.ports.length} ports connected` };
    if (d.network.pending) out.network.status = badge('warn', 'Testing a change');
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
    if (worst) out.alerts.status = badge(worst, worst === 'bad' ? 'Problem' : 'Needs a look');
  }
  if (d.email) out.email = { text: d.email.configured && d.email.send_to ? `Sending to ${d.email.send_to}` : 'Not set up yet' };
  if (d.ups) {
    const s = d.ups.status;
    out.ups = { text: !d.ups.configured ? 'Not set up' : s ? s.text : d.ups.running ? 'Watching the UPS' : 'Monitoring is off' };
    if (s && (s.tone === 'warn' || s.tone === 'bad')) out.ups.status = badge(s.tone, 'Check');
  }
  if (d.about && d.about.uptime_seconds) out.power = { text: `Running for ${uptimeText(d.about.uptime_seconds)}` };
  const product = d.about ? d.about.product || d.about.hostname : null;
  if (meta.version) out.about = { text: `OpenHex ${meta.version}${product ? ` on ${product}` : ''}` };
  return out;
}

// The NAS's card at the top of the overview: its mark, name and the few
// facts people look for, with Rename and About.
function identityCard(d, meta, refresh) {
  const a = d.about || {};
  const g = d.general || {};
  const name = g.hostname || a.hostname || 'Your NAS';
  const version = a.truenas_version || (d.update && d.update.current);
  const port = mainPort(d.network);
  const ip = port && port.addresses[0] ? port.addresses[0].split('/')[0] : null;
  const model = [a.manufacturer, a.product].filter(Boolean).join(' ');
  const about = link('/system/about', 'About');
  about.className = 'button sm ghost';
  const fact = (label, value, mono) => (value ? h('div.sys-id-fact', h('span.sys-id-label', label), h('span.sys-id-value' + (mono ? '.mono' : ''), value)) : null);
  return card({ cls: 'sys-id', label: 'This NAS' },
    h('div.sys-id-top',
      h('span.sys-id-mark', h('img', { src: '/img/logo.svg', alt: '', width: 32, height: 32 })),
      h('div.sys-id-name',
        h('h2', name),
        h('p', model ? `${model}, managed by OpenHex${meta.version ? ` ${meta.version}` : ''}` : `Managed by OpenHex${meta.version ? ` ${meta.version}` : ''}`)),
      h('div.sys-id-actions',
        about,
        g.hostname ? h('button.sm', { type: 'button', onclick: () => renameDialog(g.hostname, refresh) }, icon('pencil'), 'Rename') : null)),
    h('div.sys-id-facts',
      fact('TrueNAS', version || 'Unknown'),
      fact('Address', ip, true),
      fact('Running for', a.uptime_seconds ? uptimeText(a.uptime_seconds) : null),
      fact('Time zone', g.timezone)));
}

function renameDialog(current, refresh) {
  const input = h('input', { name: 'hostname', value: current, required: true, maxlength: 63, autocomplete: 'off', spellcheck: 'false' });
  const d = modal({ title: 'Rename this NAS', body: [
    h('p', 'The name computers on your network see, for example in a Windows or Mac file browser.'),
    field('Name', input, 'Letters, numbers and dashes, no spaces.'),
  ], actions: [{ label: 'Rename', primary: true, onclick: async () => {
    const v = input.value.trim();
    if (!v || v === current) return true;
    await put('/api/system/general', { hostname: v });
    toast('Renamed. Computers may take a minute to see the new name.');
    refresh();
    return true;
  } }] });
  setTimeout(() => { input.focus(); input.select(); }, 0);
  return d;
}

async function renderOverview(el, ctx) {
  const keys = Object.keys(reads);
  const got = await Promise.allSettled(keys.map((k) => get(reads[k])));
  const d = {};
  keys.forEach((k, i) => { if (got[i].status === 'fulfilled') d[k] = got[i].value; });
  const meta = (ctx && ctx.meta) || {};
  const st = statuses(d, meta);
  const refresh = () => renderOverview(el, ctx);

  const row = (s) => {
    const status = st[s.id] || {};
    return listRow({ href: `/system/${s.id}`, media: s.icon, title: s.title, sub: status.text || s.about, side: status.status || null });
  };

  mount(el, page('', { title: 'Settings', text: 'Everything about the NAS itself: its name, network, updates and power.' },
    identityCard(d, meta, refresh),
    groups().map((g) => card({ title: g, cls: 'sys-group' }, list(sections.filter((s) => s.group === g).map(row))))));
}
