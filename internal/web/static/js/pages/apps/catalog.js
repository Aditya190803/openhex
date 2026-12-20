// /apps/catalog: browse and search the TrueNAS app catalog.
// /apps/catalog/<name>: one app, what it does, and its install form.
import { h, mount, get, post, followJob, toast, action, empty, link, go, modal, field, pageHead } from '../../ui.js';
import { enc, avatar, outLink, catLabel, section } from './common.js';
import { fieldInput, readValues, applyShowIf, defaultsOf, withShowIf } from './form.js';

const PAGE = 60;
const POPULAR = 8;

export async function renderCatalog(el, ctx) {
  const data = await get('/api/apps/catalog');
  const refresh = () => renderCatalog(el, ctx);
  const head = pageHead({
    title: 'App catalog', back: { href: '/apps', label: 'Apps' }, help: 'apps',
    text: `${data.apps.length} apps from the TrueNAS catalog. Pick one to see what it does and install it.`,
    actions: [
      link('/apps/custom', h('span.button', 'Custom app')),
      h('button', { type: 'button', onclick: action(async () => {
        await followJob(await post('/api/apps/catalog/refresh'), 'Checking for new apps…');
        toast('The catalog is up to date.');
        refresh();
      }) }, 'Check for new apps')],
  });

  const notice = data.needs_pool ? h('div.notice.warn', h('p', 'Apps are not set up yet. You can look around, but choose a pool on the ',
    link('/apps', 'Apps page'), ' before installing.')) : null;
  if (!data.apps.length) {
    return mount(el, h('div.apps-page', head, notice, empty('The catalog is empty',
      'TrueNAS has not loaded its app catalog yet. Choose a pool for apps, then check for new apps.')));
  }

  const search = h('input', { type: 'search', placeholder: 'Search, like "photos" or "media server"', 'aria-label': 'Search apps' });
  const counts = {};
  for (const a of data.apps) for (const c of a.categories) counts[c] = (counts[c] || 0) + 1;
  const cats = [...data.categories].sort((x, y) => catLabel(x).localeCompare(catLabel(y)));
  const catSel = h('select', { 'aria-label': 'Category' },
    h('option', { value: '' }, 'All categories'),
    cats.map((c) => h('option', { value: c }, `${catLabel(c)} (${counts[c] || 0})`)));
  const results = h('div.apps-results', { 'aria-live': 'polite' });
  let shown = PAGE;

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
        parts.push(h('section.apps-sec', h('h2', 'Popular'),
          h('div.card.apps-rows-card', h('ul.apps-rows', popular.map(row)))));
      }
    }
    const title = q || c ? `${match.length} ${match.length === 1 ? 'app matches' : 'apps match'}` : 'All apps';
    if (!match.length) {
      parts.push(h('section.apps-sec', h('h2', title), empty('No apps match', 'Try another word, or pick All categories.',
        h('button', { type: 'button', onclick: () => { search.value = ''; catSel.value = ''; shown = PAGE; draw(); } }, 'Clear search'))));
    } else {
      const left = match.length - shown;
      parts.push(h('section.apps-sec', h('h2', title),
        h('div.card.apps-rows-card', h('ul.apps-rows', match.slice(0, shown).map(row)),
          left > 0 ? h('div.apps-more', h('button', { type: 'button', onclick: () => { shown += PAGE * 2; draw(); } },
            `Show ${Math.min(left, PAGE * 2)} more`), h('span.muted', `${left} not shown`)) : null)));
    }
    mount(results, parts);
  };
  search.addEventListener('input', () => { shown = PAGE; draw(); });
  catSel.addEventListener('change', () => { shown = PAGE; draw(); });
  mount(el, h('div.apps-page', head, notice,
    h('div.apps-filter', search, catSel),
    results));
  draw();
}

const catalogHref = (a) => `/apps/catalog/${enc(a.name)}${a.train !== 'stable' && a.train !== 'community' ? `?train=${enc(a.train)}` : ''}`;

// One catalog app as a row: icon, name, one line on what it does, category.
function row(a) {
  const c = a.categories[0];
  return h('li', link(catalogHref(a), h('span.apps-row',
    avatar(a.name, a.title, 'sm'),
    h('span.apps-row-text',
      h('span.apps-row-name', a.title),
      h('span.apps-row-desc', a.description)),
    h('span.apps-row-side', a.installed ? 'Installed' : c ? catLabel(c) : ''))));
}

// ---- one app ----

