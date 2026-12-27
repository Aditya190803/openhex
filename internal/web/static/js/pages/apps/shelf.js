// The shelf: installed apps as big tiles in a row, on Home and on Apps. A tile
// opens the app in a new tab when it runs, and its page here when it does not.
import { h, link, icon, openMenu, action } from '../../ui.js';
import { logoOf, tintOf, appIcon } from './icons.js';
import { enc, fixPortal, catLabel, appVerbs, isBusy } from './common.js';

// Apps whose logo is drawn for a dark ground get one; the rest get a pale tint.
const DARK = new Set(['jellyfin', 'plex', 'navidrome', 'emby', 'tailscale', 'steam', 'netdata']);

export function poster(name, title, size = '') {
  const el = h('span.poster' + (size ? '.' + size : ''), { 'aria-hidden': 'true' });
  const file = logoOf(name, title);
  if (!file) { el.classList.add('plain'); el.append(appIcon(name, title, { size: 'big' })); return el; }
  el.classList.add(DARK.has(String(name || '').toLowerCase()) ? 'dk' : `p${tintOf(name || title)}`);
  const img = h('img', { src: '/img/apps/' + file, alt: '', loading: 'lazy', decoding: 'async', draggable: 'false' });
  img.addEventListener('error', () => { el.className = 'poster plain'; el.replaceChildren(appIcon(name, title, { size: 'big' })); }, { once: true });
  el.append(img);
  return el;
}

// app: one entry of GET /api/apps.
export function shelfTile(app, refresh) {
  const page = `/apps/installed/${enc(app.name)}`;
  const running = app.state === 'RUNNING';
  const portal = running && (app.portals || [])[0];
  const tone = (app.status && app.status.tone) || 'neutral';
  const word = !running ? (app.status && app.status.text) || 'Not running'
    : app.upgrade_available ? 'Update ready' : (app.categories || [])[0] ? catLabel(app.categories[0]) : 'Running';
  const kids = [poster(app.catalog_app || app.name, app.title), h('span.shelf-name', app.title),
    h('span.shelf-sub' + (running ? '' : tone === 'bad' ? '.bad' : '.off'), word)];
  let tile;
  if (portal) tile = h('a.shelf-tile', { href: fixPortal(portal.url), target: '_blank', rel: 'noopener noreferrer', title: `Open ${app.title}` }, kids);
  else { tile = link(page, kids); tile.className = 'shelf-tile'; tile.title = `${app.title}: app page`; }
  const more = h('button.shelf-more', { type: 'button', 'aria-haspopup': 'menu', 'aria-expanded': 'false', 'aria-label': `More for ${app.title}` }, icon('ellipsis'));
  more.addEventListener('click', () => openMenu(more, [
    portal ? { label: 'Open', icon: 'external-link', href: fixPortal(portal.url), external: true } : null,
    { label: 'App page', icon: 'layout-grid', href: page },
    ...(refresh ? appVerbs(app, refresh).map((v) => ({ label: v.label, icon: v.icon, onclick: () => action(v.run)() })) : []),
  ]));
  return h('li.shelf-cell' + (running || isBusy(app.state) ? '' : '.stopped'), tile, more);
}

function addTile() {
  const a = link('/apps/catalog', h('span.poster.add', { 'aria-hidden': 'true' }, icon('plus')), h('span.shelf-name', 'Add an app'), h('span.shelf-sub', 'See the catalog'));
  a.className = 'shelf-tile';
  return h('li.shelf-cell', a);
}

// Stopped by a problem first, then running, then stopped; by name within each.
export function shelf(apps, refresh, { add = true, label = 'Your apps' } = {}) {
  const rank = (a) => ((a.status && a.status.tone === 'bad') ? 0 : a.state === 'STOPPED' ? 2 : 1);
  const sorted = apps.slice().sort((a, b) => rank(a) - rank(b) || a.title.localeCompare(b.title));
  return h('ul.shelf', { 'aria-label': label }, sorted.map((a) => shelfTile(a, refresh)), add ? addTile() : null);
}
