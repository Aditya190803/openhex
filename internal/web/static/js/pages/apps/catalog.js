// /apps/catalog: browse and search the TrueNAS app catalog.
// /apps/catalog/<name>: one app, what it does, and (behind "Change settings")
// its full install form. Install is one tap: openInstallSheet() shows what
// OpenHex will do and asks only what it cannot fill in itself.
import { h, mount, get, post, followJob, toast, action, empty, link, go, modal, field, pageHead, card, notice,
  badge, list, listRow, sectionHead, kvList, icon, iconButton, num } from '../../ui.js';
import { enc, avatar, outLink, catLabel, linkButton, catalogHref } from './common.js';
import { fieldInput, readValues, applyShowIf, defaultsOf, withShowIf, sentence } from './form.js';

const PAGE = 48;
const POPULAR = 8;

const hrefOf = (a) => catalogHref(a.name, a.train);

// Installed apps by the catalog app they came from, so a catalog card can say "Open".
async function installedBy() {
  try {
    const r = await get('/api/apps');
    const m = new Map();
    for (const x of (r && r.apps) || []) if (!x.custom && x.catalog_app && !m.has(x.catalog_app)) m.set(x.catalog_app, x);
    return m;
  } catch { return new Map(); }
}

export async function renderCatalog(el, ctx) {
  const [data, mine] = await Promise.all([get('/api/apps/catalog'), installedBy()]);
  const refresh = () => renderCatalog(el, ctx);
  const head = pageHead({
    title: 'App catalog', back: { href: '/apps', label: 'Apps' }, help: 'apps',
    text: `${data.apps.length} apps from the TrueNAS catalog. Pick one to see what it does and install it.`,
    actions: [
      linkButton('/apps/custom', 'Custom app'),
      h('button', { type: 'button', onclick: action(async () => {
        await followJob(await post('/api/apps/catalog/refresh'), 'Checking for new apps…');
        toast('The catalog is up to date.');
        refresh();
      }) }, 'Check for new apps')],
  });

  const warn = data.needs_pool && !data.pools ? notice('warn', ['Apps need a storage pool to live on. You can look around, but ',
    link('/setup', 'make a storage pool'), ' before installing.']) : null;
  if (!data.apps.length) {
    return mount(el, h('div.apps-page', head, warn, card({},
      empty({ icon: 'layout-grid', title: 'The catalog is empty' },
        'TrueNAS has not loaded its app catalog yet. Choose a pool for apps, then check for new apps.'))));
  }

  const search = h('input', { type: 'search', placeholder: 'Search apps, like "photos" or "media server"', 'aria-label': 'Search apps', autocomplete: 'off', spellcheck: 'false' });
  const counts = {};
  for (const a of data.apps) for (const c of a.categories) counts[c] = (counts[c] || 0) + 1;
  const cats = [...data.categories].sort((x, y) => catLabel(x).localeCompare(catLabel(y)));
  const catSel = h('select', { 'aria-label': 'Category' },
    h('option', { value: '' }, `All categories (${data.apps.length})`),
    cats.map((c) => h('option', { value: c }, `${catLabel(c)} (${counts[c] || 0})`)));
  const results = h('div.apps-results', { 'aria-live': 'polite' });
  let shown = PAGE;

  const clear = () => { search.value = ''; catSel.value = ''; shown = PAGE; draw(); search.focus(); };
  const draw = () => {
    const q = search.value.trim().toLowerCase();
    const c = catSel.value;
    const match = data.apps.filter((a) => (!c || a.categories.includes(c)) && (!q ||
      a.title.toLowerCase().includes(q) || a.name.includes(q) || a.description.toLowerCase().includes(q) ||
      a.tags.some((t) => t.includes(q)) || a.categories.some((t) => t.includes(q))));
    const parts = [];
    if (!q && !c) {
      const popular = data.apps.filter((a) => a.popular).slice(0, POPULAR);
      if (popular.length) {
        parts.push(h('section.apps-block', { 'aria-label': 'Popular' },
          sectionHead('Popular'),
          h('div.apps-featured', popular.map((a) => featureCard(a, mine)))));
      }
    }
    const title = q || c ? `${match.length} ${match.length === 1 ? 'app matches' : 'apps match'}` : 'All apps';
    if (!match.length) {
      parts.push(h('section.apps-block', sectionHead(title), card({},
        empty({ icon: 'search', title: 'No apps match' }, 'Try another word, or pick All categories.',
          h('button', { type: 'button', onclick: clear }, 'Clear search')))));
    } else {
      const left = match.length - shown;
      parts.push(h('section.apps-block', { 'aria-label': title },
        sectionHead(title, q || c ? h('button.link', { type: 'button', onclick: clear }, 'Clear search') : null),
        h('ul.apps-tiles', match.slice(0, shown).map((a) => h('li', tile(a, mine)))),
        left > 0 ? h('div.apps-more',
          h('button', { type: 'button', onclick: () => { shown += PAGE * 2; draw(); } }, `Show ${Math.min(left, PAGE * 2)} more`),
          h('span.apps-more-note', `${left} more not shown`)) : null));
    }
    mount(results, parts);
  };
  search.addEventListener('input', () => { shown = PAGE; draw(); });
  catSel.addEventListener('change', () => { shown = PAGE; draw(); });
  mount(el, h('div.apps-page', head, warn,
    h('div.apps-toolbar', { role: 'search' },
      h('label.apps-search', icon('search'), search),
      catSel),
    results));
  draw();
}

