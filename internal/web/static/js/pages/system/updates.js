// /system/updates: see the TrueNAS version, check for an update, install it.
import { h, mount, get, post, action, confirmDialog, followJob, toast, badge, link, card, kvList, notice, icon } from '../../ui.js';
import { page, outside } from './common.js';

const channels = { GENERAL: 'General releases', MISSION_CRITICAL: 'Mission critical releases', DEVELOPER: 'Early releases' };

export async function renderUpdates(el, ctx) {
  const u = await get('/api/system/update');
  const result = h('div.sys-update-result');
  const state = h('span.sys-state', badge('neutral', 'Not checked yet'));
  const check = h('button.primary', { type: 'button', onclick: action(async () => {
    result.replaceChildren(h('div.loading', h('span.spinner'), 'Asking TrueNAS\'s update server…'));
    const r = await post('/api/system/update/check');
    showResult(result, state, check, r, () => renderUpdates(el, ctx));
  }) }, icon('refresh-cw'), 'Check for updates');

  mount(el, page('updates', { title: 'Updates', text: 'Keep TrueNAS up to date for fixes and security patches. Checking contacts TrueNAS\'s update server on the internet, so OpenHex only does it when you ask.', actions: [check] },
    card({ title: 'Version' }, kvList([
      ['Installed', `TrueNAS ${u.current || 'version unknown'}`],
      ['Status', state],
      ['Automatic checks', u.autocheck
        ? 'Every night. TrueNAS downloads updates in the background; nothing installs without you.'
        : 'Off. TrueNAS only checks when you press Check for updates.'],
      ['Versions offered', u.profile ? channels[u.profile] || u.profile : null],
    ])),
    result));
}

function showResult(box, state, check, r, refresh) {
  const tone = { available: 'warn', current: 'ok', restart: 'warn', offline: 'warn', error: 'warn' }[r.state] || 'neutral';
  const label = { available: 'Update available', current: 'Up to date', restart: 'Restart needed', offline: 'Could not check', error: 'Could not check' }[r.state] || 'Checked';
  state.replaceChildren(badge(tone, label), h('span.sys-when', 'Checked just now'));
  if (r.state !== 'available') {
    let act = null;
    if (r.state === 'restart') { act = link('/system/power', 'Restart or shut down'); act.className = 'button sm'; }
    box.replaceChildren(notice(tone === 'ok' ? 'ok' : 'warn', r.message, act));
    return;
  }
  // One main action per view: once there is an update, installing it is the main one.
  check.classList.remove('primary');
  const downloaded = r.downloaded !== null && r.downloaded !== undefined ? Math.round(r.downloaded) : null;
  const title = `TrueNAS ${r.version} is available`;
  box.replaceChildren(card({
    title,
    sub: r.message && !r.message.startsWith(title) ? r.message : 'Installing takes a few minutes. Your files stay where they are.',
    foot: [
      h('span.grow', 'Apps, shared folders and virtual machines stop during the restart.'),
      h('button', { type: 'button', onclick: action(async () => {
        const ok = await confirmDialog({ title: `Install TrueNAS ${r.version} now?`, confirm: 'Install',
          text: 'TrueNAS downloads and installs the update but keeps running the current version until you restart it (Settings, Restart or shut down).' });
        if (!ok) return;
        await followJob(await post('/api/system/update/install', { restart: false }), 'Installing the update');
        toast('Update installed. Restart the NAS to finish.');
        refresh();
      }) }, 'Install, restart later'),
      h('button.primary', { type: 'button', onclick: action(async () => {
        const ok = await confirmDialog({ title: `Install TrueNAS ${r.version}?`, confirm: 'Install and restart',
          text: 'TrueNAS downloads and installs the update, then restarts. The NAS is unavailable for a few minutes, and OpenHex asks you to sign in again afterwards.' });
        if (!ok) return;
        await followJob(await post('/api/system/update/install', { restart: true }), 'Installing the update');
        toast('Update installed. The NAS is restarting now.');
      }) }, 'Install and restart'),
    ],
  }, kvList([
    ['New version', r.version],
    ['What is new', r.notes_url ? outside(r.notes_url, `Release notes for ${r.version}`) : null],
    ['Downloaded', downloaded !== null ? h('span.sys-progress',
      h('progress', { max: 100, value: downloaded, 'aria-label': 'Downloaded in the background' }), h('span', `${downloaded}%`)) : null],
  ])));
}
