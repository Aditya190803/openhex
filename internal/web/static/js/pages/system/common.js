// Helpers shared by the settings pages and the home page.
import { h, link, bytes } from '../../ui.js';

// The settings sections, in menu order.
export const sections = [
  { id: 'general', title: 'Name and time', about: 'Your NAS\'s name on the network and its time zone.' },
  { id: 'network', title: 'Network', about: 'How the NAS connects: automatic or fixed address, router and DNS.' },
  { id: 'updates', title: 'Updates', about: 'Check for a new TrueNAS version and install it.' },
  { id: 'services', title: 'Services', about: 'Turn file sharing, remote access and UPS monitoring on or off.' },
  { id: 'ups', title: 'UPS', about: 'Shut down safely in a power cut when a battery backup is plugged in.' },
  { id: 'alerts', title: 'Alerts', about: 'Everything TrueNAS has noticed, and what you dismissed.' },
  { id: 'email', title: 'Email', about: 'Get alerts by email.' },
  { id: 'backup', title: 'Settings backup', about: 'Download a copy of all TrueNAS settings.' },
  { id: 'power', title: 'Restart or shut down', about: 'Restart the NAS or turn it off safely.' },
  { id: 'about', title: 'About', about: 'Versions, hardware and where OpenHex comes from.' },
];

// The settings menu shown above each section.
export function subnav(current) {
  const nav = h('nav.sys-tabs', { 'aria-label': 'Settings sections' },
    link('/system', 'Overview'),
    sections.map((s) => link(`/system/${s.id}`, s.title)));
  for (const a of nav.querySelectorAll('a')) {
    if (a.getAttribute('href') === (current ? `/system/${current}` : '/system')) a.setAttribute('aria-current', 'page');
  }
  return nav;
}

// A page heading with the settings menu.
export function head(current, title, text, ...actions) {
  return [subnav(current), h('div.page-head',
    h('div', h('h1', title), text ? h('p.muted', text) : null),
    actions.length ? h('div.actions', actions) : null)];
}

// "3 days, 4 hours" from seconds.
export function uptimeText(sec) {
  sec = Math.max(0, Math.floor(sec));
  const d = Math.floor(sec / 86400);
  const hr = Math.floor((sec % 86400) / 3600);
  const m = Math.floor((sec % 3600) / 60);
  const part = (n, w) => `${n} ${w}${n === 1 ? '' : 's'}`;
  if (d) return hr ? `${part(d, 'day')}, ${part(hr, 'hour')}` : part(d, 'day');
  if (hr) return m ? `${part(hr, 'hour')}, ${part(m, 'minute')}` : part(hr, 'hour');
  return part(m, 'minute');
}

// Bytes per second as text.
export function rate(n) {
  if (n === null || n === undefined) return '–';
  return `${bytes(n)}/s`;
}

// A link that leaves OpenHex (opens in a new tab).
export function outside(href, text) {
  return h('a', { href, target: '_blank', rel: 'noopener noreferrer' }, text);
}

// A list of label/value pairs.
export function facts(rows) {
  return h('dl.sys-facts', rows.filter((r) => r[1] !== null && r[1] !== undefined && r[1] !== '')
    .map(([k, v]) => [h('dt', k), h('dd', v)]));
}