// A popular app as a larger card: 64px logo, name, one line, Install or Open.
function featureCard(a, mine) {
  const got = mine.get(a.name);
  const name = link(hrefOf(a), a.title);
  name.className = 'apps-feature-name';
  const btn = got ? linkButton(`/apps/installed/${enc(got.name)}`, 'Open') : installButton(a);
  btn.classList.add('sm');
  btn.setAttribute('aria-label', `${got ? 'Open' : 'Install'} ${a.title}`);
  return h('article.card.apps-feature',
    avatar(a.name, a.title, 'big'),
    h('div.apps-feature-text',
      h('h3', name),
      h('p.apps-feature-desc', a.description)),
    h('div.apps-feature-foot',
      h('span.apps-feature-cat', a.categories[0] ? catLabel(a.categories[0]) : ''),
      btn));
}

// The Install button of a catalog card: opens the install sheet right here.
function installButton(a) {
  return h('button', { type: 'button', onclick: (e) => { e.preventDefault(); e.stopPropagation(); openInstallSheet(a.name, a.train); } }, 'Install');
}

// One catalog app as a compact card: 48px logo, name, two lines on what it
// does, its category and Install (or Installed). The whole card opens the app.
function tile(a, mine = new Map()) {
  const c = a.categories[0];
  const name = link(hrefOf(a), a.title);
  name.className = 'apps-tile-name';
  const got = mine.get(a.name) || a.installed;
  let side = null;
  if (got) side = badge('ok', 'Installed');
  else {
    side = installButton(a);
    side.classList.add('sm');
    side.setAttribute('aria-label', `Install ${a.title}`);
  }
  return h('article.card.apps-tile',
    avatar(a.name, a.title, 'lg'),
    h('div.apps-tile-text',
      name,
      h('span.apps-tile-desc', a.description),
      h('span.apps-tile-meta', h('span', c ? catLabel(c) : ''), side)));
}

// ---- one app ----

