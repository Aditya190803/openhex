// /system/updates: see the TrueNAS version, check for an update, install it.
import { h, mount, get, post, action, confirmDialog, followJob, toast, pill, link, icon } from '../../ui.js';
import { page, outside, cardHead } from './common.js';

const channels = { GENERAL: 'General releases', MISSION_CRITICAL: 'Mission critical', DEVELOPER: 'Early releases' };

export async function renderUpdates(el, ctx) {
  const u = await get('/api/system/update');
  const result = h('div.sys-update-result');
  const state = h('div.sys-ver-state', pill('Not checked yet', 'muted'));
  const check = h('button.primary', { type: 'button', onclick: action(async () => {
    result.replaceChildren(h('div.loading', h('span.spinner'), 'Asking TrueNAS\'s update server…'));
    const r = await post('/api/system/update/check');
    showResult(result, state, u, r, () => renderUpdates(el, ctx));
  }) }, icon('refresh-cw'), 'Check for updates');

  mount(el, page('updates', { title: 'Updates', text: 'Keep TrueNAS up to date for fixes and security patches.' },
    h('section.card.sys-section.sys-version',
      h('div.sys-ver',
        h('div.sys-ver-icon', icon('package')),
        h('div.sys-ver-text',
          h('span.sys-eyebrow', 'This NAS runs'),
          h('div.sys-ver-num', `TrueNAS ${u.current || 'unknown'}`),
          state),
        h('div.sys-ver-action', check)),
      h('div.sys-ver-meta',
        h('div.sys-meta-item', icon(u.autocheck ? 'calendar-clock' : 'bell-off'),
          h('div', h('strong', u.autocheck ? 'Checks every night' : 'No automatic checks'),
            h('span.muted', u.autocheck ? 'TrueNAS also checks by itself every night and downloads updates in the background. Nothing installs without you.' : 'TrueNAS only checks when you press the button.'))),
        u.profile ? h('div.sys-meta-item', icon('git-branch'),
          h('div', h('strong', channels[u.profile] || u.profile), h('span.muted', 'The kind of TrueNAS versions this NAS is offered.'))) : null,
        h('div.sys-meta-item', icon('globe'),
          h('div', h('strong', 'Only when you ask'), h('span.muted', 'Checking contacts TrueNAS\'s update server on the internet. OpenHex only does that when you press the button.'))))),
    result));
}

function showResult(box, state, u, r, refresh) {
  const tone = { available: 'info', current: 'ok', restart: 'warn', offline: 'warn', error: 'warn' }[r.state] || 'muted';
  const label = { available: 'Update available', current: 'Up to date', restart: 'Restart needed', offline: 'Could not check', error: 'Could not check' }[r.state] || 'Checked';
  state.replaceChildren(pill(label, tone), h('span.muted.sys-small', 'Checked just now'));
  if (r.state !== 'available') {
    const parts = [h('div.notice.sys-result-notice.' + tone, icon(tone === 'ok' ? 'circle-check' : 'triangle-alert'), h('p', r.message))];
    if (r.state === 'restart') {
      parts.push(h('div.row.sys-restart', pill('Restart needed', 'warn'), link('/system/power', h('span.button', icon('rotate-cw'), 'Restart or shut down'))));
    }
    box.replaceChildren(...parts);
    return;
  }
  const downloaded = r.downloaded !== null && r.downloaded !== undefined ? Math.round(r.downloaded) : null;
  const bar = downloaded !== null ? h('progress', { max: 100, value: downloaded }) : null;
  box.replaceChildren(h('section.card.sys-section.sys-available',
    cardHead('sparkles', 'accent', r.message, 'A new version of TrueNAS is ready to install.', pill('Update available', 'info')),
    h('div.sys-compare',
      h('div.sys-compare-cell', h('span.sys-eyebrow', 'Installed'), h('strong', r.current || u.current || 'unknown')),
      h('span.sys-compare-arrow', icon('arrow-right')),
      h('div.sys-compare-cell.new', h('span.sys-eyebrow', 'Available'), h('strong', r.version))),
    r.notes_url ? h('p.sys-notes', outside(r.notes_url, `What is new in ${r.version}`), h('span.muted', ' (opens TrueNAS\'s website)')) : null,
    downloaded !== null ? h('div.sys-dl', h('div.row.spread', h('span.muted.sys-small', 'Downloaded in the background'), h('strong.sys-small', `${downloaded}%`)), bar) : null,
    h('div.notice.sys-result-notice', icon('info'), h('p', 'Installing takes a few minutes. Your files stay where they are. Apps, shares and virtual machines stop during the restart.')),
    h('div.sys-foot',
      h('button', { type: 'button', onclick: action(async () => {
        const ok = await confirmDialog({ title: `Install TrueNAS ${r.version} now?`, confirm: 'Install',
          text: 'TrueNAS downloads and installs the update but keeps running the current version until you restart it (Settings, Restart or shut down).' });
        if (!ok) return;
        await followJob(await post('/api/system/update/install', { restart: false }), 'Installing the update');
        toast('Update installed. Restart the NAS to finish.');
        refresh();
      }) }, icon('download'), 'Install, restart later'),
      h('button.primary', { type: 'button', onclick: action(async () => {
        const ok = await confirmDialog({ title: `Install TrueNAS ${r.version}?`, confirm: 'Install and restart',
          text: 'TrueNAS downloads and installs the update, then restarts. The NAS is unavailable for a few minutes, and OpenHex asks you to sign in again afterwards.' });
        if (!ok) return;
        await followJob(await post('/api/system/update/install', { restart: true }), 'Installing the update');
        toast('Update installed. The NAS is restarting now.');
      }) }, icon('rotate-cw'), 'Install and restart'))));
}
