// Set up storage: a step-by-step wizard that turns free disks into a pool.
// Owned by the storage feature.
import { h, mount, get, post, empty, link, toast, confirmDialog, followJob, pageHead, bytes } from '../ui.js';
import { healthPill, diskLabel, tempText, tone, size, andList, goLink } from './storage/common.js';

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
    const show = () => mount(el, h('div.st-wizard', header(st), body(st, show)));
    if (!st.disks.length) {
      mount(el, h('div.st-wizard', header(st, false), empty({ title: 'No free disks' },
        st.hasPools ? 'Every connected disk is already in use. Connect more disks to make another pool.'
          : 'TrueNAS does not see any free disk. Connect one or more disks to your NAS and try again.',
        link('/storage', h('span.button', 'Go to Storage')))));
      return;
    }
    show();
  },
};

function header(st, steps = true) {
  return [
    pageHead({ title: 'Set up storage', back: { href: '/storage', label: 'Storage' }, help: 'storage',
      text: st.hasPools ? 'Make another pool from free disks.' : 'A pool joins your disks together into one place for your files, apps and backups.' }),
    steps ? h('ol.steps.st-steps-bar', { 'aria-label': 'Steps' }, stepNames.map((n, i) => h('li' + (i < st.step || st.step === stepNames.length - 1 ? '.done' : i === st.step ? '.current' : ''), { 'aria-current': i === st.step ? 'step' : null }, n))) : null,
  ];
}

function body(st, show) {
  return [stepDisks, stepLayout, stepName, stepDone][st.step](st, show);
}

// The footer of every step: Cancel on the left as a quiet button, then Back
// and the step's main button on the right. On phones it sticks to the bottom.
function nav(back, next) {
  return h('div.actions.st-wizard-nav',
    link('/storage', h('span.button.ghost.st-cancel', 'Cancel')),
    h('div.st-wizard-nav-end', back, next));
}

function backButton(st, show, step) {
  return h('button', { type: 'button', onclick: () => { st.step = step; show(); } }, 'Back');
}

// A step's heading and one line under it.
function stepHead(title, text) {
  return [h('h2', title), text ? h('p.st-sec-text', text) : null];
}

// A table row that toggles its input when clicked anywhere but on the input itself.
function clickRow(tr, input) {
  tr.addEventListener('click', (e) => {
    if (e.target === input || e.target.closest('a, label')) return;
    input.click();
  });
  return tr;
}

// ---- 1. disks ----
function stepDisks(st, show) {
  const msg = h('p.error', { role: 'alert' });
  const rows = st.disks.map((d) => {
    const id = `st-disk-${d.name}`;
    const box = h('input', { type: 'checkbox', name: 'disk', value: d.name, id, checked: st.selected.has(d.name),
      onchange: (e) => { if (e.target.checked) st.selected.add(d.name); else st.selected.delete(d.name); paint(); } });
    const t = tone(d.verdict);
    return clickRow(h('tr.st-pick',
      h('td.st-pick-box', box),
      h('td.st-name',
        h('label', { for: id }, h('strong', d.name)),
        h('span.st-row-sub.n', [diskLabel(d), d.model].filter(Boolean).join(', ')),
        t === 'warn' || t === 'bad' ? h('span.st-why.n.' + t, d.verdict.reasons[0] || d.verdict.title) : null),
      h('td.w.st-num', size(d.size)),
      h('td.w', d.model || 'Unknown model'),
      h('td.w', tempText(d.temp, d.type)),
      h('td.w', healthPill(d.verdict), (t === 'warn' || t === 'bad') && d.verdict.reasons.length ? h('span.st-why.' + t, d.verdict.reasons[0]) : null)), box);
  });
  const count = h('p.st-count', { 'aria-live': 'polite' });
  const paint = () => {
    const picked = st.disks.filter((d) => st.selected.has(d.name));
    count.replaceChildren(picked.length
      ? h('span', h('strong', `${picked.length} disk${picked.length === 1 ? '' : 's'} picked`), ', ', size(picked.reduce((a, d) => a + d.size, 0)), ' in total.')
      : 'No disk picked yet.');
  };
  paint();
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
  return h('section.st-sec.st-step',
    stepHead('Which disks should the pool use?', 'We picked every free disk of the same kind. Everything on the disks you pick will be erased.'),
    h('div.card.st-panel.st-table-panel',
      h('table.table.st-table.st-pick-table',
        h('thead', h('tr', h('th', h('span.sr-only', 'Use')), h('th', 'Disk'), h('th.w', 'Size'), h('th.w', 'Model'), h('th.w', 'Temperature'), h('th.w', 'Health'))),
        h('tbody', rows)),
      h('div.st-panel-foot', count)),
    msg,
    nav(null, next));
}

