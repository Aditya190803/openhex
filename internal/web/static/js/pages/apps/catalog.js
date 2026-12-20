// /apps/catalog: browse and search the TrueNAS app catalog.
// /apps/catalog/<name>: one app, with a short install form.
import { h, mount, get, post, followJob, toast, action, empty, link, go, modal, field, icon } from '../../ui.js';
import { enc, avatar, outLink, tint, catIcon, catLabel, backLink } from './common.js';
import { fieldInput, readValues, applyShowIf, defaultsOf, withShowIf } from './form.js';

const PAGE = 48;

export async function renderCatalog(el, ctx) {
  const data = await get('/api/apps/catalog');
  const refresh = () => renderCatalog(el, ctx);
  const head = h('div.page-head',
    h('div', backLink('/apps', 'Apps'), h('h1', 'App catalog'),
      h('p.muted', `${data.apps.length} apps from the TrueNAS catalog. Pick one to see what it does and install it.`)),
    h('div.actions',
      h('button', { type: 'button', onclick: action(async () => {
        await followJob(await post('/api/apps/catalog/refresh'), 'Checking for new apps…');
        toast('The catalog is up to date.');
        refresh();
      }) }, icon('refresh-cw'), 'Check for new apps'),
      link('/apps/custom', h('span.button', icon('code'), 'Custom app'))));

  const notice = data.needs_pool ? h('div.notice.warn', h('p', 'Apps are not set up yet. You can look around, but choose a pool on the ',
    link('/apps', 'Apps page'), ' before installing.')) : null;
  if (!data.apps.length) {
    return mount(el, head, notice, empty({ icon: 'package', title: 'The catalog is empty' },
      'TrueNAS has not loaded its app catalog yet. Choose a pool for apps, then check for new apps.'));
  }

  const search = h('input', { type: 'search', placeholder: 'Search apps, like "photos" or "media server"', 'aria-label': 'Search apps' });
  let cat = '';
  const counts = {};
  for (const a of data.apps) for (const c of a.categories) counts[c] = (counts[c] || 0) + 1;
  const chip = (value, label, ic, n) => h('button.apps-chip', { type: 'button', 'aria-pressed': String(value === cat), dataset: { cat: value },
    onclick: () => { cat = value; for (const b of chips.children) b.setAttribute('aria-pressed', String(b.dataset.cat === cat)); shown = PAGE; draw(); } },
  icon(ic), h('span', label), h('span.apps-chip-n', String(n)));
  const chips = h('div.apps-chips', { role: 'group', 'aria-label': 'Category' },
    chip('', 'All', 'layout-grid', data.apps.length),
    data.categories.map((c) => chip(c, catLabel(c), catIcon(c), counts[c] || 0)));
  const results = h('div.apps-results');
  let shown = PAGE;

  const draw = () => {
    const q = search.value.trim().toLowerCase();
    const c = cat;
    const match = data.apps.filter((a) => (!c || a.categories.includes(c)) && (!q ||
      a.title.toLowerCase().includes(q) || a.name.includes(q) || a.description.toLowerCase().includes(q) ||
      a.tags.some((t) => t.includes(q)) || a.categories.some((t) => t.includes(q))));
    const parts = [];
    if (!q && !c) {
      const popular = data.apps.filter((a) => a.popular);
      if (popular.length) {
        parts.push(secHead('star', 'Popular', 'Picked by many people with a home NAS'),
          h('div.apps-featured', popular.map(featured)));
      }
      parts.push(secHead('layout-grid', 'All apps', null, match.length));
    } else {
      parts.push(secHead(c ? catIcon(c) : 'search', c ? catLabel(c) : 'Results',
        q ? `Matching "${search.value.trim()}"` : null, match.length));
    }
    if (!match.length) {
      parts.push(empty({ icon: 'search', title: 'No apps match' }, 'Try another word, or clear the category.',
        h('button', { type: 'button', onclick: () => { search.value = ''; chips.firstChild.click(); } }, icon('x'), 'Clear search')));
    }
    parts.push(h('div.apps-tiles', match.slice(0, shown).map(tile)));
    if (match.length > shown) {
      parts.push(h('div.actions.apps-more', h('button', { type: 'button', onclick: () => { shown += PAGE * 2; draw(); } },
        icon('chevron-down'), `Show more (${match.length - shown} left)`)));
    }
    mount(results, parts);
  };
  search.addEventListener('input', () => { shown = PAGE; draw(); });
  mount(el, head, notice,
    h('div.apps-filter',
      h('label.apps-search', icon('search'), search),
      chips),
    results);
  draw();
}

