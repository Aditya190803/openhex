// Set up storage: a step-by-step wizard that turns free disks into a pool.
// Owned by the storage feature.
import { h, mount, get, post, empty, link, toast, confirmDialog, followJob, pageHead, bytes, card, kvList, list, listRow, badge, icon } from '../ui.js';
import { healthPill, diskLabel, tempText, tone, size, andList, layoutBar, layoutKey } from './storage/common.js';
import { radioRows } from './storage/dialogs.js';
import { boxArt, driveArt } from '../shell/objects.js';
import { encryptionChoice, checkEncryption, saveSecretDialog } from './storage/encryption.js';

const stepNames = ['Disks', 'Layout', 'Name', 'Done'];
const namePattern = /^[A-Za-z][A-Za-z0-9_.:-]*$/;
const plural = (n, one, many) => `${n} ${n === 1 ? one : many}`;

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
      // Encryption is off by default; see storage/encryption.js.
      enc: { on: false, mode: 'passphrase', passphrase: '', again: '' },
    };
    const show = () => {
      mount(el, h('div.st-wizard', header(st), body(st, show)));
      if (st.step && document.scrollingElement) document.scrollingElement.scrollTop = 0;
    };
    if (!st.disks.length) {
      mount(el, h('div.st-wizard', header(st, false), card({}, empty({ icon: 'hard-drive', title: 'No free disks' },
        st.hasPools ? 'Every connected disk is already in use. Connect more disks to make another pool.'
          : 'TrueNAS does not see any free disk. Connect one or more disks to your NAS and try again.',
        link('/storage', h('span.button', 'Go to Storage'))))));
      return;
    }
    show();
  },
};

function header(st, steps = true) {
  const done = st.step === stepNames.length - 1;
  return [
    pageHead({ title: 'Set up storage', back: { href: '/storage', label: 'Storage' }, help: 'storage',
      text: st.hasPools ? 'Make another pool from free disks.' : 'A pool joins your disks together into one place for your files, apps and backups.' }),
    steps ? h('ol.st-stepper', { 'aria-label': 'Steps' }, stepNames.map((n, i) => {
      const state = i < st.step || done ? 'done' : i === st.step ? 'current' : 'todo';
      return h('li.st-stepper-item.' + state, { 'aria-current': i === st.step ? 'step' : null },
        h('span.st-stepper-dot', { 'aria-hidden': 'true' }, state === 'done' ? icon('check') : String(i + 1)),
        h('span.st-stepper-name', n, state === 'done' ? h('span.sr-only', ' (done)') : null));
    })) : null,
  ];
}

function body(st, show) {
  return [stepDisks, stepLayout, stepName, stepDone][st.step](st, show);
}

// The foot of every step's card: a summary on the left, then Cancel, Back
// and the step's one primary button on the right.
function foot(summary, back, next) {
  return [
    h('span.grow.st-wizard-summary', { 'aria-live': 'polite' }, summary),
    link('/storage', h('span.button.ghost', 'Cancel')),
    back, next,
  ];
}

