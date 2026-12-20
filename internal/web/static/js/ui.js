// Shared helpers for every OpenHex page. Keep pages free of inline styles and
// inline event handlers: the server's Content-Security-Policy blocks them.
//
// Shell API (see the list at the end of this comment block):
//   h, mount, icon, link, go
//   api, get, post, put, del, ApiError
//   prefs.get(key, fallback), prefs.set(key, value), prefs.load()
//   followJob(reply, title)      progress in the Tasks tray, resolves with the job result
//   toast(text, kind, { action: { label, run } })
//   modal, confirmDialog, action, field, formData
//   pageHead({ title, text, icon, tone, media, badges, back: {href, label}, actions, help }), notFound(el, opts)
//   skeleton('cards' | 'list' | 'page'), loading(), errorBox(err, retry)
//   empty({ icon, title }, text, ...buttons), pill, meter, moreList(tag, items, render, { shown })
//   bytes(n), size(n), num(n, opts), percent(a, b), ago(date), dateTime(d, style)
// Events on window: openhex:changed {method, path} after a write,
// openhex:navigate, openhex:signed-out {message, reason}, openhex:offline,
// openhex:online, openhex:prefs {key, value}, openhex:tasks {running}.

import { icon } from './icons.js';
export { icon };

// h('div.card#main', {onclick: fn, title: 'x'}, child, 'text', [more]) builds DOM.
// Children may be strings, nodes, arrays, null or false. Text is never parsed as HTML.
export function h(tag, attrs, ...children) {
  const m = /^([a-z0-9-]+)?((?:[.#][\w-]+)*)$/i.exec(tag) || [];
  const el = document.createElement(m[1] || 'div');
  for (const part of (m[2] || '').match(/[.#][\w-]+/g) || []) {
    if (part[0] === '.') el.classList.add(part.slice(1)); else el.id = part.slice(1);
  }
  if (attrs && (typeof attrs !== 'object' || attrs instanceof Node || Array.isArray(attrs))) {
    children.unshift(attrs); attrs = null;
  }
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v === null || v === undefined || v === false) continue;
    if (k.startsWith('on') && typeof v === 'function') el.addEventListener(k.slice(2), v);
    else if (k === 'class') el.className = v;
    else if (k === 'dataset') Object.assign(el.dataset, v);
    else if (k === 'value') el.value = v;
    else if (k === 'checked' || k === 'disabled' || k === 'selected') el[k] = !!v;
    else el.setAttribute(k, v === true ? '' : v);
  }
  append(el, children);
  // Icon-only buttons and links: name them for screen readers from their title.
  if ((el.tagName === 'BUTTON' || el.tagName === 'A') && !el.hasAttribute('aria-label') && el.title && !el.textContent.trim()) {
    el.setAttribute('aria-label', el.title);
  }
  return el;
}

function append(el, children) {
  for (const c of children.flat(Infinity)) {
    if (c === null || c === undefined || c === false) continue;
    el.append(c instanceof Node ? c : document.createTextNode(String(c)));
  }
}

// Replace an element's content.
export function mount(el, ...children) { el.replaceChildren(); append(el, children); return el; }

const emit = (name, detail) => window.dispatchEvent(new CustomEvent(name, { detail }));

// ---- API ----

export class ApiError extends Error {
  constructor(status, message, reason) { super(message); this.status = status; this.reason = reason || ''; }
}

// Writes that are bookkeeping, not changes to the NAS, do not refresh pages.
const QUIET_WRITES = ['/api/prefs', '/api/login', '/api/logout', '/api/activity/read'];
let inflight = 0;
let offline = false;

// How many API requests are on their way right now.
export function busy() { return inflight; }

// api('GET', '/api/storage/pools') or api('POST', path, body). Resolves to the JSON reply.
export async function api(method, path, body) {
  const opts = { method, headers: { 'X-OpenHex': '1' }, credentials: 'same-origin' };
  if (body !== undefined) { opts.headers['Content-Type'] = 'application/json'; opts.body = JSON.stringify(body); }
  let res;
  inflight++;
  try {
    try { res = await fetch(path, opts); } catch {
      if (!offline) { offline = true; emit('openhex:offline', { path }); }
      throw new ApiError(0, 'OpenHex is not answering. Check that it is still running.');
    }
    let data = null;
    try { data = await res.json(); } catch { /* empty */ }
    // A proxy in front of OpenHex answering for it means OpenHex itself is away.
    if (!data && res.status >= 502 && res.status <= 504) {
      if (!offline) { offline = true; emit('openhex:offline', { path }); }
      throw new ApiError(0, 'OpenHex is not answering. Check that it is still running.');
    }
    if (offline) { offline = false; emit('openhex:online', { path }); }
    if (res.status === 401 && !path.startsWith('/api/login')) {
      emit('openhex:signed-out', { message: data && data.error, reason: data && data.reason });
    }
    if (!res.ok) throw new ApiError(res.status, (data && data.error) || `Something went wrong (${res.status}).`, data && data.reason);
    if (method !== 'GET' && !QUIET_WRITES.some((p) => path.startsWith(p))) emit('openhex:changed', { method, path });
    return data;
  } finally { inflight--; }
}
export const get = (p) => api('GET', p);
export const post = (p, b = {}) => api('POST', p, b);
export const put = (p, b = {}) => api('PUT', p, b);
export const del = (p, b) => api('DELETE', p, b);

// ---- safe local storage (private windows and tests may have none) ----

function store() { try { return window.localStorage || null; } catch { return null; } }
export function localGet(key, fallback = null) {
  try { const v = store() && store().getItem(key); return v === null || v === undefined ? fallback : JSON.parse(v); } catch { return fallback; }
}
export function localSet(key, value) {
  try { if (value === null || value === undefined) store().removeItem(key); else store().setItem(key, JSON.stringify(value)); } catch { /* no storage */ }
}

// ---- preferences ----
// Kept on the NAS per person (GET/PUT /api/prefs), mirrored in this browser so
// they are there before the first paint and when the NAS cannot be reached.
const PREFS_KEY = 'openhex.prefs';
let prefsCache = null;

export const prefs = {
  get(key, fallback) {
    const c = prefsCache || localGet(PREFS_KEY, {}) || {};
    return Object.prototype.hasOwnProperty.call(c, key) ? c[key] : fallback;
  },
  async set(key, value) {
    const c = { ...(prefsCache || localGet(PREFS_KEY, {}) || {}) };
    if (value === null || value === undefined) delete c[key]; else c[key] = value;
    prefsCache = c;
    localSet(PREFS_KEY, c);
    emit('openhex:prefs', { key, value });
    try {
      const r = await api('PUT', '/api/prefs', { key, value: value === undefined ? null : value });
      if (r && r.prefs) { prefsCache = { ...r.prefs }; localSet(PREFS_KEY, prefsCache); }
    } catch { /* kept in this browser; saved on the NAS next time */ }
    return value;
  },
  // Called once after sign-in, before the first page renders.
  async load() {
    const local = localGet(PREFS_KEY, {}) || {};
    try {
      const r = await api('GET', '/api/prefs');
      prefsCache = { ...((r && r.prefs) || {}) };
      // Carry over a theme picked before prefs lived on the NAS.
      const oldTheme = localGet('openhex.theme', null) || (store() && store().getItem('openhex.theme'));
      if (!prefsCache.theme && (local.theme || oldTheme)) {
        await prefs.set('theme', local.theme || String(oldTheme).replace(/"/g, ''));
      }
      try { store() && store().removeItem('openhex.theme'); } catch { /* none */ }
      localSet(PREFS_KEY, prefsCache);
    } catch { prefsCache = local; }
    return prefsCache;
  },
  // Forget the person's prefs (after signing out), keeping only the theme for the sign-in page.
  reset() { const t = prefs.get('theme'); prefsCache = null; localSet(PREFS_KEY, t ? { theme: t } : {}); },
};

// ---- background tasks (the Tasks tray) ----

const tasks = new Set();
let tray = null;
let trayList = null;
let trayCount = null;

export function tasksRunning() { return tasks.size; }

function ensureTray() {
  if (tray && tray.isConnected) return tray;
  if (!tray) {
    trayCount = h('span.shell-tray-count');
    trayList = h('ul.shell-tray-list');
    const toggle = h('button.shell-tray-toggle', { type: 'button', 'aria-label': 'Hide task details', 'aria-expanded': 'true' }, icon('chevron-down'));
    toggle.addEventListener('click', () => {
      const small = tray.classList.toggle('collapsed');
      toggle.setAttribute('aria-expanded', String(!small));
      toggle.setAttribute('aria-label', small ? 'Show task details' : 'Hide task details');
    });
    // A non-modal dialog: the page stays usable while tasks run.
    tray = h('dialog#tasks.shell-tray', { 'aria-label': 'Tasks running on your NAS' },
      h('div.shell-tray-head', h('span.spinner', { 'aria-hidden': 'true' }), h('strong', 'Tasks'), trayCount, toggle), trayList);
  }
  // Put it first so dialogs opened later stack on top of it.
  document.body.prepend(tray);
  return tray;
}

function syncTray() {
  if (!tray) return;
  trayCount.textContent = `${tasks.size} running`;
  if (tasks.size) {
    ensureTray();
    // Opened by attribute, not show(), so it never takes focus from the page.
    if (!tray.open) tray.setAttribute('open', '');
  } else {
    tray.removeAttribute('open');
    tray.classList.remove('collapsed');
  }
  setTimeout(() => {
    try { document.documentElement.style.setProperty('--tray-h', `${tray.open ? tray.offsetHeight : 0}px`); } catch { /* no layout */ }
  }, 0);
  emit('openhex:tasks', { running: tasks.size });
}

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

// Follow a TrueNAS job started by the server ({job: id}) in the Tasks tray.
// Resolves with the job's result, rejects with an ApiError if it failed.
export async function followJob(reply, title = 'Working…') {
  if (!reply || !reply.job) return reply;
  ensureTray();
  const bar = h('progress', { max: 100, value: 0, 'aria-label': title });
  const pct = h('span.shell-task-pct', '');
  const note = h('span.shell-task-note', 'Starting…');
  const item = h('li.shell-task', h('div.shell-task-top', h('span.shell-task-name', String(title).replace(/…$/, '')), pct), bar, note);
  const task = { item };
  tasks.add(task);
  trayList.append(item);
  syncTray();
  try {
    for (let wait = 300; ; wait = Math.min(wait * 1.5, 2000)) {
      let st;
      try { st = await get(`/api/jobs/${reply.job}`); } catch (err) {
        if (err.status === 0) { note.textContent = 'Waiting for your NAS to answer…'; await sleep(2000); continue; }
        throw err;
      }
      const p = Math.max(0, Math.min(100, Math.round(st.percent || 0)));
      bar.value = p;
      pct.textContent = p ? num(p / 100, { style: 'percent' }) : '';
      note.textContent = st.description || 'Working…';
      if (st.done) {
        if (st.state !== 'SUCCESS') throw new ApiError(400, st.error || 'The task did not finish.');
        return st.result;
      }
      await sleep(wait);
    }
  } finally {
    tasks.delete(task);
    item.remove();
    syncTray();
  }
}

// ---- dialogs and notices ----

let dialogSeq = 0;
// modal({title, body, actions:[{label, primary, danger, onclick}], closable}) -> {el, close}
export function modal({ title, body, actions = [], closable = true, wide = false }) {
  const id = `dlg-title-${++dialogSeq}`;
  const dialog = h('dialog.modal' + (wide ? '.wide' : ''), { 'aria-labelledby': id });
  const close = () => { dialog.close(); dialog.remove(); };
  const buttons = actions.map((a) => h('button' + (a.primary ? '.primary' : '') + (a.danger ? '.danger' : ''),
    { type: 'button', onclick: async (e) => {
      if (!a.onclick) return close();
      e.target.disabled = true;
      try { if ((await a.onclick(e)) !== false) close(); } catch (err) { toast(err.message, 'error'); }
      finally { e.target.disabled = false; }
    } }, a.label));
  if (closable && !actions.some((a) => a.cancel)) buttons.unshift(h('button', { type: 'button', onclick: close }, actions.length ? 'Cancel' : 'Close'));
  mount(dialog, h('h2', { id }, title), h('div.modal-body', body), buttons.length ? h('div.actions', buttons) : null);
  if (!closable) dialog.addEventListener('cancel', (e) => e.preventDefault());
  else dialog.addEventListener('close', () => dialog.remove());
  document.body.append(dialog);
  dialog.showModal();
  return { el: dialog, close };
}

// confirmDialog({title, text, confirm:'Delete', danger:true, typeToConfirm:'Photos'}) -> Promise<boolean>
export function confirmDialog({ title, text, confirm = 'OK', danger = false, typeToConfirm }) {
  return new Promise((resolve) => {
    let input = null;
    const body = [h('p', text)];
    if (typeToConfirm) {
      input = h('input', { type: 'text', autocomplete: 'off', 'aria-label': 'Type to confirm' });
      body.push(h('label', `Type ${typeToConfirm} to confirm`, input));
    }
    let done = false;
    const d = modal({ title, body, actions: [
      { label: 'Cancel', cancel: true, onclick: () => { done = true; resolve(false); } },
      { label: confirm, primary: !danger, danger, onclick: () => {
        if (input && input.value.trim() !== typeToConfirm) { toast(`Type ${typeToConfirm} exactly to go ahead.`, 'error'); return false; }
        done = true; resolve(true);
      } },
    ] });
    d.el.addEventListener('close', () => { if (!done) resolve(false); });
  });
}

// toast('Saved'), toast('Failed', 'error') or, with an undo button,
// toast('Folder removed', 'ok', { action: { label: 'Undo', run: async () => {...} } }).
let toastsMuted = false;
// The shell mutes toasts while the sign-in page shows after being signed out.
export function muteToasts(on) { toastsMuted = !!on; if (on) { const b = document.getElementById('toasts'); if (b) b.replaceChildren(); } }

export function toast(text, kind = 'ok', opts = {}) {
  if (toastsMuted) return null;
  let box = document.getElementById('toasts');
  if (!box) { box = h('div#toasts', { role: 'status', 'aria-live': 'polite' }); }
  if (!box.isConnected) document.body.append(box);
  const tone = kind === 'error' ? 'error' : kind === 'warn' ? 'warn' : kind === 'info' ? 'info' : 'ok';
  // Only problems get a status colour; a confirmation is a plain check.
  const glyph = { ok: 'check', error: 'circle-alert', warn: 'triangle-alert', info: 'info' }[tone];
  let timer = null;
  const remove = () => { clearTimeout(timer); t.classList.add('leaving'); setTimeout(() => t.remove(), 160); };
  const act = opts && opts.action;
  const actBtn = act ? h('button.toast-action', { type: 'button', onclick: async () => {
    actBtn.disabled = true;
    remove();
    try { await act.run(); } catch (err) { toast(err.message, 'error'); }
  } }, act.label) : null;
  const t = h('div.toast.' + tone, tone === 'error' ? { role: 'alert' } : null,
    h('span.toast-ico', icon(glyph)), h('span.toast-text', text), actBtn,
    h('button.toast-close', { type: 'button', 'aria-label': 'Dismiss', onclick: remove }, icon('x')));
  box.append(t);
  // Keep the stack short: the oldest goes first.
  const all = box.querySelectorAll('.toast:not(.leaving)');
  if (all.length > 4) all[0].remove();
  const life = (opts && opts.duration) || (act ? 9000 : tone === 'error' ? 8000 : 4500);
  const start = () => { clearTimeout(timer); timer = setTimeout(remove, life); };
  t.addEventListener('mouseenter', () => clearTimeout(timer));
  t.addEventListener('mouseleave', start);
  t.addEventListener('focusin', () => clearTimeout(timer));
  t.addEventListener('focusout', start);
  start();
  return { el: t, close: remove };
}

// Run an async action from a button: disables it, shows errors as a toast.
export function action(fn) {
  return async (e) => {
    const btn = e && e.currentTarget;
    if (btn) btn.disabled = true;
    try { await fn(e); } catch (err) { toast(err.message, 'error'); } finally { if (btn) btn.disabled = false; }
  };
}

// ---- page building blocks ----

// pageHead({ title, text, icon, tone, media, badges, back: {href, label}, actions: [nodes], help: 'topic' })
// The one page header every page uses:
//   back     a link to the page above, over the title (sub-pages only)
//   icon     the page's icon in a neutral tile; tone ('ok' | 'warn' | 'bad') colours it only
//            when the page is about one thing whose health it shows (a pool, a disk)
//   media    a node shown in place of the tile (an app's icon, a person's avatar)
//   badges   pills beside the title (status, version)
//   text     one muted line under the title (a string or nodes)
//   actions  buttons on the right: secondary ones first, the primary one last
//   help     a /help topic, shown as a quiet Help link before the actions
export function pageHead({ title, text, icon: ic, tone, media, badges, back, actions = [], help } = {}) {
  const acts = [].concat(actions || []).filter(Boolean);
  if (help) {
    const a = link(`/help/${help}`, icon('circle-question-mark'), h('span', 'Help'));
    a.className = 'button ghost shell-help-link';
    a.setAttribute('aria-label', `Help: ${typeof title === 'string' ? title : 'this page'}`);
    acts.unshift(a);
  }
  let backEl = null;
  if (back) {
    backEl = link(back.href, back.label || 'Back');
    backEl.className = 'back-link';
  }
  const t = ['ok', 'warn', 'bad'].includes(tone) ? '.' + tone : '';
  const lead = media ? h('span.page-head-media', media) : null; void ic; void t;
  const pills = [].concat(badges || []).filter(Boolean);
  return h('div.page-head.shell-page-head',
    h('div.page-head-main',
      backEl,
      h('div.page-head-title', lead,
        h('div.page-head-text',
          h('div.page-head-name', h('h1', title), pills.length ? h('span.page-head-badges', pills) : null),
          text ? h('p.page-head-desc', text) : null))),
    acts.length ? h('div.actions.page-head-actions', acts) : null);
}

// notFound(el, { back: {href, label}, icon, title, text }): the same "Not found" page everywhere.
export function notFound(el, { back, icon: ic = 'search', title = 'There is nothing here', text = null } = {}) {
  return mount(el, pageHead({ title: 'Not found', back }),
    empty({ icon: ic, title }, text, back ? link(back.href, h('span.button', icon('arrow-left'), `Back to ${back.label}`)) : null));
}

// moreList('ul.list', items, render, { shown: 8 }): a long list shows its first
// few rows and a "Show N more" button for the rest.
export function moreList(tag, items, render, { shown = 8 } = {}) {
  const list = h(tag, items.slice(0, shown).map(render));
  if (items.length <= shown) return list;
  const extra = items.slice(shown).map(render);
  let open = false;
  const btn = h('button.link.more-toggle', { type: 'button', 'aria-expanded': 'false' });
  const paint = () => {
    btn.setAttribute('aria-expanded', String(open));
    mount(btn, icon(open ? 'chevron-down' : 'chevron-right'), open ? 'Show fewer' : `Show ${extra.length} more`);
  };
  btn.addEventListener('click', () => {
    open = !open;
    if (open) list.append(...extra); else extra.forEach((e) => e.remove());
    paint();
  });
  paint();
  return h('div.more-list', list, btn);
}

// skeleton('cards' | 'list' | 'page'): grey shapes where content is about to
// appear, shaped like the page head and the flat lists most pages show.
export function skeleton(kind = 'page') {
  const bar = (cls) => h('span.sk.' + cls);
  const widths = ['sk-w40', 'sk-w60', 'sk-w50', 'sk-w70', 'sk-w40', 'sk-w60'];
  const list = (n) => h('div.sk-list', Array.from({ length: n }, (_, i) =>
    h('div.sk-row', h('div.sk-col', bar(widths[i % widths.length]), bar('sk-w30.sk-thin')), bar('sk-status'))));
  const head = () => h('div.sk-head', bar('sk-title'), bar('sk-line'));
  const section = (n) => h('div.sk-section', bar('sk-heading'), list(n));
  const parts = {
    cards: () => [head(), section(4)],
    list: () => [head(), list(6)],
    page: () => [head(), section(3), section(2)],
  };
  return h('div.skeleton.loading', { 'aria-busy': 'true' }, h('span.sr-only', 'Loading…'), (parts[kind] || parts.page)());
}

// ---- forms ----

// field('Name', input, 'help text')
export function field(label, input, help) {
  return h('label.field', h('span.label', label), input, help ? h('small.muted', help) : null);
}

// Read named inputs of a form into an object (checkboxes become booleans, type=number becomes numbers).
export function formData(form) {
  const out = {};
  for (const el of form.querySelectorAll('[name]')) {
    if (el.type === 'checkbox') out[el.name] = el.checked;
    else if (el.type === 'radio') { if (el.checked) out[el.name] = el.value; }
    else if (el.type === 'number') out[el.name] = el.value === '' ? null : Number(el.value);
    else if (el.multiple) out[el.name] = [...el.selectedOptions].map((o) => o.value);
    else out[el.name] = el.value;
  }
  return out;
}

// ---- formatting (Intl, in the browser's language) ----

const LOCALE = (() => {
  try { const l = (typeof navigator !== 'undefined' && (navigator.languages && navigator.languages[0])) || navigator.language; return Intl.getCanonicalLocales(l)[0] || 'en'; } catch { return 'en'; }
})();
const fmtCache = new Map();
function fmt(kind, opts) {
  const key = kind + JSON.stringify(opts || {});
  if (!fmtCache.has(key)) {
    const C = { num: Intl.NumberFormat, date: Intl.DateTimeFormat, rel: Intl.RelativeTimeFormat }[kind];
    try { fmtCache.set(key, new C(LOCALE, opts)); } catch { fmtCache.set(key, new C('en', opts)); }
  }
  return fmtCache.get(key);
}

// num(1234.5) -> "1,234.5"; num(0.42, { style: 'percent' }) -> "42%".
export function num(n, opts) {
  if (n === null || n === undefined || n === '' || isNaN(n)) return '–';
  return fmt('num', opts).format(Number(n));
}

// Sizes in decimal units as TrueNAS shows them: one decimal below 100
// (4.4 TB, 13.0 TB), whole numbers from 100 up (130 TB).
const UNITS = ['bytes', 'KB', 'MB', 'GB', 'TB', 'PB', 'EB'];
export function bytes(n) {
  if (n === null || n === undefined || n === '' || isNaN(n)) return '–';
  let v = Math.abs(Number(n));
  let i = 0;
  while (v >= 999.95 && i < UNITS.length - 1) { v /= 1000; i++; }
  const sign = Number(n) < 0 ? '-' : '';
  if (i === 0) return `${sign}${num(Math.round(v))} ${Math.round(v) === 1 ? 'byte' : 'bytes'}`;
  const digits = v < 99.95 ? 1 : 0;
  return `${sign}${num(v, { minimumFractionDigits: digits, maximumFractionDigits: digits })} ${UNITS[i]}`;
}
// The exact count, for a tooltip: "4,398,046,511,104 bytes".
export function bytesExact(n) { return n === null || n === undefined || isNaN(n) ? '' : `${num(Math.round(Number(n)))} bytes`; }
// size(n) -> <span title="exact bytes">4.4 TB</span>
export function size(n, tag = 'span') { return h(tag + '.size', { title: bytesExact(n) || null }, bytes(n)); }

export function percent(part, whole) { return whole ? Math.round((part / whole) * 100) : 0; }

const toDate = (d) => (d instanceof Date ? d : new Date(typeof d === 'number' && d < 1e12 ? d * 1000 : d));

// ago(date) -> "just now", "5 minutes ago", "yesterday", "in 2 hours".
export function ago(date) {
  if (!date) return 'never';
  const t = toDate(date).getTime();
  if (isNaN(t)) return 'never';
  const s = (t - Date.now()) / 1000;
  const a = Math.abs(s);
  if (a < 45) return 'just now';
  const units = [[86400 * 365, 'year'], [86400 * 30, 'month'], [86400 * 7, 'week'], [86400, 'day'], [3600, 'hour'], [60, 'minute']];
  for (const [sec, name] of units) {
    if (a >= sec) return fmt('rel', { numeric: 'auto' }).format(Math.round(s / sec), name);
  }
  return 'just now';
}

// dateTime(d) -> "20 Dec 2026, 14:05"; dateTime(d, 'date') -> "20 Dec 2026"; dateTime(d, 'time') -> "14:05".
export function dateTime(d, style = 'full') {
  if (!d) return '–';
  const x = toDate(d);
  if (isNaN(x.getTime())) return '–';
  const opts = style === 'date' ? { dateStyle: 'medium' } : style === 'time' ? { timeStyle: 'short' } : { dateStyle: 'medium', timeStyle: 'short' };
  return fmt('date', opts).format(x);
}

// A coloured status pill: tone is ok | warn | bad | info | muted
export function pill(text, tone = 'muted') { return h('span.pill.' + tone, text); }

// A usage bar.
export function meter(used, total) {
  const p = percent(used, total);
  const m = h('div.meter' + (p >= 90 ? '.bad' : p >= 80 ? '.warn' : ''), { role: 'meter', 'aria-valuenow': p, 'aria-valuemin': 0, 'aria-valuemax': 100 }, h('span'));
  m.firstChild.style.width = `${p}%`; // CSSOM is allowed by the CSP, style attributes are not
  return m;
}

// Empty-state block: words and an action. empty('No apps yet', 'Text', button) or
// empty({ icon: 'layout-grid', title: 'No apps yet' }, 'Text', button).
export function empty(title, text, ...actions) {
  const obj = typeof title === 'object' && title && !(title instanceof Node);
  const ic = obj ? title.icon : null;
  const t = obj ? title.title : title;
  void ic; // icons are accepted for compatibility; DESIGN.md keeps empty states to words and an action
  return h('div.empty', h('h3', t), text ? h('p.muted', text) : null, actions.length ? h('div.actions', actions) : null);
}

// Loading placeholder while a page fetches data.
export function loading(text = 'Loading…') { return h('div.loading', h('span.spinner'), text); }

// Show an error in place of page content.
export function errorBox(err, retry) {
  return h('div.notice.bad', h('strong', 'That did not work. '), err.message || String(err),
    retry ? h('button', { type: 'button', onclick: retry }, 'Try again') : null);
}

// ---- navigation ----

let navSeq = 0;
// Navigate inside the app.
export function go(path) {
  history.pushState({ k: `${Date.now()}-${++navSeq}` }, '', path);
  window.dispatchEvent(new Event('openhex:navigate'));
}

// A link that navigates inside the app.
export function link(path, ...children) {
  return h('a', { href: path, onclick: (e) => {
    if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || (e.button !== undefined && e.button !== 0)) return;
    e.preventDefault(); go(path);
  } }, ...children);
}
