// /system/updates: see the TrueNAS version, check for an update, install it.
import { h, mount, get, post, action, confirmDialog, followJob, toast, pill, link } from '../../ui.js';
import { page, block, panel, outside, cardFoot } from './common.js';

const channels = { GENERAL: 'General releases', MISSION_CRITICAL: 'Mission critical releases', DEVELOPER: 'Early releases' };

export async function renderUpdates(el, ctx) {
  const u = await get('/api/system/update');
  const result = h('div.sys-update-result');
  const state = h('span.sys-state', pill('Not checked yet', 'muted'));
  const check = h('button.primary', { type: 'button', onclick: action(async () => {
    result.replaceChildren(h('div.loading', h('span.spinner'), 'Asking TrueNAS\'s update server…'));
    const r = await post('/api/system/update/check');
    showResult(result, state, check, r, () => renderUpdates(el, ctx));
  }) }, 'Check for updates');

  mount(el, page('updates', { title: 'Updates', text: 'Keep TrueNAS up to date for fixes and security patches. Checking contacts TrueNAS\'s update server on the internet, so OpenHex only does it when you ask.', actions: [check] },
    panel(h('dl.sys-facts',
      h('dt', 'Installed'), h('dd', `TrueNAS ${u.current || 'version unknown'}`),
      h('dt', 'Status'), h('dd', state),
      h('dt', 'Automatic checks'), h('dd', u.autocheck
        ? 'Every night. TrueNAS downloads updates in the background; nothing installs without you.'
        : 'Off. TrueNAS only checks when you press Check for updates.'),
      u.profile ? [h('dt', 'Versions offered'), h('dd', channels[u.profile] || u.profile)] : null)),
    result));
}

function showResult(box, state, check, r, refresh) {
  const tone = { available: 'warn', current: 'ok', restart: 'warn', offline: 'warn', error: 'warn' }[r.state] || 'muted';
  const label = { available: 'Update available', current: 'Up to date', restart: 'Restart needed', offline: 'Could not check', error: 'Could not check' }[r.state] || 'Checked';
  state.replaceChildren(pill(label, tone), h('span.sys-when', 'checked just now'));
  if (r.state !== 'available') {
    const parts = [h('div.notice' + (tone === 'ok' ? '.ok' : '.warn'), h('p', r.message),
      r.state === 'restart' ? link('/system/power', h('span.button', 'Restart or shut down')) : null)];
    box.replaceChildren(...parts);
    return;
  }
  // One main action per view: once there is an update, installing it is the main one.
  check.classList.remove('primary');
  const downloaded = r.downloaded !== null && r.downloaded !== undefined ? Math.round(r.downloaded) : null;
  const title = `TrueNAS ${r.version} is available`;
  box.replaceChildren(block(title, r.message && !r.message.startsWith(title) ? r.message : null,
    panel(
      h('dl.sys-facts',
        h('dt', 'New version'), h('dd', r.version),
        r.notes_url ? [h('dt', 'What is new'), h('dd', outside(r.notes_url, `Release notes for ${r.version}`))] : null,
        downloaded !== null ? [h('dt', 'Downloaded'), h('dd.sys-progress',
          h('progress', { max: 100, value: downloaded, 'aria-label': 'Downloaded in the background' }), h('span', `${downloaded}%`))] : null),
      h('p.sys-panel-note', 'Installing takes a few minutes. Your files stay where they are. Apps, shared folders and virtual machines stop during the restart.'),
      cardFoot(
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
        }) }, 'Install and restart')))));
}
