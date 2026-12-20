// Helpers shared by the settings pages.
//
// Every settings page has the same frame: on a computer a 220px list of the
// sections on the left (like System Settings or GitHub's settings) and the
// page on the right; on a phone the overview is the list and each section is a
// page of its own with a back link. Content is cards of settings rows: words
// on the left, the control on the right, Save in the card's foot.
import { h, bytes, icon, link, pageHead, card, listRow } from '../../ui.js';

// The settings sections, in the overview's order. group sorts them there.
export const sections = [
  { id: 'general', title: 'Name and time', icon: 'sliders-horizontal', about: 'Your NAS\'s name on the network and its time zone.', group: 'This NAS' },
  { id: 'network', title: 'Network', icon: 'network', about: 'How the NAS connects: automatic or fixed address, router and DNS.', group: 'This NAS' },
  { id: 'updates', title: 'Updates', icon: 'refresh-cw', about: 'Check for a new TrueNAS version and install it.', group: 'This NAS' },
  { id: 'services', title: 'Services', icon: 'toggle-left', about: 'Turn file sharing, remote access and UPS monitoring on or off.', group: 'This NAS' },
  { id: 'alerts', title: 'Alerts', icon: 'bell', about: 'Everything TrueNAS has noticed, and what you dismissed.', group: 'Alerts and email' },
  { id: 'email', title: 'Email', icon: 'mail', about: 'Get alerts by email.', group: 'Alerts and email' },
  { id: 'ups', title: 'UPS', icon: 'battery-charging', about: 'Shut down safely in a power cut when a battery backup is plugged in.', group: 'Power and safety' },
  { id: 'backup', title: 'Settings backup', icon: 'archive', about: 'Download a copy of all TrueNAS settings.', group: 'Power and safety' },
  { id: 'power', title: 'Restart or shut down', icon: 'power', about: 'Restart the NAS or turn it off safely.', group: 'Power and safety' },
  { id: 'about', title: 'About', icon: 'info', about: 'Versions, hardware and where OpenHex comes from.', group: 'Power and safety' },
];

export const section = (id) => sections.find((s) => s.id === id);
export const groups = () => [...new Set(sections.map((s) => s.group))];

// The side list of sections (computers only; phones use the overview).
export function sideNav(current) {
  const item = (href, ic, title, on) => {
    const a = link(href, icon(ic), h('span', title));
    if (on) a.setAttribute('aria-current', 'page');
    return h('li', a);
  };
  return h('nav.sys-side', { 'aria-label': 'Settings sections' },
    h('ul', item('/system', 'server', 'Overview', !current)),
    groups().map((g) => h('div.sys-side-group',
      h('p.sys-side-label', g),
      h('ul', sections.filter((s) => s.group === g).map((s) => item(`/system/${s.id}`, s.icon, s.title, s.id === current))))));
}

// A whole settings page: the side list, then the page head and the content.
//   page('general', { title, text, actions: [button] }, card, card)
export function page(current, { title, text, actions = [], badges }, ...content) {
  return h('div.sys-layout',
    sideNav(current),
    h('div.sys-main',
      pageHead({ title, text, badges, back: current ? { href: '/system', label: 'Settings' } : null, actions,
        help: current === 'updates' ? 'updates' : null }),
      h('div.sys-body', content)));
}

// Settings rows inside a card, edge to edge with hairlines between them.
export function rows(...kids) {
  return h('div.sys-rows.flush', kids);
}

// A settings row: label and hint on the left, the control on the right.
// A label element around it, so clicking the words focuses the control.
//   settingRow('NAS name', 'hint', input, { wide: true })   wide puts the control under the words
export function settingRow(label, help, control, { wide = false, tag = 'label' } = {}) {
  return h(`${tag}.sys-row${wide ? '.wide' : ''}`,
    h('span.sys-row-text', h('span.sys-row-label', label), help ? h('span.sys-row-help', help) : null),
    control ? h('span.sys-row-control', control) : null);
}

// A kit list row that is not a link: listRow's parts on the <li> itself, so
// the row fills the list (listRow nests a <div> that does not stretch).
export function staticRow(opts) {
  const li = listRow(opts);
  const inner = li.firstElementChild;
  if (!inner || inner.tagName !== 'DIV') return li;
  li.className = inner.className;
  li.replaceChildren(...inner.childNodes);
  return li;
}

// A card that is a form: card({ title, sub, foot }) built on a <form>, which
// never submits the old way (each Save button runs its own action).
export function formCard(opts, ...body) {
  const f = card({ ...opts, tag: 'form' }, ...body);
  f.addEventListener('submit', (e) => e.preventDefault());
  return f;
}

// A toggle switch around a checkbox input.
export function switchFor(input) {
  input.classList.add('sys-switch');
  input.setAttribute('role', 'switch');
  return h('span.sys-toggle', input, h('span.sys-switch-track', { 'aria-hidden': 'true' }));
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

// The port OpenHex reaches the NAS through, or the first one with a cable in.
export const mainPort = (n) => n && (n.ports.find((p) => p.openhex) || n.ports.find((p) => p.link));
