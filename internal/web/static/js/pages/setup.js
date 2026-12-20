// Set up storage: a step-by-step wizard that turns free disks into a pool.
// Owned by the storage feature.
import { h, mount, get, post, empty, link, toast, confirmDialog, followJob, icon } from '../ui.js';
import { healthPill, diskLabel, tempTag, diskIcon, layoutBar, layoutKey, parityOf, tone, size, backLink } from './storage/common.js';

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
      mount(el, h('div.st-wizard', header(st, false), empty({ icon: 'hard-drive', title: 'No free disks' },
        st.hasPools ? 'Every connected disk is already in use. Connect more disks to make another pool.'
          : 'TrueNAS does not see any free disk. Connect one or more disks to your NAS and try again.',
        link('/storage', h('span.button', icon('arrow-left'), 'Go to Storage')))));
      return;
    }
    show();
  },
};

function header(st, steps = true) {
  return [
    backLink('/storage', 'Storage'),
    h('div.st-wizard-head',
      h('span.st-wizard-ico', icon('sparkles')),
      h('div',
        h('h1', 'Set up storage'),
        h('p.muted', st.hasPools ? 'Make another pool from free disks.' : 'A pool joins your disks together into one place for your files, apps and backups.'))),
    steps ? h('ol.steps.st-steps-bar', stepNames.map((n, i) => h('li' + (i < st.step || st.step === stepNames.length - 1 ? '.done' : i === st.step ? '.current' : ''), { 'aria-current': i === st.step ? 'step' : null }, n))) : null,
  ];
}

function body(st, show) {
  return [stepDisks, stepLayout, stepName, stepDone][st.step](st, show);
}

// The footer of every step: Cancel on the left as a quiet button, then Back
// and the step's main button on the right. On phones it sticks to the bottom.
function nav(back, next) {
  return h('div.actions.st-wizard-nav',
    link('/storage', h('span.button.st-cancel', 'Cancel')),
    h('div.st-wizard-nav-end', back, next));
}

function backButton(st, show, step) {
  return h('button', { type: 'button', onclick: () => { st.step = step; show(); } }, icon('arrow-left'), 'Back');
}

function stepHead(ic, title, text) {
  return h('div.st-step-head', h('span.tone-tile', icon(ic)), h('div', h('h2', title), text ? h('p.muted', text) : null));
}

// ---- 1. disks ----
function stepDisks(st, show) {
  const msg = h('p.error', { role: 'alert' });
  const rows = st.disks.map((d) => {
    const box = h('input', { type: 'checkbox', name: 'disk', value: d.name, checked: st.selected.has(d.name),
      onchange: (e) => { if (e.target.checked) st.selected.add(d.name); else st.selected.delete(d.name); paint(); } });
    return h('label.choice.st-disk-choice', box,
      diskIcon(d),
      h('span.st-disk-text',
        h('span.st-disk-name', h('strong', d.name), h('span.st-disk-size', diskLabel(d))),
        h('span.st-row-sub', d.model || 'Unknown model'),
        d.verdict.level !== 'good' ? h('span.st-disk-warn', healthPill(d.verdict),
          d.verdict.reasons.length ? h('span.st-why.' + tone(d.verdict), d.verdict.reasons[0]) : null) : null),
      h('span.st-disk-meta', tempTag(d.temp, d.type)));
  });
  const summary = () => {
    const picked = st.disks.filter((d) => st.selected.has(d.name));
    if (!picked.length) return 'No disk picked.';
    return h('span', `${picked.length} disk${picked.length === 1 ? '' : 's'} picked, `, size(picked.reduce((a, d) => a + d.size, 0)), ' in total.');
  };
  const count = h('p.st-count');
  const paint = () => {
    count.replaceChildren(icon(st.selected.size ? 'circle-check' : 'circle-dot'), summary());
    count.classList.toggle('ok', st.selected.size > 0);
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
  } }, 'Next', icon('arrow-right'));
  return [
    h('section.card.st-section',
      stepHead('hard-drive', 'Which disks should the pool use?', 'We picked every free disk of the same kind.'),
      h('div.st-disk-list', rows),
      h('div.st-step-foot', count, h('p.st-erase', icon('triangle-alert'), 'Everything on the disks you pick will be erased.')),
      msg,
      nav(null, next)),
  ];
}

