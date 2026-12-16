// /apps/custom: install a custom app from a Docker Compose file (advanced).
import { h, mount, get, post, followJob, toast, link, go, field } from '../../ui.js';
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
  const head = h('div.page-head', h('div', link('/apps', '← Apps'), h('h1', 'Custom app'),
    h('p.muted', 'For apps that are not in the catalog. Paste a Docker Compose file, as you would use with docker compose up.')));
  if (!data.docker.pool) {
    return mount(el, head, h('div.notice.warn', 'Apps are not set up yet. ', link('/apps', 'Choose a pool for apps'), ' first.'));
  }
  const name = h('input', { name: 'app_name', required: true, maxlength: 40, pattern: '[a-z]([\\-a-z0-9]*[a-z0-9])?', autocomplete: 'off', spellcheck: 'false' });
  const compose = h('textarea.apps-compose', { name: 'compose', rows: 16, required: true, spellcheck: 'false', placeholder: example });
  const status = h('div', { role: 'status' });
  const btn = h('button.primary', { type: 'submit' }, 'Install');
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
  field('App name', name, 'Lowercase letters, numbers and hyphens, starting with a letter.'),
  field('Docker Compose file', compose, 'Use paths under /mnt/<pool>/ for your files, never the hidden ix-apps folder. Publish a port (like "8088:80") to open the app in your browser.'),
  h('details.apps-advanced', h('summary', 'Tips'),
    h('ul',
      h('li', 'Use a shared folder for anything you want to keep, so it survives removing and reinstalling the app.'),
      h('li', 'Pick a port that no other app uses. Ports below 1024 may already be used by TrueNAS.'),
      h('li', 'TrueNAS checks the file when you install. If something is wrong, its message shows here.'))),
  status,
  h('div.actions', btn));
  mount(el, head, form);
}
