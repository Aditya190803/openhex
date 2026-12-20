// /apps/custom: install a custom app from a Docker Compose file (advanced).
import { h, mount, get, post, followJob, toast, link, go, field, icon, pageHead } from '../../ui.js';
import { enc } from './common.js';

const example = `services:
  web:
    image: nginx:stable
    ports:
      - "8088:80"
    volumes:
      - /mnt/tank/website:/usr/share/nginx/html:ro
    restart: unless-stopped
`;

export async function renderCustom(el) {
  const data = await get('/api/apps');
  const head = pageHead({
    title: 'Custom app', icon: 'code', back: { href: '/apps', label: 'Apps' }, help: 'apps',
    text: 'For apps that are not in the catalog. Paste a Docker Compose file, as you would use with docker compose up.',
  });
  if (!data.docker.pool) {
    return mount(el, head, h('div.notice.warn', h('p', 'Apps are not set up yet. ', link('/apps', 'Choose a pool for apps'), ' first.')));
  }
  const name = h('input', { name: 'app_name', placeholder: 'my-app', required: true, maxlength: 40, pattern: '[a-z]([\\-a-z0-9]*[a-z0-9])?', autocomplete: 'off', spellcheck: 'false' });
  const compose = h('textarea.apps-compose', { name: 'compose', rows: 16, required: true, spellcheck: 'false', placeholder: example });
  const status = h('div', { role: 'status' });
  const btn = h('button.primary', { type: 'submit' }, icon('download'), 'Install');
  const form = h('form.card.apps-install', { onsubmit: async (e) => {
    e.preventDefault();
    btn.disabled = true;
    mount(status);
    try {
      const reply = await post('/api/apps/custom', { app_name: name.value.trim(), compose: compose.value });
      await followJob(reply, `Installing ${reply.app_name}…`);
      toast(`${reply.app_name} is installed.`);
      go(`/apps/installed/${enc(reply.app_name)}`);
    } catch (err) {
      mount(status, h('div.notice.warn', h('strong', 'That did not work. '), err.message));
    } finally { btn.disabled = false; }
  } },
  h('div.card-head', h('div.card-title', h('span.tone-tile', icon('file-code')),
    h('div', h('h2', 'Your app'), h('p.apps-card-sub', `Installs on the ${data.docker.pool} pool`)))),
  h('div.apps-fsec', field('App name', name, 'Lowercase letters, numbers and hyphens, starting with a letter.')),
  h('label.field.apps-compose-field',
    h('span.apps-compose-label', h('span.label', 'Docker Compose file'), h('span.apps-compose-tag', icon('code'), 'YAML')),
    compose,
    h('small.muted', 'Use paths under /mnt/<pool>/ for your files, never the hidden ix-apps folder. Publish a port (like "8088:80") to open the app in your browser.')),
  status,
  h('div.apps-install-foot', h('span'), btn));
  const tips = h('aside.card.apps-about',
    h('div.card-head', h('div.card-title', h('span.tone-tile', icon('lightbulb')), h('h2', 'Tips'))),
    h('ul.apps-can-list.apps-tips',
      h('li', icon('folder'), h('span', 'Use a shared folder for anything you want to keep, so it survives removing and reinstalling the app.')),
      h('li', icon('plug'), h('span', 'Pick a port that no other app uses. Ports below 1024 may already be used by TrueNAS.')),
      h('li', icon('circle-check'), h('span', 'TrueNAS checks the file when you install. If something is wrong, its message shows here.'))),
    h('div.apps-tip-more', h('p.hint', 'Looking for something common? Most apps are already in the catalog, with their settings filled in.'),
      link('/apps/catalog', h('span.button.small', icon('layout-grid'), 'Browse apps'))));
  mount(el, head, h('div.apps-detail', h('div.apps-detail-main', form), tips));
}
