// Helpers shared by the settings pages and the home page.
import { h, bytes, icon, pageHead } from '../../ui.js';

// The settings sections, in the overview's order. group sorts them there.
export const sections = [
  { id: 'general', title: 'Name and time', about: 'Your NAS\'s name on the network and its time zone.', group: 'This NAS' },
  { id: 'network', title: 'Network', about: 'How the NAS connects: automatic or fixed address, router and DNS.', group: 'This NAS' },
  { id: 'updates', title: 'Updates', about: 'Check for a new TrueNAS version and install it.', group: 'This NAS' },
  { id: 'services', title: 'Services', about: 'Turn file sharing, remote access and UPS monitoring on or off.', group: 'This NAS' },
  { id: 'alerts', title: 'Alerts', about: 'Everything TrueNAS has noticed, and what you dismissed.', group: 'Alerts and email' },
  { id: 'email', title: 'Email', about: 'Get alerts by email.', group: 'Alerts and email' },
  { id: 'ups', title: 'UPS', about: 'Shut down safely in a power cut when a battery backup is plugged in.', group: 'Power and safety' },
  { id: 'backup', title: 'Settings backup', about: 'Download a copy of all TrueNAS settings.', group: 'Power and safety' },
  { id: 'power', title: 'Restart or shut down', about: 'Restart the NAS or turn it off safely.', group: 'Power and safety' },
  { id: 'about', title: 'About', about: 'Versions, hardware and where OpenHex comes from.', group: 'Power and safety' },
];

export const section = (id) => sections.find((s) => s.id === id);

// A whole settings page: breadcrumb back to Settings, the page head, then content.
//   page('general', { title, text, actions: [button] }, block, block)
export function page(current, { title, text, actions = [] }, ...content) {
  return h('div.sys-page',
    pageHead({ title, text, back: { href: '/system', label: 'Settings' }, actions,
      help: current === 'updates' ? 'updates' : null }),
    h('div.sys-body', content));
}

// A section of a settings page: a plain heading, an optional line, then content.
export function block(title, text, ...content) {
  return h('section.sys-block', title ? h('h2', title) : null, text ? h('p.sys-lead', text) : null, content);
}

// A panel that groups a list of settings rows or a form.
export function panel(...kids) {
  return h('div.card.sys-panel', kids);
}

// A heading inside a panel: cardHead(icon, tone, 'Title', 'muted line', right).
// icon and tone are accepted for older callers and not drawn.
export function cardHead(ic, tone, title, sub, ...right) {
  void ic; void tone;
  return h('div.sys-card-head',
    h('div.sys-ct', h('h2', title), sub ? h('p.sys-sub', sub) : null),
    right.length ? h('div.sys-head-right', right) : null);
}

// A settings row: label and description on the left, control on the right.
// With a label element around it so clicking the words focuses the control.
export function settingRow(label, help, control, { wide = false, tag = 'label' } = {}) {
  return h(`${tag}.sys-row${wide ? '.wide' : ''}`,
    h('span.sys-row-text', h('span.sys-row-label', label), help ? h('span.sys-row-help', help) : null),
    control ? h('span.sys-row-control', control) : null);
}

// A toggle switch around a checkbox input.
export function switchFor(input) {
  input.classList.add('sys-switch');
  return h('span.sys-toggle', input, h('span.sys-switch-track', { 'aria-hidden': 'true' }));
}

// The bottom of a panel holding its buttons.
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

// A link that leaves OpenHex (opens in a new tab). The small icon says so.
export function outside(href, text) {
  return h('a.sys-out', { href, target: '_blank', rel: 'noopener noreferrer' }, text, icon('external-link'));
}

// A list of label/value pairs, inside a panel.
export function facts(rows) {
  return h('dl.sys-facts', rows.filter((r) => r[1] !== null && r[1] !== undefined && r[1] !== '')
    .map(([k, v]) => [h('dt', k), h('dd', v)]));
}