// ---- 2. layout ----
function vdevPreview(o) {
  const spares = (o.spares || []).length;
  return h('div.st-preview', (o.vdevs || []).map((v) => h('div.st-preview-group',
    h('span.st-preview-kind', v.type === 'STRIPE' ? 'No protection' : v.type),
    layoutBar(v.type, v.disks.length))),
  spares ? h('div.st-preview-group', h('span.st-preview-kind', spares === 1 ? 'Spare' : 'Spares'), layoutBar('SPARE', 0, spares)) : null);
}

// Which kinds of block an option's strip shows, for its key.
function keyOf(opts) {
  return {
    prot: opts.some((o) => (o.vdevs || []).some((v) => parityOf(v.type, v.disks.length) > 0)),
    spare: opts.some((o) => (o.spares || []).length > 0),
  };
}

function stepLayout(st, show) {
  const opts = st.advice.options;
  const choices = opts.map((o) => h('label.choice.st-layout' + (o.recommended ? '.rec' : '') + (o.can_fail ? '' : '.risky'),
    h('input', { type: 'radio', name: 'layout', value: o.id, checked: o.id === st.layout, onchange: () => { st.layout = o.id; } }),
    o.recommended ? h('span.st-rec', icon('star'), 'Recommended') : null,
    h('div.st-layout-head', h('strong', o.title)),
    h('div.st-layout-facts',
      h('div.st-fact', h('span.big-number', size(o.usable)), h('span.st-fact-label', icon('database'), 'of space')),
      h('div.st-fact.' + (o.can_fail ? 'ok' : 'warn'), h('span.big-number', String(o.can_fail)),
        h('span.st-fact-label', icon(o.can_fail ? 'shield-check' : 'shield-off'), o.can_fail === 1 ? 'disk can fail' : 'disks can fail'))),
    vdevPreview(o),
    h('div.st-layout-text', o.summary),
    h('div.st-layout-prot', o.protection),
    o.warning ? h('div.st-warning', icon('triangle-alert'), o.warning) : null));
  return [
    h('section.card.st-section',
      stepHead('layers', 'How should the disks work together?', 'Protection uses some space so the pool survives a broken disk. Space is shown before the small amount TrueNAS keeps for itself.'),
      st.advice.warnings.map((w) => h('div.notice.warn', icon('triangle-alert'), h('p', w))),
      h('div.st-layouts', choices),
      h('div.st-legend-line', h('span.hint', 'Each block is one disk:'), layoutKey(keyOf(opts))),
      nav(backButton(st, show, 0),
        h('button.primary', { type: 'button', onclick: () => { st.step = 2; show(); } }, 'Next', icon('arrow-right')))),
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
  } }, icon('check'), 'Create pool');
  const picked = [...st.selected];
  return [
    h('section.card.st-section',
      stepHead('pencil', 'Name your pool', 'Check the summary, then create the pool.'),
      h('div.st-name-grid',
        h('div',
          h('label.field', h('span.label', 'Pool name'), input,
            h('small.muted#pool-name-help', 'Short and simple, like "storage" or "tank". You will see it in folder paths.')),
          msg),
        h('div.st-summary',
          h('h3', 'Summary'),
          h('dl.kv.st-kv',
            h('dt', 'Layout'), h('dd', opt.title),
            h('dt', 'Space'), h('dd', 'about ', size(opt.usable)),
            h('dt', 'Can fail'), h('dd', opt.can_fail === 1 ? '1 disk' : `${opt.can_fail} disks`),
            h('dt', 'Disks'), h('dd', h('span.st-tags', picked.map((n) => h('span.st-tag', icon('hard-drive'), n))))),
          vdevPreview(opt),
          layoutKey(keyOf([opt])),
          h('p.st-erase', icon('triangle-alert'), 'These disks will be erased.'))),
      nav(backButton(st, show, 1), create)),
  ];
}

// ---- 4. done ----
function stepDone(st) {
  const next = (path, ic, t, title, text) => link(path, h('span.st-next-card',
    h('span.tone-tile' + (t ? '.' + t : ''), icon(ic)), h('span.st-next-text', h('strong', title), h('span.muted', text)), icon('chevron-right')));
  return h('section.card.st-section.st-done',
    h('div.st-done-badge', icon('circle-check-big')),
    h('h2', `Your pool "${st.created}" is ready`),
    st.appsPool === st.created ? h('p.muted', 'Apps will be stored on it too.') : null,
    h('h3.st-next-title', 'What next?'),
    h('div.st-next',
      next('/shares', 'folder-plus', '', 'Make a shared folder', 'Let your computers and phones store files on the NAS.'),
      next('/backup', 'history', '', 'Set up backups', 'Keep a copy of your files somewhere else too.'),
      next('/storage', 'hard-drive', '', 'See your storage', 'Check its health at any time.')));
}