function backButton(st, show, step) {
  return h('button', { type: 'button', onclick: () => { st.step = step; show(); } }, 'Back');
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
  const msg = h('span.error.st-wizard-error', { role: 'alert' });
  const boxes = [];
  const rows = st.disks.map((d) => {
    const id = `st-disk-${d.name}`;
    const box = h('input', { type: 'checkbox', name: 'disk', value: d.name, id, checked: st.selected.has(d.name),
      onchange: (e) => { if (e.target.checked) st.selected.add(d.name); else st.selected.delete(d.name); paint(); } });
    boxes.push(box);
    const t = tone(d.verdict);
    const tr = clickRow(h('tr.st-pick',
      h('td.st-pick-box', box),
      h('td',
        h('div.cell-media',
          h('span.list-media', icon('hard-drive')),
          h('span.st-cell-text',
            h('label.st-cell-title', { for: id }, d.name),
            h('span.st-cell-sub.w', diskLabel(d)),
            h('span.st-cell-sub.n', [diskLabel(d), d.model].filter(Boolean).join(', ')),
            t === 'warn' || t === 'bad' ? h('span.st-why.' + t, d.verdict.reasons[0] || d.verdict.title) : null))),
      h('td.w.num', size(d.size)),
      h('td.w.st-model', d.model || 'Unknown model'),
      h('td.w.num', tempText(d.temp, d.type)),
      h('td', healthPill(d.verdict))), box);
    tr.dataset.disk = d.name;
    return tr;
  });
  const all = h('input', { type: 'checkbox', 'aria-label': 'Pick every disk', onchange: () => {
    for (const b of boxes) if (b.checked !== all.checked) { b.checked = all.checked; b.dispatchEvent(new Event('change')); }
  } });
  const summary = h('span');
  const paint = () => {
    const picked = st.disks.filter((d) => st.selected.has(d.name));
    all.checked = picked.length === st.disks.length;
    all.indeterminate = picked.length > 0 && picked.length < st.disks.length;
    summary.replaceChildren(picked.length
      ? h('span', h('strong', `${plural(picked.length, 'disk', 'disks')} picked`), ', ', size(picked.reduce((a, d) => a + d.size, 0)), ' in total')
      : 'No disk picked yet');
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
  return [suggestion(st, show), card({
    title: st.advice.options.length ? 'Or pick the disks yourself' : 'Which disks should the pool use?', cls: 'st-wizard-card',
    sub: 'We picked every free disk of the same kind. Everything on the disks you pick will be erased.',
    foot: foot([summary, msg], null, next),
  },
  h('div.table-wrap', h('table.table.st-pick-table',
    h('thead', h('tr', h('th.st-pick-box', all), h('th', 'Disk'), h('th.w.num', 'Size'), h('th.w', 'Model'), h('th.w.num', 'Temperature'), h('th', 'Health'))),
    h('tbody', rows))))];
}

// The choice OpenHex would make for these disks, ready to take as it is: most
// people never need the steps in between.
function suggestion(st, show) {
  const o = st.advice.options.find((x) => x.recommended) || st.advice.options[0];
  if (!o || !st.selected.size) return null;
  const n = st.selected.size;
  return h('section.tile.st-suggest', { 'aria-label': 'What we suggest' }, boxArt(92, n),
    h('div.st-suggest-text', h('h2', n === 1 ? 'Use your free disk' : n === 2 ? 'Use both disks together' : `Use all ${n} disks together`),
      h('p', `You get about ${bytes(o.usable)}. ${o.can_fail ? `If ${o.can_fail === 1 ? '1 disk fails' : `${o.can_fail} disks fail`}, nothing is lost.` : 'If a disk fails, its files are lost, so keep a backup.'}`)),
    h('button.primary', { type: 'button', onclick: () => { st.layout = o.id; st.step = 2; show(); } }, 'Use this'));
}

// ---- 2. layout ----
function failText(n) { return n === 1 ? '1 disk can fail' : n ? `${n} disks can fail` : 'No disk can fail'; }

function stepLayout(st, show) {
  const opts = st.advice.options;
  const picked = Math.max(0, opts.findIndex((o) => o.id === st.layout));
  const strip = (o) => h('span.st-option-strip', { 'aria-hidden': 'true' },
    (o.vdevs || []).map((v) => layoutBar(v.type, v.disks.length)), (o.spares || []).length ? layoutBar('SPARE', 0, o.spares.length) : null);
  const choices = radioRows('layout', opts.map((o) => ({
    value: o.id,
    title: o.title,
    badge: o.recommended ? badge('accent', 'Recommended') : null,
    fact: h('span.st-option-num', h('strong', size(o.usable)), h('span', failText(o.can_fail))),
    text: `${o.summary} ${o.protection}`,
    extra: strip(o),
    warning: o.warning,
  })), picked);
  choices.classList.add('flush');
  choices.addEventListener('change', (e) => { if (e.target.name === 'layout') st.layout = e.target.value; });
  const anyProt = opts.some((o) => o.can_fail > 0);
  return card({
    title: 'How should the disks work together?', cls: 'st-wizard-card',
    sub: 'Protection uses some space so the pool survives a broken disk. Space is shown before the small amount TrueNAS keeps for itself.',
    foot: foot(anyProt ? layoutKey({ prot: true, spare: opts.some((o) => (o.spares || []).length) }) : null, backButton(st, show, 0),
      h('button.primary', { type: 'button', onclick: () => { st.step = 2; show(); } }, 'Next')),
  },
  st.advice.warnings.length ? h('div.card-body.st-wizard-notes', st.advice.warnings.map((w) => h('p.st-note.warn', w))) : null,
  choices);
}

// ---- 3. name and create ----
function stepName(st, show) {
  const opt = st.advice.options.find((o) => o.id === st.layout) || st.advice.options[0];
  const input = h('input', { name: 'name', id: 'st-pool-name', value: st.name, autocomplete: 'off', maxlength: '50', spellcheck: 'false', 'aria-describedby': 'pool-name-help' });
  const msg = h('p.error', { role: 'alert' });
  const check = () => {
    const v = input.value.trim();
    st.name = v;
    if (!v) return 'Give the pool a name.';
    if (!namePattern.test(v)) return 'Start with a letter and use only letters, numbers and _ . : -, with no spaces.';
    return '';
  };
  input.addEventListener('input', () => { msg.textContent = check(); });
  const encEl = encryptionChoice(st.enc);
  const create = h('button.primary', { type: 'button', onclick: async () => {
    const problem = check();
    if (problem) { msg.textContent = problem; return; }
    const encProblem = checkEncryption(st.enc);
    if (encProblem) { encEl.showError(encProblem); return; }
    const disks = [...st.selected];
    // An encrypted pool's key or passphrase is saved first: without it the files are gone.
    let encryption = null;
    if (st.enc.on) {
      try {
        encryption = await saveSecretDialog({ name: st.name, mode: st.enc.mode, passphrase: st.enc.passphrase });
      } catch (e) { encEl.showError(e.message); return; }
      if (!encryption) return;
      encryption.saved = true;
    }
    const ok = await confirmDialog({
      title: `Make the pool ${st.name}`,
      text: `Everything on ${andList(disks)} will be erased for good. This cannot be undone.`,
      extra: h('div.st-erase', h('h3', disks.length === 1 ? 'This disk will be erased' : `These ${disks.length} disks will be erased`),
        h('ul', st.disks.filter((d) => st.selected.has(d.name)).map((d) => h('li', driveArt(36, 'bad'),
          h('span', h('strong', d.name), h('span', [diskLabel(d), d.model].filter(Boolean).join(', '))), tempText(d.temp, d.type))))),
      confirm: 'Erase and create', danger: true, typeToConfirm: st.name,
    });
    if (!ok) return;
    create.disabled = true;
    try {
      const req = { name: st.name, disks, layout: opt.id };
      if (encryption) req.encryption = encryption;
      await followJob(await post('/api/storage/pools', req), 'Creating your pool…');
    } catch (e) { msg.textContent = e.message; create.disabled = false; return; }
    st.created = st.name;
    st.createdEnc = encryption ? st.enc.mode : null;
    st.enc.passphrase = st.enc.again = '';
    if (!st.appsPool) {
      try {
        await followJob(await post('/api/storage/apps-pool', { pool: st.name }), 'Getting apps ready…');
        st.appsPool = st.name;
      } catch (e) { toast(`The pool is ready, but apps could not be set up on it: ${e.message}`, 'error'); }
    }
    st.step = 3;
    show();
  } }, 'Create pool');
  input.addEventListener('keydown', (e) => { if (e.key === 'Enter') { e.preventDefault(); create.click(); } });
  const picked = [...st.selected];
  return card({
    title: 'Name your pool', cls: 'st-wizard-card',
    sub: 'Check what will be made, then create the pool.',
    foot: foot(h('span.st-warn-text', 'The picked disks are erased when you create the pool.'), backButton(st, show, 1), create),
  },
  h('div.card-body.st-name-body',
    h('label.field', { for: 'st-pool-name' }, h('span.label', 'Pool name'), input,
      h('small.muted#pool-name-help', 'Short and simple, like "storage" or "tank". You will see it in folder paths.')),
    msg),
  h('div.card-body.enc-wizard', encEl),
  kvList([
    ['Layout', opt.title],
    ['Space', h('span', 'About ', size(opt.usable))],
    ['Disks that can fail', opt.can_fail === 1 ? '1 disk' : opt.can_fail ? `${opt.can_fail} disks` : 'None'],
    ['Disks', `${andList(picked)}. Everything on them will be erased.`],
  ]));
}

// The Done step's line about the lock of an encrypted pool.
function encDoneText(st) {
  if (st.createdEnc === 'passphrase') return 'It is encrypted. After the NAS restarts, unlock it with your passphrase on the Storage page.';
  if (st.createdEnc === 'key') return 'It is encrypted with the key file you saved. TrueNAS unlocks it by itself when it starts.';
  return '';
}

// ---- 4. done ----
function stepDone(st) {
  const next = (path, ic, title, text) => listRow({ href: path, media: ic, title, sub: text });
  return card({ cls: 'st-wizard-card st-done' },
    h('div.card-body.st-done-head',
      h('span.st-done-icon', icon('circle-check')),
      h('div',
        h('h2', `Your pool "${st.created}" is ready`),
        h('p', st.appsPool === st.created ? 'Apps will be stored on it too. Here is what you can do next.' : 'You can see it on the Storage page at any time. Here is what you can do next.'),
        encDoneText(st) ? h('p.enc-done', icon('lock'), h('span', encDoneText(st))) : null)),
    list([
      next('/shares', 'folder-plus', 'Make a shared folder', 'Let your computers and phones store files on the NAS.'),
      next('/backup', 'history', 'Set up backups', 'Keep a copy of your files somewhere else too.'),
      next('/storage', 'hard-drive', 'See your storage', 'Check its health at any time.'),
    ]));
}
