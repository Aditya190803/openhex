// /system/updates: see the TrueNAS version, check for an update, install it.
import { h, mount, get, post, action, confirmDialog, followJob, toast, pill, link } from '../../ui.js';
import { head, outside } from './common.js';

export async function renderUpdates(el, ctx) {
  const u = await get('/api/system/update');
  const result = h('div.sys-update-result');
  const check = h('button.primary', { type: 'button', onclick: action(async () => {
    result.replaceChildren(h('p.muted', 'Asking TrueNAS\'s update server…'));
    const r = await post('/api/system/update/check');
    showResult(result, r, () => renderUpdates(el, ctx));
  }) }, 'Check for updates');
  mount(el,
    head('updates', 'Updates', 'Keep TrueNAS up to date for fixes and security patches.'),
    h('section.card.sys-section',
      h('div.row', h('span', 'This NAS runs '), h('strong', `TrueNAS ${u.current || 'unknown'}`)),
      u.autocheck ? h('p.hint', 'TrueNAS also checks by itself every night and downloads updates in the background. Nothing installs without you.') : null,
      h('div.row', check),
      h('p.hint', 'Checking contacts TrueNAS\'s update server on the internet. OpenHex only does that when you press the button.'),
      result));
}

function showResult(box, r, refresh) {
  const tone = { available: 'info', current: 'ok', restart: 'warn', offline: 'warn', error: 'warn' }[r.state] || 'muted';
  const parts = [h(tone === 'info' ? 'div.notice' : 'div.notice.' + tone, r.message)];
  if (r.state === 'available') {
    if (r.notes_url) parts.push(h('p', outside(r.notes_url, `What is new in ${r.version}`), h('span.muted', ' (opens TrueNAS\'s website)')));
    if (r.downloaded !== null && r.downloaded !== undefined) parts.push(h('p.hint', `Already downloaded: ${Math.round(r.downloaded)}%.`));
    parts.push(h('p', 'Installing takes a few minutes. Your files stay where they are. Apps, shares and virtual machines stop during the restart.'),
      h('div.row',
        h('button.primary', { type: 'button', onclick: action(async () => {
          const ok = await confirmDialog({ title: `Install TrueNAS ${r.version}?`, confirm: 'Install and restart',
            text: 'TrueNAS downloads and installs the update, then restarts. The NAS is unavailable for a few minutes, and OpenHex asks you to sign in again afterwards.' });
          if (!ok) return;
          await followJob(await post('/api/system/update/install', { restart: true }), 'Installing the update');
          toast('Update installed. The NAS is restarting now.');
        }) }, 'Install and restart'),
        h('button', { type: 'button', onclick: action(async () => {
          const ok = await confirmDialog({ title: `Install TrueNAS ${r.version} now?`, confirm: 'Install',
            text: 'TrueNAS downloads and installs the update but keeps running the current version until you restart it (Settings, Restart or shut down).' });
          if (!ok) return;
          await followJob(await post('/api/system/update/install', { restart: false }), 'Installing the update');
          toast('Update installed. Restart the NAS to finish.');
          refresh();
        }) }, 'Install, restart later')));
  }
  if (r.state === 'restart') {
    parts.push(h('div.row', pill('Restart needed', 'warn'), link('/system/power', h('span.button', 'Restart or shut down'))));
  }
  box.replaceChildren(...parts);
}
