// Set up storage: a step-by-step wizard that turns free disks into a pool.
// Owned by the storage feature.
import { h, mount, get, post, empty, link, toast, confirmDialog, followJob, bytes } from '../ui.js';
import { healthPill, diskLabel, temp } from './storage/common.js';

const stepNames = ['Disks', 'Layout', 'Name', 'Done'];
const namePattern = /^[A-Za-z][A-Za-z0-9_.:-]*$/;

export default {
  path: '/setup',
  title: 'Set up storage',
  icon: 'sparkles',
  nav: false,
  async render(el) {
    const info = await get('/api/storage/setup');
    const st = {
      step: 0,
      disks: info.disks,
      selected: new Set(info.selected),
      advice: info.advice,
      layout: (info.advice.options[0] || {}).id,
      name: info.suggested_name,
      hasPools: info.has_pools,
      appsPool: info.apps_pool,
      created: null,
    };
    const show = () => mount(el, header(st), body(st, show));
    if (!st.disks.length) {
      mount(el, h('h1', 'Set up storage'), empty('No free disks',
        st.hasPools ? 'Every connected disk is already in use. Connect more disks to make another pool.'
          : 'TrueNAS does not see any free disk. Connect one or more disks to your NAS and try again.',
        link('/storage', h('span.button', 'Go to Storage'))));
      return;
    }
    show();
  },
};

function header(st) {
  return [
    h('h1', 'Set up storage'),
    h('p.muted', st.hasPools ? 'Make another pool from free disks.' : 'A pool joins your disks together into one place for your files, apps and backups.'),
    h('ol.steps', stepNames.map((n, i) => h('li' + (i === st.step ? '.current' : i < st.step ? '.done' : ''), { 'aria-current': i === st.step ? 'step' : null }, `${i + 1}. ${n}`))),
  ];
}

function body(st, show) {
  return [stepDisks, stepLayout, stepName, stepDone][st.step](st, show);
}

function nav(back, next) {
  return h('div.actions.st-wizard-nav', back, next);
}

// ---- 1. disks ----
function stepDisks(st, show) {
  const msg = h('p.error', { role: 'alert' });
  const rows = st.disks.map((d) => {
    const box = h('input', { type: 'checkbox', name: 'disk', value: d.name, checked: st.selected.has(d.name),
      onchange: (e) => { if (e.target.checked) st.selected.add(d.name); else st.selected.delete(d.name); count.textContent = summary(); } });
    return h('label.choice.st-disk-choice', box,
      h('strong', d.name), ' ', h('span', diskLabel(d)),
      d.model ? h('span.muted', ` · ${d.model}`) : null,
      h('span.st-right', d.verdict.level !== 'good' ? healthPill(d.verdict) : null, ' ', h('span.muted', temp(d.temp))),
      d.verdict.level !== 'good' && d.verdict.reasons.length ? h('span.hint.st-para', d.verdict.reasons[0]) : null);
  });
  const summary = () => {
    const picked = st.disks.filter((d) => st.selected.has(d.name));
    return picked.length ? `${picked.length} disk${picked.length === 1 ? '' : 's'} picked, ${bytes(picked.reduce((a, d) => a + d.size, 0))} in total.` : 'No disk picked.';
  };
  const count = h('p', summary());
  const next = h('button.primary', { type: 'button', onclick: async () => {
    msg.textContent = '';
    if (!st.selected.size) { msg.textContent = 'Pick at least one disk.'; return; }
    next.disabled = true;
    try {
      st.advice = await post('/api/storage/layouts', { disks: [...st.selected] });
      if (!st.advice.options.some((o) => o.id === st.layout)) st.layout = (st.advice.options[0] || {}).id;
      st.step = 1;
      show();
    } catch (e) { msg.textContent = e.message; next.disabled = false; }
  } }, 'Next');
  return [
    h('section.card.st-section',
      h('h2', 'Which disks should the pool use?'),
      h('p.muted', 'We picked every free disk of the same kind. Everything on the disks you pick will be erased.'),
      h('div.st-disk-list', rows), count, msg),
    nav(link('/storage', h('span.button', 'Cancel')), next),
  ];
}