// ---- 2. layout ----
function stepLayout(st, show) {
  const opts = st.advice.options;
  const rows = opts.map((o) => {
    const id = `st-layout-${o.id}`;
    const radio = h('input', { type: 'radio', name: 'layout', value: o.id, id, checked: o.id === st.layout, onchange: () => { st.layout = o.id; } });
    const fail = o.can_fail === 1 ? '1 disk' : o.can_fail ? `${o.can_fail} disks` : 'None';
    return clickRow(h('tr.st-pick',
      h('td.st-pick-box', radio),
      h('td.st-name',
        h('label', { for: id }, h('strong', o.title), o.recommended ? h('span.st-rec', 'Recommended') : null),
        h('span.st-row-sub', `${o.summary} ${o.protection}`),
        h('span.st-row-sub.n', `${bytes(o.usable)} of space, ${fail === 'None' ? 'no disk' : fail} can fail.`),
        o.warning ? h('span.st-why.bad', o.warning) : null),
      h('td.w.st-num', size(o.usable)),
      h('td.w' + (o.can_fail ? '' : '.st-warn-text'), fail)), radio);
  });
  return h('section.st-sec.st-step',
    stepHead('How should the disks work together?', 'Protection uses some space so the pool survives a broken disk. Space is shown before the small amount TrueNAS keeps for itself.'),
    st.advice.warnings.map((w) => h('div.notice.warn', h('p', w))),
    h('div.card.st-panel.st-table-panel',
      h('table.table.st-table.st-pick-table',
        h('thead', h('tr', h('th', h('span.sr-only', 'Choose')), h('th', 'Layout'), h('th.w', 'Space'), h('th.w', 'Disks that can fail'))),
        h('tbody', rows))),
    nav(backButton(st, show, 0),
      h('button.primary', { type: 'button', onclick: () => { st.step = 2; show(); } }, 'Next')));
}

// ---- 3. name and create ----
function stepName(st, show) {
  const opt = st.advice.options.find((o) => o.id === st.layout) || st.advice.options[0];
  const input = h('input', { name: 'name', id: 'st-pool-name', value: st.name, autocomplete: 'off', maxlength: '50', 'aria-describedby': 'pool-name-help' });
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
  const picked = [...st.selected];
  return h('section.st-sec.st-step',
    stepHead('Name your pool', 'Check what will be made, then create the pool.'),
    h('div.card.st-panel',
      h('div.st-block',
        h('label.field', { for: 'st-pool-name' }, h('span.label', 'Pool name'), input,
          h('small.muted#pool-name-help', 'Short and simple, like "storage" or "tank". You will see it in folder paths.')),
        msg),
      h('div.st-block',
        h('h3', 'What will be made'),
        h('dl.st-facts',
          h('dt', 'Layout'), h('dd', opt.title),
          h('dt', 'Space'), h('dd', 'About ', size(opt.usable)),
          h('dt', 'Disks that can fail'), h('dd', opt.can_fail === 1 ? '1 disk' : opt.can_fail ? `${opt.can_fail} disks` : 'None'),
          h('dt', 'Disks'), h('dd', `${andList(picked)}. Everything on them will be erased.`)))),
    nav(backButton(st, show, 1), create));
}

// ---- 4. done ----
function stepDone(st) {
  const next = (path, title, text) => h('li.st-row',
    h('div.st-row-main', h('strong', link(path, title)), h('span.st-row-text', text)),
    goLink(path, title));
  return h('section.st-sec.st-step.st-done',
    h('h2', `Your pool "${st.created}" is ready`),
    h('p.st-sec-text', st.appsPool === st.created ? 'Apps will be stored on it too.' : 'You can see it on the Storage page at any time.'),
    h('h3.st-next-title', 'What next?'),
    h('div.card.st-panel', h('ul.list.st-rows',
      next('/shares', 'Make a shared folder', 'Let your computers and phones store files on the NAS.'),
      next('/backup', 'Set up backups', 'Keep a copy of your files somewhere else too.'),
      next('/storage', 'See your storage', 'Check its health at any time.'))));
}
