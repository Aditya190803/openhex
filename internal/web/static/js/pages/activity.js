// Activity centre: what happened on the NAS, newest first, grouped by day.
// Owned by the system feature. Reads GET /api/activity (alerts, finished
// tasks, the audit log and available updates, merged and said in plain words
// on the server), marks items read with POST /api/activity/read and brings
// dismissed alerts back from the archive.
import * as ui from '../ui.js';
import { h, mount, get, post, link, empty, action, toast, ago, icon, card, badge } from '../ui.js';

// Filters: id, label, test.
const FILTERS = [
  ['all', 'All', () => true],
  ['problems', 'Problems', (i) => i.tone === 'bad' || i.tone === 'warn'],
  ['changes', 'Changes', (i) => i.kind === 'change' || i.kind === 'storage' || i.kind === 'login'],
  ['apps', 'Apps', (i) => i.kind === 'app'],
  ['backups', 'Backups', (i) => i.kind === 'backup'],
  ['updates', 'Updates', (i) => i.kind === 'update'],
];

// The time of day, in the browser's language.
function clock(d) {
  if (typeof ui.dateTime === 'function') return ui.dateTime(d, 'time');
  return new Date(d).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
}
function fullDate(d) {
  if (typeof ui.dateTime === 'function') return ui.dateTime(d);
  return new Date(d).toLocaleString();
}

// "Today", "Yesterday", "Wednesday 16 December".
function dayLabel(d) {
  const day = new Date(d); day.setHours(0, 0, 0, 0);
  const today = new Date(); today.setHours(0, 0, 0, 0);
  const diff = Math.round((today - day) / 86400000);
  if (diff === 0) return 'Today';
  if (diff === 1) return 'Yesterday';
  const opts = diff < 7 ? { weekday: 'long', day: 'numeric', month: 'long' } : { weekday: 'short', day: 'numeric', month: 'long', year: 'numeric' };
  return day.toLocaleDateString(undefined, opts);
}
const dayKey = (d) => { const x = new Date(d); return `${x.getFullYear()}-${x.getMonth()}-${x.getDate()}`; };

// The original TrueNAS words under a "Details" disclosure.
export function detailsBox(text, cls = 'act-details') {
  if (!text) return null;
  return h('details.' + cls, h('summary', 'Details'), h('p', text));
}

// What each kind of event looks like when nothing is wrong.
const KIND_ICON = { alert: 'bell', change: 'square-pen', storage: 'hard-drive', login: 'key-round', app: 'layout-grid', backup: 'history', update: 'refresh-cw' };

// One activity row: an icon for its kind (or its problem), the title (a link
// when there is somewhere to go), a secondary line, TrueNAS's own words under
// "Details", and the time on the right. opts.compact (Home) shows how long ago
// and no details or buttons.
export function activityRow(item, { compact = false, onDismiss, onRestore } = {}) {
  const tone = item.tone === 'bad' || item.tone === 'warn' ? item.tone : '';
  const title = item.link ? link(item.link, item.title) : h('span', item.title);
  title.className = 'act-name';
  const when = h('time.act-time', { datetime: item.time, title: fullDate(item.time) },
    compact ? ago(item.time) : item.archived ? fullDate(item.time) : clock(item.time));
  const buttons = compact ? [] : [
    onDismiss && item.open && item.alert_id ? h('button.small.ghost', { type: 'button', onclick: action(() => onDismiss(item)) }, 'Dismiss') : null,
    onRestore && item.archived ? h('button.small', { type: 'button', onclick: action(() => onRestore(item)) }, 'Bring back') : null,
  ].filter(Boolean);
  const glyph = tone && !item.archived ? (tone === 'bad' ? 'circle-alert' : 'triangle-alert') : (KIND_ICON[item.kind] || 'bell');
  return h('li.act-item' + (item.unread ? '.unread' : '') + (item.archived ? '.archived' : ''), { dataset: { id: item.id } },
    h('span.act-ico' + (tone && !item.archived ? '.' + tone : ''), { 'aria-hidden': 'true' }, icon(glyph)),
    h('div.act-body',
      h('p.act-title',
        item.unread ? h('span.sr-only', 'New: ') : null,
        title,
        item.unread ? h('span.act-new', { title: 'New', 'aria-hidden': 'true' }) : null),
      item.text ? h('p.act-text', item.text) : null,
      compact ? null : detailsBox(item.details)),
    h('div.act-side', when, buttons.length ? h('div.act-actions', buttons) : null));
}

let state = null;

export default {
  path: '/activity',
  title: 'Activity',
  icon: 'bell',
  nav: false,
  live: true,
  async render(el, ctx) {
    const want = (ctx.parts && ctx.parts[0]) || (state && state.filter) || 'all';
    const filter = FILTERS.some((f) => f[0] === want) ? want : 'all';
    const data = await get('/api/activity?limit=50');
    state = { el, ctx, filter, items: data.items, more: data.more, archived: data.archived || [], unread: data.unread || 0, problems: data.problems || [] };
    draw();
  },
};

