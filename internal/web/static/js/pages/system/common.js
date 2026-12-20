// Helpers shared by the settings pages and the home page.
import { h, link, bytes, icon } from '../../ui.js';

// The settings sections, in menu order. icon and tone set the tile beside
// each one; group sorts them on the overview.
export const sections = [
  { id: 'general', title: 'Name and time', about: 'Your NAS\'s name on the network and its time zone.', icon: 'server', tone: 'accent', group: 'This NAS' },
  { id: 'network', title: 'Network', about: 'How the NAS connects: automatic or fixed address, router and DNS.', icon: 'network', tone: 'teal', group: 'This NAS' },
  { id: 'updates', title: 'Updates', about: 'Check for a new TrueNAS version and install it.', icon: 'download', tone: 'violet', group: 'This NAS' },
  { id: 'services', title: 'Services', about: 'Turn file sharing, remote access and UPS monitoring on or off.', icon: 'layers', tone: 'accent', group: 'This NAS' },
  { id: 'alerts', title: 'Alerts', about: 'Everything TrueNAS has noticed, and what you dismissed.', icon: 'bell', tone: 'warn', group: 'Alerts' },
  { id: 'email', title: 'Email', about: 'Get alerts by email.', icon: 'mail', tone: 'violet', group: 'Alerts' },
  { id: 'ups', title: 'UPS', about: 'Shut down safely in a power cut when a battery backup is plugged in.', icon: 'battery-charging', tone: 'ok', group: 'Power and safety' },
  { id: 'backup', title: 'Settings backup', about: 'Download a copy of all TrueNAS settings.', icon: 'save', tone: 'teal', group: 'Power and safety' },
  { id: 'power', title: 'Restart or shut down', about: 'Restart the NAS or turn it off safely.', icon: 'power', tone: 'bad', group: 'Power and safety' },
  { id: 'about', title: 'About', about: 'Versions, hardware and where OpenHex comes from.', icon: 'info', tone: '', group: 'Power and safety' },
];

export const section = (id) => sections.find((s) => s.id === id);

// A tone tile with a section's (or any) icon.
export function tile(name, tone, big) {
  return h('span.tone-tile' + (tone ? '.' + tone : '') + (big ? '.big' : ''), icon(name));
}

// The settings menu beside (wide screens) or above (narrow screens) each section.
export function subnav(current) {
  const item = (href, ic, text) => {
    const a = link(href, h('span.sys-nav-ico', icon(ic)), h('span', text));
    if (href === (current ? `/system/${current}` : '/system')) a.setAttribute('aria-current', 'page');
    return h('li', a);
  };
  return h('nav.sys-nav', { 'aria-label': 'Settings sections' },
    h('ul', item('/system', 'layout-grid', 'Overview'), sections.map((s) => item(`/system/${s.id}`, s.icon, s.title))));
}

// A page heading with the settings menu (kept for any caller that wants the
// plain heading; settings pages use page()).
export function head(current, title, text, ...actions) {
  return [subnav(current), heading(current, title, text, actions)];
}

function heading(current, title, text, actions) {
  const s = section(current);
  return h('div.page-head.sys-head',
    h('div.sys-head-main',
      s ? tile(s.icon, s.tone, true) : null,
      h('div', h('h1', title), text ? h('p.muted', text) : null)),
    actions && actions.length ? h('div.actions', actions) : null);
}

// A whole settings page: menu, back link, heading and content.
//   page('general', { title, text, actions: [button] }, card, card)
export function page(current, { title, text, actions = [] }, ...content) {
  return h('div.sys-layout',
    subnav(current),
    h('div.sys-main',
      backLink(),
      heading(current, title, text, actions),
      h('div.sys-body', content)));
}

function backLink() {
  const a = link('/system', icon('chevron-left'), 'All settings');
  a.className = 'back-link sys-back';
  return a;
}

// A card with a header: cardHead('bell', 'warn', 'Title', 'muted line', right).
export function cardHead(ic, tone, title, sub, ...right) {
  return h('div.card-head',
    h('div.card-title', tile(ic, tone), h('div.sys-ct', h('h2', title), sub ? h('p.sys-sub', sub) : null)),
    right.length ? h('div.sys-head-right', right) : null);
}

// A settings row: label and description on the left, control on the right.
// With a label element around it so clicking the words focuses the control.
export function settingRow(label, help, control, { wide = false, tag = 'label' } = {}) {
  return h(`${tag}.sys-row${wide ? '.wide' : ''}`,
    h('span.sys-row-text', h('span.sys-row-label', label), help ? h('span.sys-row-help', help) : null),
    h('span.sys-row-control', control));
}

// A toggle switch around a checkbox input.
export function switchFor(input) {
  input.classList.add('sys-switch');
  return h('span.sys-toggle', input, h('span.sys-switch-track', { 'aria-hidden': 'true' }));
}

// The bottom bar of a card holding its buttons.
export function cardFoot(...kids) {
  return h('div.sys-foot', kids);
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
  return h('a.sys-out', { href, target: '_blank', rel: 'noopener noreferrer' }, text, icon('external-link'));
}

// A list of label/value pairs.
export function facts(rows) {
  return h('dl.kv.sys-facts', rows.filter((r) => r[1] !== null && r[1] !== undefined && r[1] !== '')
    .map(([k, v]) => [h('dt', k), h('dd', v)]));
}