// ---- 2. layout ----
function stepLayout(st, show) {
  const opts = st.advice.options;
  const choices = opts.map((o) => h('label.choice.st-layout',
    h('input', { type: 'radio', name: 'layout', value: o.id, checked: o.id === st.layout, onchange: () => { st.layout = o.id; } }),
    h('strong', o.title), o.recommended ? h('span.pill.ok.st-gap', 'Recommended') : null,
    h('div.st-layout-facts',
      h('span', h('span.big-number', bytes(o.usable)), h('span.muted', ' of space')),
      h('span', h('span.big-number', String(o.can_fail)), h('span.muted', o.can_fail === 1 ? ' disk can fail' : ' disks can fail'))),
    h('div.st-para', o.summary),
    h('div.muted.st-para', o.protection),
    o.warning ? h('div.st-warning', o.warning) : null));
  return [
    h('section.card.st-section',
      h('h2', 'How should the disks work together?'),
      st.advice.warnings.map((w) => h('div.notice.warn', w)),
      h('p.muted', 'Protection uses some space so the pool survives a broken disk. Space is shown before the small amount TrueNAS keeps for itself.'),
      choices),
    nav(h('button', { type: 'button', onclick: () => { st.step = 0; show(); } }, 'Back'),
      h('button.primary', { type: 'button', onclick: () => { st.step = 2; show(); } }, 'Next')),
  ];
}

// ---- 3. name and create ----
function stepName(st, show) {
  const opt = st.advice.options.find((o) => o.id === st.layout) || st.advice.options[0];
  const input = h('input', { name: 'name', value: st.name, autocomplete: 'off', maxlength: '50', 'aria-describedby': 'pool-name-help' });
  const msg = h('p.error', { role: 'alert' });
  const check = () => {
    const v = input.value.trim();
    st.name = v;
    if (!v) return 'Give the pool a name.';
    if (!namePattern.test(v)) return 'Start with a letter and use only letters, numbers and _ . : -, with no spaces.';
    return '';
  };
  input.addEventListener('input', () => { msg.textContent = check(); });
  const create = h('button.primary', { type: 'button', onclick: async () => {
    const problem = check();
    if (problem) { msg.textContent = problem; return; }
    const disks = [...st.selected];
    const ok = await confirmDialog({
      title: 'Erase these disks?',
      text: `Everything on ${disks.join(', ')} will be erased to make the pool "${st.name}". This cannot be undone.`,
      confirm: 'Erase and create', danger: true, typeToConfirm: st.name,
    });
    if (!ok) return;
    create.disabled = true;
    try {
      await followJob(await post('/api/storage/pools', { name: st.name, disks, layout: opt.id }), 'Creating your pool…');
    } catch (e) { msg.textContent = e.message; create.disabled = false; return; }
    st.created = st.name;
    if (!st.appsPool) {
      try {
        await followJob(await post('/api/storage/apps-pool', { pool: st.name }), 'Getting apps ready…');
        st.appsPool = st.name;
      } catch (e) { toast(`The pool is ready, but apps could not be set up on it: ${e.message}`, 'error'); }
    }
    st.step = 3;
    show();
  } }, 'Create pool');
  return [
    h('section.card.st-section',
      h('h2', 'Name your pool'),
      h('label.field', h('span.label', 'Pool name'), input,
        h('small.muted#pool-name-help', 'Short and simple, like "storage" or "tank". You will see it in folder paths.')),
      msg,
      h('div.notice', h('strong', 'Summary: '),
        `${opt.title}, about ${bytes(opt.usable)} of space, using ${[...st.selected].join(', ')}.`)),
    nav(h('button', { type: 'button', onclick: () => { st.step = 1; show(); } }, 'Back'), create),
  ];
}

// ---- 4. done ----
function stepDone(st) {
  return h('section.card.st-section.st-done',
    h('h2', `Your pool "${st.created}" is ready`),
    st.appsPool === st.created ? h('p', 'Apps will be stored on it too.') : null,
    h('p', 'What next?'),
    h('ul.st-next',
      h('li', link('/shares', h('strong', 'Make a shared folder')), h('span.muted', ' so your computers and phones can store files on the NAS.')),
      h('li', link('/backup', h('strong', 'Set up backups')), h('span.muted', ' so a copy of your files lives somewhere else too.')),
      h('li', link('/storage', h('strong', 'See your storage')), h('span.muted', ' to check its health at any time.'))));
}

