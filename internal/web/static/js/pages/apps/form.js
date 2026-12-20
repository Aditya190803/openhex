// The install form, built from the app's question schema (see
// internal/features/apps/schema.go, which also checks every answer again).
import { h, field } from '../../ui.js';

let uid = 0;
const nextId = () => `apf-${++uid}`;

// Schema labels are Title Case ("Admin Password"); the UI is sentence case
// ("Admin password"). Acronyms and names with capitals inside stay.
export function sentence(label) {
  return String(label || '').split(' ').map((w, i) => (i > 0 && /^[A-Z][a-z]+$/.test(w) ? w.toLowerCase() : w)).join(' ');
}

const urlRE = /https?:\/\/[^\s<>()"'`]+/g;

// Help text with its web addresses as links (opened in a new tab), shown by host and path.
export function helpNodes(text) {
  const out = [];
  let last = 0;
  for (const m of String(text).matchAll(urlRE)) {
    const url = m[0].replace(/[.,;:]+$/, '');
    out.push(text.slice(last, m.index));
    let shown = url;
    try { const u = new URL(url); shown = u.host + (u.pathname !== '/' ? u.pathname : ''); } catch { /* keep it */ }
    out.push(h('a', { href: url, target: '_blank', rel: 'noopener noreferrer' }, shown));
    last = m.index + url.length;
  }
  out.push(text.slice(last));
  return out;
}

// One input for a schema field. Its wrapper carries the field for show_if.
// A value OpenHex filled in (f.filled) is sent back only if it was changed,
// so the server can fill it in again for the ports actually chosen.
export function fieldInput(f) {
  const id = nextId();
  const attrs = { id, dataset: { path: f.path, kind: f.kind } };
  if (f.filled) { attrs.dataset.filled = '1'; attrs.dataset.def = String(f.default ?? ''); }
  let input;
  switch (f.kind) {
    case 'toggle':
      input = h('input', { ...attrs, type: 'checkbox', checked: !!f.default, disabled: f.immutable ? true : null });
      return wrap(f, h('label.check.apps-toggle', input, h('span', h('strong', f.label), f.help ? h('small.muted.apps-help', f.help) : null)));
    case 'select':
      input = h('select', { ...attrs, disabled: f.immutable ? true : null }, (f.options || []).map((o) =>
        h('option', { value: JSON.stringify(o.value), selected: JSON.stringify(o.value) === JSON.stringify(f.default) }, o.label)));
      break;
    case 'number':
      input = h('input', { ...attrs, type: 'number', step: 1, min: f.min ?? null, max: f.max ?? null,
        value: f.default ?? '', required: f.required && f.default === null ? true : null });
      break;
    case 'list':
      input = h('textarea.apps-lines', { ...attrs, rows: 3 });
      input.value = Array.isArray(f.default) ? f.default.join('\n') : '';
      break;
    case 'password':
      // f.set: an installed app's secret that has a value OpenHex does not show.
      input = h('input', { ...attrs, type: 'password', autocomplete: 'new-password', spellcheck: 'false',
        placeholder: f.set ? 'Leave empty to keep the current one' : f.auto_secret ? 'Leave empty and OpenHex makes a strong one' : '',
        required: f.required && !f.auto_secret && !f.set ? true : null, maxlength: f.max_length ?? null });
      break;
    default:
      input = h('input', { ...attrs, type: 'text', value: f.default ?? '', spellcheck: 'false',
        required: f.required ? true : null, maxlength: f.max_length ?? null });
  }
  const label = f.label + (f.required || f.set || f.immutable || f.kind === 'select' ? '' : ' (optional)');
  let help = f.help || '';
  if (f.kind === 'list') help = (help ? help.replace(/[.\s]*$/, '. ') : '') + 'One per line.';
  if (f.filled && !help) help = 'Filled in by OpenHex.';
  // An installed app's setting TrueNAS only takes at install time.
  if (f.immutable) {
    input.disabled = true;
    help = 'Set when the app was installed. It cannot be changed now.';
  }
  return wrap(f, field(label, input, help ? helpNodes(help) : null));
}

// Toggles, lists and fields with long help take the full width of the form;
// short fields sit two to a row.
function wrap(f, node) {
  const wide = f.kind === 'toggle' || f.kind === 'list' || (f.help && f.help.length > 90);
  return withShowIf(h('div.apps-field' + (wide ? '.wide' : ''), node), f.show_if);
}

// Read one input's value in the shape the server expects.
function readInput(input) {
  switch (input.dataset.kind) {
    case 'toggle': return input.checked;
    case 'select': try { return JSON.parse(input.value); } catch { return input.value; }
    case 'number': return input.value === '' ? null : Number(input.value);
    default: return input.value;
  }
}

// All answers of a form, keyed by schema path.
export function readValues(root) {
  const out = {};
  for (const input of root.querySelectorAll('[data-path][data-kind]')) {
    if (input.dataset.filled && input.value === input.dataset.def) continue;
    out[input.dataset.path] = readInput(input);
  }
  return out;
}

function test(got, op, want) {
  const eq = JSON.stringify(got ?? null) === JSON.stringify(want ?? null);
  if (op === '=') return eq;
  if (op === '!=') return !eq;
  if (op === 'in' || op === 'nin') {
    const hit = (want || []).some((w) => JSON.stringify(w) === JSON.stringify(got ?? null));
    return op === 'in' ? hit : !hit;
  }
  return true;
}

// Show or hide fields (and storage slots) whose show_if depends on others.
export function applyShowIf(root, defaults) {
  const vals = { ...defaults, ...readValues(root) };
  for (const w of root.querySelectorAll('[data-show-if]')) {
    let conds = [];
    try { conds = JSON.parse(w.dataset.showIf); } catch { /* ignore */ }
    w.hidden = !conds.every((c) => test(vals[c.path], c.op, c.value));
  }
}

// The defaults of every field, for show_if.
export function defaultsOf(form) {
  const out = { ...(form.defaults || {}) };
  for (const f of [...form.main, ...form.advanced.flatMap((g) => g.fields)]) out[f.path] = f.default;
  return out;
}

// Mark wrappers that need show_if checks.
export function withShowIf(node, conds) {
  if (conds && conds.length) node.dataset.showIf = JSON.stringify(conds);
  return node;
}
