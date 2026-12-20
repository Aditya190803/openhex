// /apps/custom: install a custom app from a Docker Compose file (advanced).
import { h, mount, get, post, followJob, toast, link, go, field, pageHead } from '../../ui.js';
import { enc, section } from './common.js';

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
    title: 'Custom app', back: { href: '/apps', label: 'Apps' }, help: 'apps',
    text: 'For apps that are not in the catalog. Paste a Docker Compose file, as you would use with docker compose up.',
  });
  if (!data.docker.pool) {
    return mount(el, h('div.apps-page', head, h('div.notice.warn', h('p', 'Apps are not set up yet. ', link('/apps', 'Choose a pool for apps'), ' first.'))));
  }
  const name = h('input', { name: 'app_name', placeholder: 'my-app', required: true, maxlength: 40, pattern: '[a-z]([\\-a-z0-9]*[a-z0-9])?', autocomplete: 'off', spellcheck: 'false' });
  const compose = h('textarea.apps-compose', { name: 'compose', rows: 16, required: true, spellcheck: 'false', placeholder: example });
  const status = h('div', { role: 'status' });
  const btn = h('button.primary', { type: 'submit' }, 'Install');
  const form = h('form.card.apps-form', { onsubmit: async (e) => {
    e.preventDefault();
    btn.disabled = true;
    mount(status);
    try {
      const reply = await post('/api/apps/custom', { app_name: name.value.trim(), compose: compose.value });
      await followJob(reply, `Installing ${reply.app_name}…`);
      toast(`${reply.app_name} is installed.`);
      go(`/apps/installed/${enc(reply.app_name)}`);
    } catch (err) {
      mount(status, h('div.notice.warn', h('p', h('strong', 'That did not work. '), err.message)));
    } finally { btn.disabled = false; }
  } },
  h('p.apps-form-intro', `It installs on the ${data.docker.pool} pool.`),
  field('App name', name, 'Lowercase letters, numbers and hyphens, starting with a letter.'),
  field('Docker Compose file (YAML)', compose,
    'Use paths under /mnt/<pool>/ for your files, never the hidden ix-apps folder. Publish a port (like "8088:80") to open the app in your browser.'),
  status,
  h('div.apps-form-foot', btn));
  mount(el, h('div.apps-page', head,
    form,
    section('Tips', h('ul.apps-plain-list',
      h('li', 'Use a shared folder for anything you want to keep, so it survives removing and reinstalling the app.'),
      h('li', 'Pick a port that no other app uses. Ports below 1024 may already be used by TrueNAS.'),
      h('li', 'TrueNAS checks the file when you install. If something is wrong, its message shows above the Install button.'),
      h('li', 'Most common apps are already in the ', link('/apps/catalog', 'app catalog'), ', with their settings filled in.')))));
}
