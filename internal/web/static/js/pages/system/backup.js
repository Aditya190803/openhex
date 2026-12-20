// /system/backup: download a copy of all TrueNAS settings.
import { h, mount, get, post, action, toast, bytes, icon } from '../../ui.js';
import { page, cardHead, settingRow, switchFor, cardFoot } from './common.js';

export async function renderBackup(el) {
  const info = await get('/api/system/config-backup');
  const secrets = h('input', { type: 'checkbox', name: 'include_secrets', checked: true, 'aria-label': 'Include saved passwords and keys' });
  const done = h('div.sys-done');
  const has = [['users', 'Users and groups'], ['folder-open', 'Shares'], ['layout-grid', 'Apps setup'], ['calendar-clock', 'Schedules']];
  mount(el, page('backup', { title: 'Settings backup', text: 'A small file with all your TrueNAS settings: users, shares, apps setup, schedules and more. It does not contain your files.' },
    h('section.card.sys-section',
      cardHead('save', 'teal', 'Download your settings', 'One file that brings a fresh TrueNAS back to how it was.'),
      h('p.sys-text', 'Keep a copy somewhere other than the NAS, for example on your computer or a USB stick. If the NAS\'s boot drive ever fails, a fresh TrueNAS can be brought back to how it was with this file.'),
      h('ul.sys-includes', has.map(([ic, t]) => h('li', icon(ic), t)), h('li.not', icon('x'), 'Not your files')),
      info.supported ? [
        h('div.sys-rows', settingRow('Include saved passwords and keys',
          'Needed to restore passwords for cloud backups and other accounts. Keep the file private: anyone with it can read those secrets.', switchFor(secrets))),
        done,
        cardFoot(h('button.primary', { type: 'button', onclick: action(async () => {
          const r = await post('/api/system/config-backup', { include_secrets: secrets.checked });
          save(r);
          done.replaceChildren(h('div.notice.ok', icon('circle-check'), h('p', `Downloaded ${r.filename} (${bytes(r.size)}).`)));
          toast('Settings file downloaded.');
        }) }, icon('download'), 'Download settings file')),
      ] : h('div.notice.warn', icon('triangle-alert'), h('p', 'This build of OpenHex cannot fetch the settings file from TrueNAS yet. It needs an update to how OpenHex talks to TrueNAS.'))),
    h('section.card.sys-section.sys-quiet',
      cardHead('upload', '', 'Restoring', 'Not possible from OpenHex yet.'),
      h('p.muted.sys-text', 'Restoring a settings file replaces every setting and restarts the NAS. OpenHex cannot upload a settings file yet; keep the file safe so you can restore it when needed.'))));
}

// Hand the file to the browser as a download.
function save(r) {
  const raw = atob(r.data);
  const buf = new Uint8Array(raw.length);
  for (let i = 0; i < raw.length; i++) buf[i] = raw.charCodeAt(i);
  const url = URL.createObjectURL(new Blob([buf], { type: r.type || 'application/octet-stream' }));
  const a = h('a', { href: url, download: r.filename });
  document.body.append(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 10000);
}
