// Shared helpers for every OpenHex page. Keep pages free of inline styles and
// inline event handlers: the server's Content-Security-Policy blocks them.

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

// ---- API ----

export class ApiError extends Error {
  constructor(status, message) { super(message); this.status = status; }
}

// api('GET', '/api/storage/pools') or api('POST', path, body). Resolves to the JSON reply.
export async function api(method, path, body) {
  const opts = { method, headers: { 'X-OpenHex': '1' }, credentials: 'same-origin' };
  if (body !== undefined) { opts.headers['Content-Type'] = 'application/json'; opts.body = JSON.stringify(body); }
  let res;
  try { res = await fetch(path, opts); } catch {
    throw new ApiError(0, 'OpenHex is not answering. Check that it is still running.');
  }
  let data = null;
  try { data = await res.json(); } catch { /* empty */ }
  if (res.status === 401 && !path.startsWith('/api/login')) {
    window.dispatchEvent(new CustomEvent('openhex:signed-out', { detail: data && data.error }));
  }
  if (!res.ok) throw new ApiError(res.status, (data && data.error) || `Something went wrong (${res.status}).`);
  return data;
}
export const get = (p) => api('GET', p);
export const post = (p, b = {}) => api('POST', p, b);
export const put = (p, b = {}) => api('PUT', p, b);
export const del = (p, b) => api('DELETE', p, b);

// Follow a TrueNAS job started by the server ({job: id}) in a progress dialog.
// Resolves with the job's result, rejects with an ApiError if it failed.
export async function followJob(reply, title = 'Working…') {
  if (!reply || !reply.job) return reply;
  const bar = h('progress', { max: 100, value: 0 });
  const note = h('p.muted', 'Starting…');
  const dlg = modal({ title, body: [bar, note], closable: false });
  try {
    for (let wait = 300; ; wait = Math.min(wait * 1.5, 2000)) {
      const st = await get(`/api/jobs/${reply.job}`);
      bar.value = st.percent || 0;
      note.textContent = st.description || 'Working…';
      if (st.done) {
        if (st.state !== 'SUCCESS') throw new ApiError(400, st.error || 'The task did not finish.');
        return st.result;
      }
      await new Promise((r) => setTimeout(r, wait));
    }
  } finally { dlg.close(); }
}

// ---- dialogs and notices ----

// modal({title, body, actions:[{label, primary, danger, onclick}], closable}) -> {el, close}
export function modal({ title, body, actions = [], closable = true, wide = false }) {
  const dialog = h('dialog.modal' + (wide ? '.wide' : ''));
  const close = () => { dialog.close(); dialog.remove(); };
  const buttons = actions.map((a) => h('button' + (a.primary ? '.primary' : '') + (a.danger ? '.danger' : ''),
    { type: 'button', onclick: async (e) => {
      if (!a.onclick) return close();
      e.target.disabled = true;
      try { if ((await a.onclick(e)) !== false) close(); } catch (err) { toast(err.message, 'error'); }
      finally { e.target.disabled = false; }
    } }, a.label));
  if (closable && !actions.some((a) => a.cancel)) buttons.unshift(h('button', { type: 'button', onclick: close }, actions.length ? 'Cancel' : 'Close'));
  mount(dialog, h('h2', title), h('div.modal-body', body), buttons.length ? h('div.actions', buttons) : null);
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

// toast('Saved') or toast('Failed', 'error')
export function toast(text, kind = 'ok') {
  let box = document.getElementById('toasts');
  if (!box) { box = h('div#toasts', { role: 'status', 'aria-live': 'polite' }); document.body.append(box); }
  const t = h('div.toast.' + kind, text);
  box.append(t);
  setTimeout(() => t.remove(), kind === 'error' ? 8000 : 4000);
}

// Run an async action from a button: disables it, shows errors as a toast.
export function action(fn) {
  return async (e) => {
    const btn = e && e.currentTarget;
    if (btn) btn.disabled = true;
    try { await fn(e); } catch (err) { toast(err.message, 'error'); } finally { if (btn) btn.disabled = false; }
  };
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

// ---- formatting ----

export function bytes(n) {
  if (n === null || n === undefined || isNaN(n)) return '–';
  const u = ['bytes', 'KB', 'MB', 'GB', 'TB', 'PB'];
  let i = 0; let v = Number(n);
  while (v >= 1000 && i < u.length - 1) { v /= 1000; i++; }
  return `${v >= 10 || i === 0 ? Math.round(v) : v.toFixed(1)} ${u[i]}`;
}

export function percent(part, whole) { return whole ? Math.round((part / whole) * 100) : 0; }

export function ago(date) {
  if (!date) return 'never';
  const s = (Date.now() - new Date(date).getTime()) / 1000;
  if (s < 60) return 'just now';
  const units = [[86400 * 365, 'year'], [86400 * 30, 'month'], [86400, 'day'], [3600, 'hour'], [60, 'minute']];
  for (const [sec, name] of units) if (s >= sec) { const n = Math.floor(s / sec); return `${n} ${name}${n > 1 ? 's' : ''} ago`; }
  return 'just now';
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

// Empty-state block. empty('No apps yet', 'Text', button) or, with an icon,
// empty({ icon: 'layout-grid', title: 'No apps yet' }, 'Text', button).
export function empty(title, text, ...actions) {
  const ic = typeof title === 'object' && title && !(title instanceof Node) ? title.icon : null;
  const t = ic ? title.title : title;
  return h('div.empty', ic ? h('div.empty-ico', icon(ic)) : null, h('h3', t), text ? h('p.muted', text) : null, actions.length ? h('div.actions', actions) : null);
}

// Loading placeholder while a page fetches data.
export function loading(text = 'Loading…') { return h('div.loading', h('span.spinner'), text); }

// Show an error in place of page content.
export function errorBox(err, retry) {
  return h('div.notice.bad', h('strong', 'That did not work. '), err.message || String(err),
    retry ? h('button', { type: 'button', onclick: retry }, 'Try again') : null);
}

// Navigate inside the app.
export function go(path) { history.pushState({}, '', path); window.dispatchEvent(new Event('openhex:navigate')); }

// A link that navigates inside the app.
export function link(path, ...children) {
  return h('a', { href: path, onclick: (e) => { if (e.metaKey || e.ctrlKey) return; e.preventDefault(); go(path); } }, ...children);
}
