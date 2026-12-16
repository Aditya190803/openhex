// /apps/catalog: browse and search the TrueNAS app catalog.
// /apps/catalog/<name>: one app, with a short install form.
import { h, mount, get, post, followJob, toast, action, empty, link, go, modal, field } from '../../ui.js';
import { enc, avatar, outLink } from './common.js';
import { fieldInput, readValues, applyShowIf, defaultsOf, withShowIf } from './form.js';

const PAGE = 48;

export async function renderCatalog(el, ctx) {
  const data = await get('/api/apps/catalog');
  const refresh = () => renderCatalog(el, ctx);
  const head = h('div.page-head',
    h('div', link('/apps', '← Apps'), h('h1', 'App catalog'),
      h('p.muted', `${data.apps.length} apps from the TrueNAS catalog. Pick one to see what it does and install it.`)),
    h('div.actions',
      h('button', { type: 'button', onclick: action(async () => {
        await followJob(await post('/api/apps/catalog/refresh'), 'Checking for new apps…');
        toast('The catalog is up to date.');
        refresh();
      }) }, 'Check for new apps'),
      link('/apps/custom', h('span.button', 'Custom app'))));

  const notice = data.needs_pool ? h('div.notice.warn', 'Apps are not set up yet. You can look around, but choose a pool on the ',
    link('/apps', 'Apps page'), ' before installing.') : null;
  if (!data.apps.length) {
    return mount(el, head, notice, empty('The catalog is empty', 'TrueNAS has not loaded its app catalog yet. Choose a pool for apps, then check for new apps.'));
  }

  const search = h('input', { type: 'search', placeholder: 'Search apps, like "photos" or "media server"', 'aria-label': 'Search apps' });
  const cat = h('select', { 'aria-label': 'Category' },
    h('option', { value: '' }, 'All categories'),
    data.categories.map((c) => h('option', { value: c }, catLabel(c))));
  const results = h('div');
  let shown = PAGE;

  const draw = () => {
    const q = search.value.trim().toLowerCase();
    const c = cat.value;
    const match = data.apps.filter((a) => (!c || a.categories.includes(c)) && (!q ||
      a.title.toLowerCase().includes(q) || a.name.includes(q) || a.description.toLowerCase().includes(q) ||
      a.tags.some((t) => t.includes(q)) || a.categories.some((t) => t.includes(q))));
    const parts = [];
    if (!q && !c) {
      const popular = data.apps.filter((a) => a.popular);
      if (popular.length) parts.push(h('h2', 'Popular'), h('div.apps-tiles', popular.map(tile)), h('h2', 'All apps'));
    }
    if (!match.length) parts.push(empty('No apps match', 'Try another word, or clear the category.'));
    parts.push(h('div.apps-tiles', match.slice(0, shown).map(tile)));
    if (match.length > shown) {
      parts.push(h('div.actions.apps-more', h('button', { type: 'button', onclick: () => { shown += PAGE * 2; draw(); } },
        `Show more (${match.length - shown} left)`)));
    }
    mount(results, parts);
  };
  search.addEventListener('input', () => { shown = PAGE; draw(); });
  cat.addEventListener('change', () => { shown = PAGE; draw(); });
  mount(el, head, notice, h('div.apps-filter', search, cat), results);
  draw();
}

function catLabel(c) {
  return c.split('-').map((w) => w[0].toUpperCase() + w.slice(1)).join(' ');
}

function tile(a) {
  return link(`/apps/catalog/${enc(a.name)}${a.train !== 'stable' && a.train !== 'community' ? `?train=${enc(a.train)}` : ''}`,
    h('span.apps-tile',
      avatar(a.title),
      h('span.apps-tile-text',
        h('strong', a.title),
        h('span.apps-desc', a.description),
        h('span.row', a.installed ? h('span.pill.ok', 'Installed') : null, a.version ? h('span.hint', `Version ${a.version}`) : null))));
}

// ---- one app ----

