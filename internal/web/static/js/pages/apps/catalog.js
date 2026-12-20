// /apps/catalog: browse and search the TrueNAS app catalog.
// /apps/catalog/<name>: one app, what it does, and its install form.
import { h, mount, get, post, followJob, toast, action, empty, link, go, modal, field, pageHead, card, notice,
  badge, list, listRow, sectionHead, kvList, icon } from '../../ui.js';
import { enc, avatar, outLink, catLabel, linkButton, catalogHref } from './common.js';
import { fieldInput, readValues, applyShowIf, defaultsOf, withShowIf } from './form.js';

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

  const warn = data.needs_pool ? notice('warn', ['Apps are not set up yet. You can look around, but choose a pool on the ',
    link('/apps', 'Apps page'), ' before installing.']) : null;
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
        h('ul.apps-tiles', match.slice(0, shown).map((a) => h('li', tile(a)))),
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
  const btn = got ? linkButton(`/apps/installed/${enc(got.name)}`, 'Open') : linkButton(hrefOf(a), 'Install');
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

// One catalog app as a compact card: 48px logo, name, two lines on what it does, category.
function tile(a) {
  const c = a.categories[0];
  const t = link(hrefOf(a),
    avatar(a.name, a.title, 'lg'),
    h('span.apps-tile-text',
      h('span.apps-tile-name', a.title),
      h('span.apps-tile-desc', a.description),
      h('span.apps-tile-meta', c ? h('span', catLabel(c)) : null, a.installed ? badge('ok', 'Installed') : null)));
  t.className = 'card apps-tile';
  return t;
}

// ---- one app ----

export async function renderCatalogApp(el, ctx, name) {
  const train = new URLSearchParams(location.search).get('train');
  const [data, mine] = await Promise.all([
    get(`/api/apps/catalog/${enc(name)}${train ? `?train=${enc(train)}` : ''}`), installedBy()]);
  const a = data.app;
  const ready = data.docker && data.docker.pool;
  const got = mine.get(a.name);

  const install = ready ? installForm(data) : null;
  const installBtn = ready
    ? h('a.button.primary', { href: '#apps-install', onclick: (e) => {
      e.preventDefault();
      install.scrollIntoView({ behavior: 'smooth', block: 'start' });
      const first = install.querySelector('input[name=app_name]');
      if (first) first.focus({ preventScroll: true });
    } }, 'Install')
    : linkButton('/apps', 'Set up apps', 'primary');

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
      ['Installs on', ready ? `The ${data.docker.pool} pool` : 'Choose a pool for apps first'],
    ]));

  const rows = [
    ...a.run_as.map((r) => listRow({ media: 'user', title: h('span', r), cls: 'apps-can' })),
    ...a.risks.map((r) => listRow({ media: h('span.apps-risk-ico', icon('triangle-alert')), title: h('span', r), cls: 'apps-can apps-risk' })),
  ];
  for (const r of rows) r.querySelector('.list-title').classList.add('wrap');
  const can = card({ title: 'What it can do', sub: 'Access it asks for on your NAS', cls: 'apps-can-card' },
    rows.length ? list(rows) : h('p.apps-quiet', `${a.title} runs as a normal app, with no extra access to your NAS.`));

  const gate = ready ? install : card({ title: `Install ${a.title}` },
    notice('warn', ['Apps are not set up yet. ', link('/apps', 'Choose a pool for apps'), ' first, then come back to install ', a.title, '.']));

  const similar = data.similar.length ? h('section.apps-block', sectionHead('Similar apps'),
    h('ul.apps-tiles', data.similar.map((x) => h('li', tile(x))))) : null;

  mount(el, h('div.apps-page', head,
    a.warning ? notice('warn', a.warning) : null,
    got ? notice('info', [`${a.title} is already installed. Installing it again adds a second copy with its own name and folders. `,
      link(`/apps/installed/${enc(got.name)}`, `Go to ${got.title}`)]) : null,
    h('div.grid.stretch.apps-grid', about, can, h('div.span-2', gate)),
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
    sub: f.main.length ? `It installs on the ${pool} pool. Every answer already has a sensible value.`
      : `It installs on the ${pool} pool. ${a.title} needs no answers: OpenHex picks sensible settings and makes its folders.`,
    foot: [h('span.grow', 'You can stop or remove it at any time.'), btn],
  },
  part('App name', 'How the app shows up on your NAS.',
    field('Name', nameInput, 'Lowercase letters, numbers and hyphens.')),
  main.length ? part('Settings', 'The few answers this app needs.', h('div.apps-fields', main)) : null,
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
