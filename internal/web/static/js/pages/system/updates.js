// /system/updates: see the TrueNAS version, check for an update, install it.
import { h, mount, get, post, del, action, confirmDialog, followJob, toast, badge, link, card, kvList, list, notice, icon, bytes, ago, dateTime } from '../../ui.js';
import { page, outside, staticRow } from './common.js';

const channels = { GENERAL: 'General releases', MISSION_CRITICAL: 'Mission critical releases', DEVELOPER: 'Early releases' };

export async function renderUpdates(el, ctx) {
  const [u, older] = await Promise.all([get('/api/system/update'), get('/api/system/update/versions').catch(() => null)]);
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
    result,
    older && older.supported ? olderCard(older, () => renderUpdates(el, ctx)) : null));
}

// Older TrueNAS versions (boot environments): every update keeps the version
// it replaced on the boot drive. Removing ones nobody needs frees space there.
function olderCard(o, refresh) {
  const rows = o.versions.map((v) => {
    const tags = [
      v.active ? badge('ok', 'Running now') : null,
      v.next && !v.active ? badge('info', 'Starts next time') : null,
      v.keep && !v.active && !v.next ? badge('neutral', 'Kept') : null,
    ];
    const when = v.created ? new Date(v.created) : null;
    const sub = [when ? `Installed ${ago(when)}` : null, v.size ? `${bytes(v.size)} on the boot drive` : null].filter(Boolean).join(', ');
    const remove = v.can_delete ? h('button.sm.danger', { type: 'button', 'aria-label': `Remove TrueNAS ${v.id}`, onclick: action(async () => {
      const ok = await confirmDialog({
        title: `Remove TrueNAS ${v.id}?`,
        text: `Frees ${bytes(v.size)} on the boot drive. The NAS can no longer go back to this version. Your files, pools and settings are not touched.`,
        confirm: 'Remove version', danger: true, typeToConfirm: v.id,
      });
      if (!ok) return;
      await del(`/api/system/update/versions/${encodeURIComponent(v.id)}`, { confirm: v.id });
      toast(`TrueNAS ${v.id} removed from the boot drive.`);
      refresh();
    }) }, 'Remove') : null;
    const row = staticRow({ media: v.active ? 'server' : 'history', title: `TrueNAS ${v.id}`, sub, side: [...tags, remove] });
    if (when) row.title = dateTime(when);
    return row;
  });
  const removable = o.versions.filter((v) => v.can_delete).length;
  return card({
    title: 'Older TrueNAS versions', id: 'older-versions',
    sub: 'Each update keeps the version it replaced on the boot drive, so the NAS can go back to it if something goes wrong. Remove ones you no longer need when the boot drive gets full.',
    foot: removable ? h('span.grow', `${removable} older ${removable === 1 ? 'version takes' : 'versions take'} ${bytes(o.removable_bytes)} in total.`) : h('span.grow', 'Nothing to remove: the boot drive only holds the version in use.'),
  }, list(rows));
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