export async function renderCatalogApp(el, ctx, name) {
  const params = new URLSearchParams(location.search);
  const train = params.get('train');
  const [data, mine] = await Promise.all([
    get(`/api/apps/catalog/${enc(name)}${train ? `?train=${enc(train)}` : ''}`), installedBy()]);
  const a = data.app;
  const plan = data.plan || {};
  const ready = data.docker && data.docker.pool;
  const canInstall = ready || plan.pool || (plan.pools || []).length > 0;
  const got = mine.get(a.name);

  // The full form, for people who want to choose the name, folders and
  // ports themselves. It shows after "Change settings".
  const install = ready ? installForm(data) : null;
  const showSettings = () => {
    if (!install) return;
    install.hidden = false;
    install.scrollIntoView?.({ behavior: 'smooth', block: 'start' });
    const first = install.querySelector('input[name=app_name]');
    if (first) first.focus({ preventScroll: true });
  };
  if (install) install.hidden = params.get('settings') !== '1';
  const installBtn = canInstall
    ? h('a.button.primary', { href: '#apps-install', role: 'button', onclick: (e) => {
      e.preventDefault();
      openInstallSheet(a.name, a.train, { data, onSettings: install ? showSettings : null });
    } }, 'Install')
    : linkButton('/setup', 'Make a storage pool', 'primary');

  const head = pageHead({
    title: a.title, media: avatar(a.name, a.title, 'big'), back: { href: '/apps/catalog', label: 'App catalog' }, help: 'apps',
    text: a.description,
    actions: [a.home ? outLink(a.home, [icon('external-link'), 'Website'], '.button') : null, installBtn],
  });
  head.classList.add('apps-store-head');
  // App Store style facts under the description: category, version, where it comes from.
  const meta = h('dl.apps-meta',
    a.categories.length ? h('div', h('dt', a.categories.length > 1 ? 'Categories' : 'Category'), h('dd', a.categories.map(catLabel).join(', '))) : null,
    a.version ? h('div', h('dt', 'Version'), h('dd', a.version)) : null,
    h('div', h('dt', 'From'), h('dd', a.train === 'community' ? 'Community' : 'TrueNAS')),
    got ? h('div', h('dt', 'On this NAS'), h('dd', badge('ok', 'Installed'))) : null);
  head.querySelector('.page-head-text').append(meta);

  // The readme's paragraphs, without its headings (a line that only names the app).
  const paras = (a.readme || '').split('\n\n').map((p) => p.trim())
    .filter((p) => p.split(/\s+/).length >= 5 && !/^[!#*=]/.test(p) && !/:$/.test(p) && p !== a.description.trim()).slice(0, 12);
  const about = card({ title: 'About', cls: 'apps-about' },
    h('div.apps-prose', paras.length ? paras.slice(0, 2).map((p) => h('p', p)) : h('p', a.description),
      paras.length > 2 ? h('details.apps-readme', h('summary', `More about ${a.title}`), paras.slice(2).map((p) => h('p', p))) : null),
    kvList([
      a.home ? ['Website', outLink(a.home, a.home.replace(/^https?:\/\//, '').replace(/\/$/, ''))] : null,
      ['Comes from', a.train === 'community' ? 'The community collection' : 'The TrueNAS collection'],
      ['Installs on', ready ? `The ${data.docker.pool} pool` : plan.pool ? `The ${plan.pool} pool` : (plan.pools || []).length ? 'The pool you pick' : 'Make a storage pool first'],
    ]));

  const rows = [
    ...a.run_as.map((r) => listRow({ media: 'user', title: h('span', r), cls: 'apps-can' })),
    ...a.risks.map((r) => listRow({ media: h('span.apps-risk-ico', icon('triangle-alert')), title: h('span', r), cls: 'apps-can apps-risk' })),
  ];
  for (const r of rows) r.querySelector('.list-title').classList.add('wrap');
  const can = card({ title: 'What it can do', sub: 'Access it asks for on your NAS', cls: 'apps-can-card' },
    rows.length ? list(rows) : h('p.apps-quiet', `${a.title} runs as a normal app, with no extra access to your NAS.`));

  const gate = ready ? install : canInstall ? null : card({ title: `Install ${a.title}` },
    notice('warn', ['Apps need a storage pool to live on. ', link('/setup', 'Make a storage pool'), ' first, then come back to install ', a.title, '.']));

  const similar = data.similar.length ? h('section.apps-block', sectionHead('Similar apps'),
    h('ul.apps-tiles', data.similar.map((x) => h('li', tile(x))))) : null;

  mount(el, h('div.apps-page', head,
    a.warning ? notice('warn', a.warning) : null,
    got ? notice('info', [`${a.title} is already installed. Installing it again adds a second copy with its own name and folders. `,
      link(`/apps/installed/${enc(got.name)}`, `Go to ${got.title}`)]) : null,
    h('div.grid.stretch.apps-grid', about, can, gate ? h('div.span-2', gate) : null),
    similar));
  if (install && !install.hidden) requestAnimationFrame(() => showSettings());
}

function installForm(data) {
  const a = data.app;
  const f = data.form;
  const pool = data.docker.pool;
  const defaults = defaultsOf(f);

  const nameInput = h('input', { name: 'app_name', value: data.suggested_name, required: true, maxlength: 40,
    pattern: '[a-z]([\\-a-z0-9]*[a-z0-9])?', autocomplete: 'off', spellcheck: 'false' });
  const folderHints = [];
  const updateHints = () => { for (const fn of folderHints) fn(nameInput.value.trim() || 'app'); };
  nameInput.addEventListener('input', updateHints);

  // Storage: one group of choices per place the app keeps files.
  const folders = data.shared_folders;
  const slots = f.storage.map((s) => storageSlot(s, pool, folders, folderHints));
  const extras = f.extra_storage && folders.length ? extraFolders(a, folders, data.plan) : null;

  const main = f.main.map(fieldInput);
  const advanced = f.advanced.length ? h('details.apps-advanced',
    h('summary', 'Show advanced settings'),
    f.advanced.map((g) => h('fieldset.apps-plain.apps-adv-group', h('legend', g.title), h('div.apps-fields', g.fields.map(fieldInput))))) : null;

  const status = h('div.card-body.apps-status', { role: 'status' });
  const btn = h('button.primary', { type: 'submit' }, `Install ${a.title}`);

  // A section of the form: its title and one line on the left, its fields on the right.
  const part = (title, hint, ...body) => h('div.card-body.apps-form-sec',
    h('div.apps-form-sec-head', h('h3', title), hint ? h('p', hint) : null),
    h('div.apps-form-sec-body', body));

  const formEl = card({
    tag: 'form', id: 'apps-install', cls: 'apps-form',
    title: `Install ${a.title}`,
    sub: `It installs on the ${pool} pool. Every setting already has a sensible value: change only what you need.`,
    foot: [h('span.grow', 'You can stop or remove it at any time.'), btn],
  },
  part('App name', 'How the app shows up on your NAS.',
    field('Name', nameInput, 'Lowercase letters, numbers and hyphens.')),
  main.length ? part('Settings', (data.ask || []).length ? 'The answers this app needs. OpenHex filled in the rest.'
    : 'OpenHex filled these in for you.', h('div.apps-fields', main)) : null,
  slots.length ? part('Where it keeps its files', `OpenHex makes a folder for each of these on ${pool}, unless you pick one of your shared folders.`, slots) : null,
  extras ? part('Your shared folders', `Tick the folders ${a.title} may use, like your Movies or Photos.`, extras.node) : null,
  advanced ? part('Advanced', 'Change these only if you know you need to.', advanced) : null,
  status);
  formEl.setAttribute('aria-label', `Install ${a.title}`);
  formEl.addEventListener('submit', async (e) => {
    e.preventDefault();
    btn.disabled = true;
    mount(status);
    const appName = nameInput.value.trim();
    try {
      const body = { catalog_app: a.name, train: a.train, app_name: appName, values: readValues(formEl),
        storage: readStorage(formEl), extra_storage: extras ? extras.read() : [] };
      const reply = await post('/api/apps/install', body);
      try {
        await followJob(reply, `Installing ${a.title}…`);
      } catch (err) {
        mount(status, notice('warn', [h('strong', 'The install did not finish. '), err.message,
          reply.folders && reply.folders.some((x) => x.new) ? ' The folders it made were kept, so trying again uses them.' : '']));
        return;
      }
      installed(a, reply);
    } catch (err) {
      toast(err.message, 'error');
      mount(status, notice('warn', err.message));
    } finally { btn.disabled = false; }
  });
  formEl.addEventListener('input', () => applyShowIf(formEl, defaults));
  formEl.addEventListener('change', () => applyShowIf(formEl, defaults));
  applyShowIf(formEl, defaults);
  updateHints();
  return formEl;
}

function storageSlot(s, pool, folders, hints) {
  const group = `slot-${s.key}-${Math.random().toString(36).slice(2, 7)}`;
  const newHint = h('code');
  hints.push((name) => { newHint.textContent = `${pool}/${name}/${s.key}`; });
  const pick = h('select', { 'aria-label': `Shared folder for ${s.label}`, disabled: s.default_mode !== 'existing' },
    folders.map((x) => h('option', { value: x.path }, x.name)));
  const radio = (mode, checked, ...label) => h('label.check.apps-radio',
    h('input', { type: 'radio', name: group, value: mode, checked, dataset: { slot: s.path },
      onchange: () => { pick.disabled = mode !== 'existing'; } }),
    h('span', ...label));
  const rec = (mode) => (s.default_mode === mode ? h('span.apps-rec', 'Recommended') : null);
  const row = h('fieldset.apps-plain.apps-slot', { dataset: { slot: s.path } },
    h('legend', s.label),
    s.help ? h('p.hint', s.help) : null,
    radio('new', s.default_mode === 'new', 'A new folder ', newHint, rec('new')),
    folders.length ? h('div.apps-slot-existing', radio('existing', false, 'One of my shared folders'), pick) : null,
    s.default_mode === 'keep' ? radio('keep', true, s.keep_label, rec('keep')) : null);
  row._pick = pick;
  return withShowIf(row, s.show_if);
}

function readStorage(formEl) {
  const out = {};
  for (const row of formEl.querySelectorAll('.apps-slot')) {
    if (row.hidden) continue;
    const r = row.querySelector('input[type=radio]:checked');
    if (!r) continue;
    out[row.dataset.slot] = { mode: r.value, path: r.value === 'existing' ? row._pick.value : '' };
  }
  return out;
}

// The shared folders an app may see; for media apps the likely ones
// (Movies, Music...) start ticked, as in the install sheet.
function extraFolders(a, folders, plan) {
  const likely = new Set(((plan && plan.media && plan.shared) || []).filter((x) => x.selected).map((x) => x.path));
  const ro0 = !plan || plan.read_only !== false;
  const rows = folders.map((x) => {
    const use = h('input', { type: 'checkbox', checked: likely.has(x.path), 'aria-label': `Give ${a.title} ${x.name}` });
    const ro = h('input', { type: 'checkbox', checked: ro0, 'aria-label': 'Read only' });
    const mp = h('input', { type: 'text', value: `/media/${x.leaf}`, 'aria-label': `Where ${x.leaf} appears inside the app`, spellcheck: 'false' });
    const more = h('div.apps-extra-more', { hidden: !likely.has(x.path) },
      h('label.check', ro, h('span', 'Read only (the app can look but not change or delete anything)')),
      field('Shows up inside the app as', mp));
    use.addEventListener('change', () => { more.hidden = !use.checked; });
    return { x, use, ro, mp, node: h('li', h('label.check.apps-extra-row', use,
      h('span.apps-extra-text', h('strong', x.leaf), h('span.apps-mono', x.path))), more) };
  });
  return {
    node: h('ul.apps-extra', rows.map((r) => r.node)),
    read: () => rows.filter((r) => r.use.checked).map((r) => ({ path: r.x.path, mount_path: r.mp.value.trim(), read_only: r.ro.checked })),
  };
}

// After a successful install: show generated passwords once, then go to the app.
function installed(a, reply) {
  const name = reply.app_name;
  const done = () => go(`/apps/installed/${enc(name)}`);
  if (!reply.secrets || !reply.secrets.length) {
    toast(`${a.title} is installed.`);
    return done();
  }
  modal({ title: `${a.title} is installed`, closable: false, body: [
    h('p', 'Sign in with these. ', h('strong', 'Save them in your password manager now: they are not shown again.')),
    signInRows(reply.secrets),
  ], actions: [{ label: 'I saved them', primary: true, onclick: done }] });
}

// The sign-in details OpenHex made: label, value and a copy button.
function signInRows(secrets) {
  return h('dl.apps-signin', secrets.map((s) => {
    const label = s.kind === 'user' ? 'User name' : sentence(s.label.replace(/^.*: /, ''));
    const value = h('code.apps-signin-value', s.value);
    const copy = iconButton('copy', `Copy ${label.toLowerCase()}`, async () => {
      try { await navigator.clipboard.writeText(s.value); toast(`${label} copied.`); } catch {
        const r = document.createRange(); r.selectNodeContents(value);
        const sel = getSelection(); sel.removeAllRanges(); sel.addRange(r);
        toast('Press Ctrl+C to copy it.');
      }
    });
    return h('div.apps-signin-row', h('dt', label), h('dd', value, copy));
  }));
}

// ---- the install sheet ----

let sheetSeq = 0;

// openInstallSheet(name, train, { data, onSettings }): one tap to install.
// The sheet shows the logo and what will happen in a few lines, asks only
// what OpenHex cannot fill in (the `ask` list), installs with the Tasks tray
// following the job, and ends with "Open <app>" and any sign-in details.
// "Change settings" leads to the full form (onSettings on the app's page,
// else the app's page with the form open).
export async function openInstallSheet(name, train, { data = null, onSettings = null } = {}) {
  const id = `apps-sheet-${++sheetSeq}`;
  const dlg = h('dialog.modal.apps-sheet', { 'aria-labelledby': id });
  const close = () => { if (dlg.open) dlg.close(); dlg.remove(); };
  dlg.addEventListener('close', () => dlg.remove());
  mount(dlg, h('div.apps-sheet-head', h('span.apps-sheet-logo', avatar(name, name, 'lg')),
    h('div.apps-sheet-title', h('h2', { id }, 'Install'), h('p', 'Getting ready…')), iconButton('x', 'Close', close)),
  h('div.apps-sheet-body', h('div.loading', h('span.spinner'), 'Loading…')));
  document.body.append(dlg);
  dlg.showModal();
  if (!data) {
    try {
      data = await get(`/api/apps/catalog/${enc(name)}${train && train !== 'stable' && train !== 'community' ? `?train=${enc(train)}` : ''}`);
    } catch (err) {
      mount(dlg.querySelector('.apps-sheet-body'), notice('bad', err.message));
      return { close };
    }
  }
  sheet(dlg, id, data, close, onSettings);
  return { close };
}

function sheet(dlg, id, data, close, onSettings) {
  const a = data.app;
  const plan = data.plan || { shared: [], filled: [], lines: [] };
  const ask = data.ask || [];
  const appName = data.suggested_name || a.name;

  const titleEl = h('h2', { id }, `Install ${a.title}`);
  const subEl = h('p', a.description);
  const head = h('div.apps-sheet-head', h('span.apps-sheet-logo', avatar(a.name, a.title, 'lg')),
    h('div.apps-sheet-title', titleEl, subEl), iconButton('x', 'Close', close));
  const body = h('div.apps-sheet-body');
  const foot = h('div.actions.apps-sheet-foot');
  const form = h('form.apps-sheet-form', { novalidate: true }, body, foot);
  mount(dlg, head, form);

  const settings = () => {
    close();
    if (onSettings) return onSettings();
    const href = catalogHref(a.name, a.train);
    return go(href + (href.includes('?') ? '&' : '?') + 'settings=1');
  };

  // ---- ready: the plan, the few questions ----
  const pools = plan.pools || [];
  let poolSel = null;
  const noPool = plan.needs_pool && !plan.pool && !pools.length;
  const rows = [];
  if (plan.pool) {
    rows.push(['hard-drive', [plan.folder
      ? ['Installs on the ', h('strong', plan.pool), ' pool, in ', h('span.apps-mono', plan.folder)]
      : ['Installs on the ', h('strong', plan.pool), ' pool'],
    plan.needs_pool ? h('small.apps-plan-sub', `This is your first app, so OpenHex sets up apps on ${plan.pool} too.`) : null]]);
  } else if (pools.length) {
    poolSel = h('select', { 'aria-label': 'Pool for apps' }, pools.map((p) => h('option', { value: p }, p)));
    rows.push(['hard-drive', h('span.apps-plan-pick', 'Installs on the pool ', poolSel)]);
  }
  if (plan.address) rows.push(['globe', ['Opens at ', h('span.apps-mono', plan.address)]]);
  if ((plan.filled || []).length) rows.push(['check', `OpenHex fills in ${joinWords(plan.filled)}.`]);
  const planList = rows.length ? h('ul.apps-plan', rows.map(([ic, text]) => h('li', icon(ic), h('span', text)))) : null;

  // Media apps: the person's shared folders, likely ones ticked and first.
  const shared = plan.media ? [...(plan.shared || [])].sort((x, y) => (y.selected ? 1 : 0) - (x.selected ? 1 : 0)) : [];
  const folderBoxes = shared.map((f) => ({ f, box: h('input', { type: 'checkbox', checked: f.selected, 'aria-label': `Let ${a.title} see ${f.leaf}` }) }));
  const FEW = 6;
  const folderRows = folderBoxes.map(({ f, box }, i) => h('li', { hidden: i >= FEW }, h('label.check', box,
    h('span.apps-sheet-folder', h('span', f.leaf), h('span.apps-mono', f.path)))));
  const more = folderBoxes.length > FEW ? h('button.link.apps-sheet-more', { type: 'button', onclick: () => {
    for (const r of folderRows) r.hidden = false;
    more.remove();
  } }, `Show ${folderBoxes.length - FEW} more folders`) : null;
  const folders = folderBoxes.length ? h('fieldset.apps-plain.apps-sheet-sec',
    h('legend', 'Shared folders it can see'),
    h('p.apps-sheet-hint', plan.read_only ? `${a.title} can look at them but not change or delete anything.` : `${a.title} can add and change files in them.`),
    h('ul.apps-sheet-folders', folderRows), more) : null;

  // What only the person can answer.
  const askBox = ask.length ? h('fieldset.apps-plain.apps-sheet-sec.apps-sheet-ask',
    h('legend', ask.length === 1 ? 'One thing to fill in' : `${ask.length} things to fill in`),
    ask.map((q) => fieldInput({ ...q, label: sentence(q.label), default: null, required: true }))) : null;
  if (askBox) {
    // A placeholder keeps an empty box from looking wrong before Install is pressed.
    for (const input of askBox.querySelectorAll('input[data-path]')) {
      const q = ask.find((x) => x.path === input.dataset.path) || {};
      if (/email/i.test(q.label || '')) { input.type = 'email'; input.placeholder = 'name@example.com'; }
      else if (/ur[il]$|endpoint|server$/i.test(q.path || '')) input.placeholder = 'https://';
      else if (input.type === 'password') input.placeholder = 'Paste it here';
      else if (!input.placeholder) input.placeholder = ' ';
    }
  }
  const askDefaults = {};
  const status = h('div.apps-sheet-status', { role: 'status' });

  const changeBtn = h('button.ghost', { type: 'button', onclick: settings }, 'Change settings');
  const installBtn = h('button.primary', { type: 'submit', disabled: noPool }, 'Install');
  const ready = () => {
    mount(body,
      a.warning ? notice('warn', a.warning) : null,
      a.installed ? notice('info', `${a.title} is already installed. This adds a second copy called ${appName}.`) : null,
      noPool ? notice('warn', ['Apps need a storage pool to live on. ', link('/setup', 'Make a storage pool'), ' first.']) : null,
      planList, folders, askBox, status);
    mount(foot, changeBtn, h('span.grow'), installBtn);
    if (askBox) applyShowIf(askBox, askDefaults);
  };
  ready();
  if (askBox) {
    askBox.addEventListener('input', () => applyShowIf(askBox, askDefaults));
    askBox.addEventListener('change', () => applyShowIf(askBox, askDefaults));
  }

  // ---- installing ----
  form.addEventListener('submit', async (e) => {
    e.preventDefault();
    if (askBox) {
      for (const input of askBox.querySelectorAll('input, select, textarea')) {
        if (!input.closest('[hidden]') && !input.checkValidity()) { input.reportValidity(); input.focus(); return; }
      }
    }
    const values = askBox ? readValues(askBox) : {};
    for (const w of askBox ? askBox.querySelectorAll('[data-show-if][hidden] [data-path]') : []) delete values[w.dataset.path];
    const extra = folderBoxes.filter(({ box }) => box.checked)
      .map(({ f }) => ({ path: f.path, mount_path: f.mount_path, read_only: !!plan.read_only }));
    installBtn.disabled = true;
    changeBtn.disabled = true;
    const bar = h('progress', { max: 100, value: 0, 'aria-label': `Installing ${a.title}` });
    const pct = h('span.apps-sheet-pct', '');
    const note = h('p.apps-sheet-note', 'Starting…');
    const working = (what) => {
      titleEl.textContent = `Installing ${a.title}`;
      subEl.textContent = 'You can close this. It keeps going in Tasks.';
      mount(body, h('div.apps-sheet-working', h('div.apps-sheet-progress-top', h('strong', what), pct), bar, note));
      mount(foot, h('span.grow'), h('button', { type: 'button', onclick: close }, 'Hide'));
    };
    try {
      if (plan.needs_pool) {
        const pool = plan.pool || (poolSel && poolSel.value);
        working(`Setting up apps on ${pool}`);
        await followJob(await post('/api/apps/pool', { pool }), `Setting up apps on ${pool}…`);
      }
      working('Downloading and starting it');
      const reply = await post('/api/apps/install', { catalog_app: a.name, train: a.train, app_name: appName,
        values, extra_storage: extra });
      let done = false;
      const watch = (async () => {
        while (!done && dlg.isConnected) {
          try {
            const st = await get(`/api/jobs/${reply.job}`);
            const p = Math.max(0, Math.min(100, Math.round(st.percent || 0)));
            bar.value = p;
            pct.textContent = p ? num(p / 100, { style: 'percent' }) : '';
            if (st.description) note.textContent = st.description;
            if (st.done) return;
          } catch { /* the tray reports failures */ }
          await new Promise((r) => setTimeout(r, 600));
        }
      })();
      try { await followJob(reply, `Installing ${a.title}…`); } finally { done = true; }
      await watch;
      finished(reply);
    } catch (err) {
      titleEl.textContent = `Install ${a.title}`;
      subEl.textContent = a.description;
      ready();
      mount(status, notice('bad', [h('strong', 'It did not install. '), err.message]));
      installBtn.textContent = 'Try again';
      installBtn.disabled = false;
      changeBtn.disabled = false;
    }
  });

  // ---- done ----
  const finished = (reply) => {
    const where = reply.address || plan.address;
    titleEl.textContent = `${a.title} is installed`;
    subEl.textContent = 'It is starting up. This takes a minute.';
    const secrets = reply.secrets || [];
    mount(body,
      h('div.apps-sheet-done', h('span.apps-sheet-done-ico', icon('circle-check')),
        h('div', h('strong', where ? ['Opens at ', h('span.apps-mono', where)] : `${a.title} runs on your NAS.`),
          h('p', 'You can find it any time under Apps.'))),
      secrets.length ? h('div.apps-sheet-sec',
        h('h3', 'Sign in with'),
        h('p.apps-sheet-hint', 'OpenHex made these for you. Save them in your password manager now: they are not shown again.'),
        signInRows(secrets)) : null);
    const details = h('button', { type: 'button', onclick: () => { close(); go(`/apps/installed/${enc(reply.app_name)}`); } }, 'See app details');
    mount(foot, h('span.grow'), details,
      where ? h('a.button.primary', { href: where, target: '_blank', rel: 'noopener noreferrer' }, `Open ${a.title}`) : null);
    if (!where) details.classList.add('primary');
    toast(`${a.title} is installed.`);
  };
}

// joinWords(['a', 'b', 'c']) -> "a, b and c".
function joinWords(w) {
  if (w.length < 2) return w.join('');
  return `${w.slice(0, -1).join(', ')} and ${w[w.length - 1]}`;
}