export async function renderCatalogApp(el, ctx, name) {
  const train = new URLSearchParams(location.search).get('train');
  const data = await get(`/api/apps/catalog/${enc(name)}${train ? `?train=${enc(train)}` : ''}`);
  const a = data.app;
  const ready = data.docker && data.docker.pool;

  const head = pageHead({
    title: a.title, media: avatar(a.name, a.title, 'lg'), back: { href: '/apps/catalog', label: 'App catalog' }, help: 'apps',
    text: a.description,
    actions: [a.home ? outLink(a.home, 'Project website', '.button') : null],
  });

  const facts = h('dl.kv.apps-kv',
    a.version ? [h('dt', 'Version'), h('dd', a.version)] : null,
    a.categories.length ? [h('dt', a.categories.length > 1 ? 'Categories' : 'Category'), h('dd', a.categories.map(catLabel).join(', '))] : null,
    h('dt', 'Comes from'), h('dd', a.train === 'community' ? 'The community collection' : 'The TrueNAS collection'),
    a.home ? [h('dt', 'Website'), h('dd', outLink(a.home, a.home.replace(/^https?:\/\//, '').replace(/\/$/, '')))] : null);

  const can = a.run_as.length || a.risks.length ? [
    h('h3.apps-sub', 'What it can do on your NAS'),
    h('ul.apps-plain-list',
      a.run_as.map((r) => h('li', r)),
      a.risks.map((r) => h('li.apps-risk', r)))] : null;

  const readme = a.readme ? h('details.apps-readme', h('summary', `More about ${a.title}`),
    h('div.apps-readme-body', a.readme.split('\n\n').slice(0, 12).map((p) => h('p', p)))) : null;

  const install = ready ? installForm(data)
    : h('div.notice.warn', h('p', 'Apps are not set up yet. ', link('/apps', 'Choose a pool for apps'), ' first, then come back to install ', a.title, '.'));

  const similar = data.similar.length ? section('Similar apps',
    h('div.card.apps-rows-card', h('ul.apps-rows', data.similar.map(row)))) : null;

  mount(el, h('div.apps-page', head,
    a.warning ? h('div.notice.warn', h('p', a.warning)) : null,
    a.installed ? h('div.notice', h('p', `${a.title} is already installed. Installing it again adds a second copy with its own name and folders.`)) : null,
    section('About', h('div.card', facts, can, readme)),
    section(`Install ${a.title}`, install),
    similar));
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
  const extras = f.extra_storage && folders.length ? extraFolders(a, folders) : null;

  const main = f.main.map(fieldInput);
  const advanced = f.advanced.length ? h('details.apps-advanced',
    h('summary', 'Advanced settings'),
    h('p.hint', 'Every setting already has a sensible value. Change these only if you know you need to.'),
    f.advanced.map((g) => h('fieldset.apps-plain.apps-adv-group', h('legend', g.title), h('div.apps-fields', g.fields.map(fieldInput))))) : null;

  const status = h('div', { role: 'status' });
  const btn = h('button.primary', { type: 'submit' }, `Install ${a.title}`);
  const formEl = h('form.card.apps-form', { onsubmit: async (e) => {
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
        mount(status, h('div.notice.warn', h('p', h('strong', 'The install did not finish. '), err.message,
          reply.folders && reply.folders.some((x) => x.new) ? ' The folders it made were kept, so trying again uses them.' : '')));
        return;
      }
      installed(a, reply);
    } catch (err) {
      toast(err.message, 'error');
      mount(status, h('div.notice.warn', h('p', err.message)));
    } finally { btn.disabled = false; }
  } },
  h('p.apps-form-intro', f.main.length
    ? `It installs on the ${pool} pool. Every answer below already has a sensible value.`
    : `It installs on the ${pool} pool. ${a.title} needs no answers: OpenHex picks sensible settings and makes its folders.`),
  h('div.apps-form-part',
    field('App name', nameInput, 'Lowercase letters, numbers and hyphens. It is how the app shows up on your NAS.'),
    main.length ? h('div.apps-fields', main) : null),
  slots.length ? h('div.apps-form-part',
    h('h3', 'Where it keeps its files'),
    h('p.hint', `OpenHex makes a folder for each of these on ${pool}, unless you pick one of your shared folders.`), slots) : null,
  extras ? extras.node : null,
  advanced ? h('div.apps-form-part', advanced) : null,
  status,
  h('div.apps-form-foot', btn, h('span.hint', 'You can stop or remove it at any time.')));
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
  const rec = (mode) => (s.default_mode === mode ? h('span.muted', ' (recommended)') : null);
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

function extraFolders(a, folders) {
  const rows = folders.map((x) => {
    const use = h('input', { type: 'checkbox', 'aria-label': `Give ${a.title} ${x.name}` });
    const ro = h('input', { type: 'checkbox', checked: true, 'aria-label': 'Read only' });
    const mp = h('input', { type: 'text', value: `/media/${x.leaf}`, 'aria-label': `Where ${x.leaf} appears inside the app`, spellcheck: 'false' });
    const more = h('div.apps-extra-more', { hidden: true },
      h('label.check', ro, h('span', 'Read only (the app can look but not change or delete anything)')),
      field('Shows up inside the app as', mp));
    use.addEventListener('change', () => { more.hidden = !use.checked; });
    return { x, use, ro, mp, node: h('li', h('label.check.apps-extra-row', use,
      h('span.apps-li-text', h('strong', x.leaf), h('code', x.path))), more) };
  });
  return {
    node: h('div.apps-form-part',
      h('h3', 'Your shared folders'),
      h('p.hint', `Tick the folders ${a.title} may use, like your Movies or Photos. Inside the app, look for them under the path shown.`),
      h('ul.list.apps-extra', rows.map((r) => r.node))),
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
  const rows = reply.secrets.map((s) => {
    const v = h('input.apps-secret', { type: 'text', readonly: true, value: s.value, 'aria-label': s.label, spellcheck: 'false' });
    v.addEventListener('focus', () => v.select());
    return field(s.label, v);
  });
  modal({ title: `${a.title} is installed`, closable: false, body: [
    h('p', 'OpenHex made these passwords for it. ', h('strong', 'Save them now in your password manager: they are not shown again.')),
    rows,
  ], actions: [{ label: 'I saved them', primary: true, onclick: done }] });
}