function secHead(ic, title, sub, n) {
  return h('div.apps-sec-head',
    h('span.apps-sec-ico', icon(ic)),
    h('h2', title),
    n !== undefined ? h('span.count-badge', String(n)) : null,
    sub ? h('span.apps-sec-sub', sub) : null);
}

const catalogHref = (a) => `/apps/catalog/${enc(a.name)}${a.train !== 'stable' && a.train !== 'community' ? `?train=${enc(a.train)}` : ''}`;

// A large card for the Popular row.
function featured(a) {
  const c = a.categories[0];
  return link(catalogHref(a), tint(h('span.apps-feat',
    h('span.apps-feat-top', avatar(a.title, 'lg', c),
      a.installed ? h('span.pill.ok', 'Installed') : h('span.apps-get', 'View')),
    h('strong.apps-feat-title', a.title),
    h('span.apps-desc', a.description),
    h('span.apps-tile-meta', c ? h('span', catLabel(c)) : null, a.version ? h('span', `Version ${a.version}`) : null)), a.title));
}

function tile(a) {
  const c = a.categories[0];
  return link(catalogHref(a), tint(h('span.apps-tile',
    avatar(a.title, '', null),
    h('span.apps-tile-text',
      h('span.apps-tile-title', h('strong', a.title), a.installed ? h('span.pill.ok', 'Installed') : null),
      h('span.apps-desc', a.description),
      h('span.apps-tile-meta', c ? h('span', icon(catIcon(c)), catLabel(c)) : null, a.version ? h('span', `Version ${a.version}`) : null))), a.title));
}

// ---- one app ----

