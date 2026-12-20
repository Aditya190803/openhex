// /system/backup: download a copy of all TrueNAS settings.
import { h, mount, get, post, action, toast, bytes } from '../../ui.js';
import { page, block, panel, settingRow, switchFor, cardFoot } from './common.js';

export async function renderBackup(el) {
  const info = await get('/api/system/config-backup');
  const secrets = h('input', { type: 'checkbox', name: 'include_secrets', checked: true, 'aria-label': 'Include saved passwords and keys' });
  const done = h('div.sys-done');
  mount(el, page('backup', { title: 'Settings backup', text: 'One small file with all your TrueNAS settings: users and groups, shared folders, apps setup and schedules. It does not contain your files.' },
    block('Download your settings', 'Keep a copy somewhere other than the NAS, for example on your computer or a USB stick. If the NAS\'s boot drive ever fails, a fresh TrueNAS can be brought back to how it was with this file.',
      info.supported ? [
        panel(
          h('div.sys-rows', settingRow('Include saved passwords and keys',
            'Needed to restore passwords for cloud backups and other accounts. Keep the file private: anyone with it can read those secrets.', switchFor(secrets))),
          cardFoot(h('button.primary', { type: 'button', onclick: action(async () => {
            const r = await post('/api/system/config-backup', { include_secrets: secrets.checked });
            save(r);
            done.replaceChildren(h('div.notice.ok', h('p', `Downloaded ${r.filename} (${bytes(r.size)}).`)));
            toast('Settings file downloaded.');
          }) }, 'Download settings file'))),
        done,
      ] : h('div.notice.warn', h('p', 'This build of OpenHex cannot fetch the settings file from TrueNAS yet. It needs an update to how OpenHex talks to TrueNAS.'))),
    block('Restoring', 'Restoring a settings file replaces every setting and restarts the NAS. OpenHex cannot upload a settings file yet; keep the file safe so you can restore it in TrueNAS when needed.')));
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