async function dismiss(item) {
  await post(`/api/system/alerts/${encodeURIComponent(item.alert_id)}/dismiss`);
  toast('Alert dismissed. It is kept under Dismissed alerts.', 'ok', { action: { label: 'Undo', run: async () => {
    await post(`/api/system/alerts/${encodeURIComponent(item.alert_id)}/restore`);
    await reload();
  } } });
  await reload();
}

async function restore(item) {
  await post(`/api/system/alerts/${encodeURIComponent(item.alert_id)}/restore`);
  toast('Alert brought back.');
  await reload();
}

async function reload() {
  if (!state || !state.el.isConnected) return;
  const data = await get('/api/activity?limit=' + Math.max(50, state.items.length));
  Object.assign(state, { items: data.items, more: data.more, archived: data.archived || [], unread: data.unread || 0, problems: data.problems || [] });
  draw();
}

async function markAllRead() {
  if (!state.items.length) return;
  await post('/api/activity/read', { upto: state.items[0].id });
  for (const i of state.items) i.unread = false;
  state.unread = 0;
  window.dispatchEvent(new CustomEvent('openhex:activity-read', { detail: { unread: 0 } }));
  toast('Everything is marked as read.');
  draw();
}

async function showOlder(btn) {
  const last = state.items[state.items.length - 1];
  btn.disabled = true;
  try {
    const data = await get(`/api/activity?limit=50&before=${encodeURIComponent(last.id)}`);
    state.items = state.items.concat(data.items);
    state.more = data.more;
    draw();
  } finally { btn.disabled = false; }
}

function setFilter(id) {
  state.filter = id;
  const path = id === 'all' ? '/activity' : `/activity/${id}`;
  if (location.pathname !== path) history.replaceState({}, '', path);
  draw();
}

function head() {
  const mark = h('button', { type: 'button', disabled: !state.unread, onclick: action(markAllRead) }, 'Mark all as read');
  const settings = link('/system/alerts', 'Alert settings');
  settings.className = 'button ghost';
  const text = state.unread
    ? `What happened on your NAS, newest first. ${state.unread === 1 ? '1 thing is' : `${state.unread} things are`} new since you last looked.`
    : 'What happened on your NAS, newest first. You have seen everything.';
  return ui.pageHead({ title: 'Activity', text, badges: state.unread ? [badge('accent', `${state.unread} new`)] : null, actions: [settings, mark] });
}

// Filters as tabs over the list. A number says how many of the loaded
// events each one holds.
function filters() {
  return h('div.tabs.act-tabs', { role: 'toolbar', 'aria-label': 'Show' },
    FILTERS.map(([id, label, test]) => {
      const n = state.items.filter(test).length;
      return h('button.act-tab', { type: 'button', 'aria-pressed': String(state.filter === id), onclick: () => setFilter(id) },
        label, id !== 'all' && n ? h('span.tab-count', String(n)) : null);
    }));
}

function timeline(items) {
  const groups = [];
  for (const it of items) {
    const k = dayKey(it.time);
    let g = groups[groups.length - 1];
    if (!g || g.key !== k) { g = { key: k, label: dayLabel(it.time), items: [] }; groups.push(g); }
    g.items.push(it);
  }
  return h('div.act-days', groups.map((g) => card({ title: g.label, sub: g.items.length === 1 ? '1 event' : `${g.items.length} events`, cls: 'act-day' },
    h('ul.list.act-list', g.items.map((i) => activityRow(i, { onDismiss: dismiss }))))));
}

function draw() {
  const { el, filter, items, archived } = state;
  if (!el.isConnected) return;
  const test = FILTERS.find((f) => f[0] === filter)[2];
  const shown = items.filter(test);
  const label = FILTERS.find((f) => f[0] === filter)[1].toLowerCase();
  mount(el,
    h('div.act-page',
      head(),
      state.problems.length ? h('div.notice.warn', h('p', `Some activity could not be read just now: ${state.problems.join(', ')}. The rest is up to date.`)) : null,
      filters(),
      shown.length ? timeline(shown)
        : h('div.card.act-empty', empty({ icon: filter === 'problems' ? 'circle-check' : 'bell', title: filter === 'all' ? 'Nothing has happened yet' : filter === 'problems' ? 'No problems' : `No ${label} to show` },
          filter === 'problems' ? 'Nothing needs your attention. Problems TrueNAS notices show here.'
            : filter === 'all' ? 'Alerts, finished tasks and changes show here as they happen.'
              : state.more ? 'Nothing in the latest events. Older events may have some.' : 'Nothing of this kind in the history TrueNAS keeps.')),
      state.more ? h('div.act-more', h('button', { type: 'button', onclick: (e) => showOlder(e.currentTarget) }, 'Show older activity')) : null,
      archived.length ? h('details.act-archive',
        h('summary', archived.length === 1 ? '1 dismissed alert' : `${archived.length} dismissed alerts`),
        card({ sub: 'Alerts you dismissed. TrueNAS still has them; bring one back to see it on Home again.', title: 'Dismissed alerts', cls: 'act-archive-card' },
          h('ul.list.act-list', archived.map((i) => activityRow(i, { onRestore: restore }))))) : null));
}