export async function renderCatalogApp(el, ctx, name) {
  const train = new URLSearchParams(location.search).get('train');
  const data = await get(`/api/apps/catalog/${enc(name)}${train ? `?train=${enc(train)}` : ''}`);
  const a = data.app;
  const ready = data.docker && data.docker.pool;
  const form = ready ? installForm(data)
    : h('div.notice.warn', h('p', 'Apps are not set up yet. ', link('/apps', 'Choose a pool for apps'), ' first, then come back to install ', a.title, '.'));

  const toForm = (e) => {
    e.preventDefault();
    form.scrollIntoView({ behavior: 'smooth', block: 'start' });
    const first = form.querySelector('input[name=app_name]');
    if (first) setTimeout(() => first.focus({ preventScroll: true }), 300);
  };
  const hero = tint(h('section.apps-hero',
    avatar(a.title, 'big', a.categories[0]),
    h('div.apps-hero-text',
      h('h1', a.title),
      h('p.apps-hero-desc', a.description),
      h('div.apps-hero-meta',
        a.version ? h('span.pill', `Version ${a.version}`) : null,
        a.categories.map((c) => h('span.apps-cat-tag', icon(catIcon(c)), catLabel(c))),
        a.installed ? h('span.pill.ok', 'Already installed') : null)),
    h('div.apps-hero-actions',
      ready ? h('a.button.primary', { href: '#', onclick: toForm }, icon('download'), a.installed ? 'Install again' : 'Install') : null,
      a.home ? outLink(a.home, [icon('external-link'), 'Project website'], '.button') : null)), a.title);

  const facts = h('dl.kv.apps-facts',
    a.version ? [h('dt', 'Version'), h('dd', a.version)] : null,
    a.categories.length ? [h('dt', a.categories.length > 1 ? 'Categories' : 'Category'), h('dd', a.categories.map(catLabel).join(', '))] : null,
    h('dt', 'Comes from'), h('dd', a.train === 'community' ? 'The community collection' : 'The TrueNAS collection'),
    a.home ? [h('dt', 'Website'), h('dd', outLink(a.home, a.home.replace(/^https?:\/\//, '').replace(/\/$/, '')))] : null);

  const can = a.run_as.length || a.risks.length ? h('div.apps-can',
    h('h3', 'What it can do on your NAS'),
    h('ul.apps-can-list',
      a.run_as.map((r) => h('li', icon('user-cog'), h('span', r))),
      a.risks.map((r) => h('li.warn', icon('shield-alert'), h('span', r))))) : null;

  const readme = a.readme ? h('details.apps-readme', h('summary', `About ${a.title}`),
    h('div.apps-readme-body', a.readme.split('\n\n').slice(0, 12).map((p) => h('p', p)))) : null;

  const about = h('aside.card.apps-about',
    h('div.card-head', h('div.card-title', h('span.tone-tile.violet', icon('info')), h('h2', 'About this app'))),
    facts, can, readme);

  const similar = data.similar.length ? h('section.apps-similar',
    secHead('sparkles', 'Similar apps'), h('div.apps-tiles', data.similar.map(tile))) : null;

  mount(el, backLink('/apps/catalog', 'App catalog'), hero,
    a.warning ? h('div.notice.warn', h('p', a.warning)) : null,
    h('div.apps-detail', h('div.apps-detail-main', form), about),
    similar);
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
    h('summary', h('span.apps-sum-text', h('strong', 'Advanced settings'),
      h('span.hint', 'Every setting already has a sensible value. Change these only if you know you need to.'))),
    h('div.apps-advanced-body',
      f.advanced.map((g) => h('fieldset.apps-group.apps-subgroup', h('legend', g.title), h('div.apps-fields', g.fields.map(fieldInput)))))) : null;

  const status = h('div', { role: 'status' });
  const btn = h('button.primary', { type: 'submit' }, icon('download'), `Install ${a.title}`);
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
  h('div.card-head', h('div.card-title', h('span.tone-tile.accent', icon('download')),
    h('div', h('h2', `Install ${a.title}`), h('p.apps-card-sub', `Installs on the ${pool} pool`)))),
  f.main.length ? null : h('div.apps-easy', icon('sparkles'),
    h('span', `${a.title} needs no answers. OpenHex picks sensible settings and makes its folders.`)),
  h('div.apps-fsec',
    field('App name', nameInput, 'Lowercase letters, numbers and hyphens. It is how the app shows up on your NAS.'),
    main.length ? h('div.apps-fields', main) : null),
  slots.length ? h('fieldset.apps-group',
    h('legend', groupHead('folder', 'Where it keeps its files')),
    h('p.hint', `OpenHex makes a folder for each of these on ${pool}, unless you pick one of your shared folders.`), slots) : null,
  extras ? extras.node : null,
  advanced,
  status,
  h('div.apps-install-foot',
    h('span.hint', icon('shield-check'), h('span', 'You can stop or remove it at any time.')),
    btn));
  formEl.addEventListener('input', () => applyShowIf(formEl, defaults));
  formEl.addEventListener('change', () => applyShowIf(formEl, defaults));
  applyShowIf(formEl, defaults);
  updateHints();
  return formEl;
}

function groupHead(ic, title) {
  return h('span.apps-group-head', h('span.apps-group-ico', icon(ic)), h('span', title));
}

function storageSlot(s, pool, folders, hints) {
  const group = `slot-${s.key}-${Math.random().toString(36).slice(2, 7)}`;
  const newHint = h('code');
  hints.push((name) => { newHint.textContent = `${pool}/${name}/${s.key}`; });
  const pick = h('select', { 'aria-label': `Shared folder for ${s.label}`, disabled: s.default_mode !== 'existing' },
    folders.map((x) => h('option', { value: x.path }, x.name)));
  const radio = (mode, checked, ...label) => h('label.check.apps-opt',
    h('input', { type: 'radio', name: group, value: mode, checked, dataset: { slot: s.path },
      onchange: () => { pick.disabled = mode !== 'existing'; } }),
    h('span', ...label));
  const rec = h('span.apps-rec', 'Recommended');
  const row = h('div.apps-slot', { dataset: { slot: s.path } },
    h('div.apps-slot-head', h('strong', s.label), s.help ? h('small.muted.apps-help', s.help) : null),
    h('div.apps-opts',
      radio('new', s.default_mode === 'new', h('span.apps-opt-text', 'A new folder ', newHint), s.default_mode === 'new' ? rec : null),
      folders.length ? h('div.apps-slot-existing', radio('existing', false, h('span.apps-opt-text', 'One of my shared folders')), pick) : null,
      s.default_mode === 'keep' ? radio('keep', true, h('span.apps-opt-text', s.keep_label), rec) : null));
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
    return { x, use, ro, mp, node: h('div.apps-extra', h('label.check.apps-extra-row', use, h('span.apps-extra-ico', icon('folder')),
      h('span.apps-extra-text', h('strong', x.leaf), h('code', x.path))), more) };
  });
  return {
    node: h('fieldset.apps-group', h('legend', groupHead('folder-open', 'Your shared folders')),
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
