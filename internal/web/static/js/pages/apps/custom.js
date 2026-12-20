// /apps/custom: install a custom app from a Docker Compose file (advanced).
import { h, mount, get, post, followJob, toast, link, go, field, pageHead, card, notice, list, listRow } from '../../ui.js';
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
    title: 'Custom app', back: { href: '/apps', label: 'Apps' }, help: 'apps',
    text: 'For apps that are not in the catalog. Paste a Docker Compose file, as you would use with docker compose up.',
  });
  if (!data.docker.pool) {
    return mount(el, h('div.apps-page', head, notice('warn', ['Apps are not set up yet. ', link('/apps', 'Choose a pool for apps'), ' first.'])));
  }
  const name = h('input', { name: 'app_name', placeholder: 'my-app', required: true, maxlength: 40, pattern: '[a-z]([\\-a-z0-9]*[a-z0-9])?', autocomplete: 'off', spellcheck: 'false' });
  const compose = h('textarea.apps-compose', { name: 'compose', rows: 16, required: true, spellcheck: 'false', placeholder: example });
  const status = h('div.apps-status', { role: 'status' });
  const btn = h('button.primary', { type: 'submit' }, 'Install');
  const form = card({
    tag: 'form', title: 'Docker Compose file', sub: `It installs on the ${data.docker.pool} pool.`, cls: 'apps-custom-form',
    foot: [h('span.grow', 'TrueNAS checks the file when you install.'), btn],
  },
  h('div.apps-custom-name', field('App name', name, 'Lowercase letters, numbers and hyphens, starting with a letter.')),
  field('Compose file (YAML)', compose,
    'Use paths under /mnt/<pool>/ for your files, never the hidden ix-apps folder. Publish a port (like "8088:80") to open the app in your browser.'),
  status);
  form.addEventListener('submit', async (e) => {
    e.preventDefault();
    btn.disabled = true;
    mount(status);
    try {
      const reply = await post('/api/apps/custom', { app_name: name.value.trim(), compose: compose.value });
      await followJob(reply, `Installing ${reply.app_name}…`);
      toast(`${reply.app_name} is installed.`);
      go(`/apps/installed/${enc(reply.app_name)}`);
    } catch (err) {
      mount(status, notice('warn', [h('strong', 'That did not work. '), err.message]));
    } finally { btn.disabled = false; }
  });

  const tip = (ic, title, sub) => {
    const r = listRow({ media: ic, title, sub });
    r.querySelector('.list-sub').classList.add('wrap');
    return r;
  };
  const catalogLink = link('/apps/catalog', 'app catalog');
  const tips = card({ title: 'Tips', cls: 'apps-tips' }, list([
    tip('folder', 'Keep data in a shared folder', 'So it survives removing and reinstalling the app.'),
    tip('plug', 'Pick a free port', 'One that no other app uses. Ports below 1024 may already be used by TrueNAS.'),
    tip('circle-check', 'Checked when you install', 'If something is wrong, the message shows above the Install button.'),
    tip('layout-grid', 'Look in the catalog first', h('span', 'Most common apps are already in the ', catalogLink, ', with their settings filled in.')),
  ]));

  mount(el, h('div.apps-page', head, h('div.apps-custom', form, tips)));
}
