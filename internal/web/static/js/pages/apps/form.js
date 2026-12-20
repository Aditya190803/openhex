// The install form, built from the app's question schema (see
// internal/features/apps/schema.go, which also checks every answer again).
import { h, field } from '../../ui.js';

let uid = 0;
const nextId = () => `apf-${++uid}`;

// One input for a schema field. Its wrapper carries the field for show_if.
export function fieldInput(f) {
  const id = nextId();
  const attrs = { id, dataset: { path: f.path, kind: f.kind } };
  let input;
  switch (f.kind) {
    case 'toggle':
      input = h('input', { ...attrs, type: 'checkbox', checked: !!f.default });
      return wrap(f, h('label.check.apps-toggle', input, h('span', h('strong', f.label), f.help ? h('small.muted.apps-help', f.help) : null)));
    case 'select':
      input = h('select', attrs, (f.options || []).map((o) =>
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
      input = h('input', { ...attrs, type: 'password', autocomplete: 'new-password', spellcheck: 'false',
        placeholder: f.auto_secret ? 'Leave empty and OpenHex makes a strong one' : '',
        required: f.required && !f.auto_secret ? true : null, maxlength: f.max_length ?? null });
      break;
    default:
      input = h('input', { ...attrs, type: 'text', value: f.default ?? '', spellcheck: 'false',
        required: f.required ? true : null, maxlength: f.max_length ?? null });
  }
  const label = f.label + (f.required || f.kind === 'select' ? '' : ' (optional)');
  let help = f.help || '';
  if (f.kind === 'list') help = (help ? help + '\n' : '') + 'One per line.';
  return wrap(f, field(label, input, help || null));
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
  for (const input of root.querySelectorAll('[data-path][data-kind]')) out[input.dataset.path] = readInput(input);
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
  const out = {};
  for (const f of [...form.main, ...form.advanced.flatMap((g) => g.fields)]) out[f.path] = f.default;
  return out;
}

// Mark wrappers that need show_if checks.
export function withShowIf(node, conds) {
  if (conds && conds.length) node.dataset.showIf = JSON.stringify(conds);
  return node;
}