export async function renderCatalogApp(el, ctx, name) {
  const train = new URLSearchParams(location.search).get('train');
  const data = await get(`/api/apps/catalog/${enc(name)}${train ? `?train=${enc(train)}` : ''}`);
  const a = data.app;
  const head = h('div.page-head',
    h('div', link('/apps/catalog', '← App catalog'),
      h('div.row.apps-detail-title', avatar(a.title, 'big'),
        h('div', h('h1', a.title), h('p.muted', a.description)))),
    h('div.actions', a.home ? outLink(a.home, 'Project website') : null));

  const facts = h('div.row.apps-facts',
    a.version ? h('span.pill', `Version ${a.version}`) : null,
    a.categories.map((c) => h('span.pill', catLabel(c))),
    a.installed ? h('span.pill.ok', 'Already installed') : null,
    h('span.hint', a.train === 'community' ? 'From the community collection' : 'From the TrueNAS collection'));

  const about = a.readme ? h('details.card.apps-section', h('summary', h('strong', `About ${a.title}`)),
    a.readme.split('\n\n').slice(0, 12).map((p) => h('p', p)),
    a.run_as.length || a.risks.length ? h('div',
      h('h3', 'What it can do on your NAS'),
      h('ul', a.run_as.map((r) => h('li', r)), a.risks.map((r) => h('li', r)))) : null) : null;

  const similar = data.similar.length ? h('section.apps-section',
    h('h2', 'Similar apps'), h('div.apps-tiles.small', data.similar.map(tile))) : null;

  const ready = data.docker && data.docker.pool;
  const form = ready ? installForm(data)
    : h('div.notice.warn', 'Apps are not set up yet. ', link('/apps', 'Choose a pool for apps'), ' first, then come back to install ', a.title, '.');

  mount(el, head, facts, a.warning ? h('div.notice.warn', a.warning) : null, form, about, similar);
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

  // Storage: one row of choices per place the app keeps files.
  const folders = data.shared_folders;
  const slots = f.storage.map((s) => storageSlot(s, pool, folders, folderHints));
  const extras = f.extra_storage && folders.length ? extraFolders(a, folders) : null;

  const main = f.main.map(fieldInput);
  const advanced = f.advanced.length ? h('details.apps-advanced',
    h('summary', 'Advanced settings'),
    h('p.hint', 'Every setting already has a sensible value. Change these only if you know you need to.'),
    f.advanced.map((g) => h('fieldset.apps-group', h('legend', g.title), g.fields.map(fieldInput)))) : null;

  const status = h('div', { role: 'status' });
  const btn = h('button.primary', { type: 'submit' }, `Install ${a.title}`);
  const formEl = h('form.card.apps-install', { onsubmit: async (e) => {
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
        mount(status, h('div.notice.warn', h('strong', 'The install did not finish. '), err.message,
          reply.folders && reply.folders.some((x) => x.new) ? ' The folders it made were kept, so trying again uses them.' : ''));
        return;
      }
      installed(a, reply);
    } catch (err) {
      toast(err.message, 'error');
      mount(status, h('div.notice.warn', err.message));
    } finally { btn.disabled = false; }
  } },
  h('h2', `Install ${a.title}`),
  f.main.length ? null : h('p.muted', `${a.title} needs no answers. OpenHex picks sensible settings and makes its folders.`),
  field('App name', nameInput, 'Lowercase letters, numbers and hyphens. It is how the app shows up on your NAS.'),
  main,
  slots.length ? h('fieldset.apps-group', h('legend', 'Where it keeps its files'),
    h('p.hint', `OpenHex makes a folder for each of these on ${pool}, unless you pick one of your shared folders.`), slots) : null,
  extras ? extras.node : null,
  advanced,
  status,
  h('div.actions', btn));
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
  const radio = (mode, checked, ...label) => h('label.check',
    h('input', { type: 'radio', name: group, value: mode, checked, dataset: { slot: s.path },
      onchange: () => { pick.disabled = mode !== 'existing'; } }),
    h('span', ...label));
  const row = h('div.apps-slot', { dataset: { slot: s.path } },
    h('strong', s.label),
    s.help ? h('small.muted.apps-help', s.help) : null,
    radio('new', s.default_mode === 'new', 'A new folder: ', newHint, s.default_mode === 'new' ? h('span.hint', ' (recommended)') : null),
    folders.length ? h('div.apps-slot-existing', radio('existing', false, 'One of my shared folders'), pick) : null,
    s.default_mode === 'keep' ? radio('keep', true, s.keep_label, h('span.hint', ' (recommended)')) : null);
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
    return { x, use, ro, mp, node: h('div.apps-extra', h('label.check', use, h('span', h('strong', x.leaf), h('span.hint', ` ${x.path}`))), more) };
  });
  return {
    node: h('fieldset.apps-group', h('legend', 'Your shared folders'),
      h('p.hint', `Tick the folders ${a.title} may use, like your Movies or Photos. Inside the app, look for them under the path shown.`),
      rows.map((r) => r.node)),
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
