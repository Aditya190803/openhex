// /system/backup: download a copy of all TrueNAS settings.
import { h, mount, get, post, action, toast, bytes, card, notice, icon } from '../../ui.js';
import { page, rows, settingRow, switchFor } from './common.js';

export async function renderBackup(el) {
  const info = await get('/api/system/config-backup');
  const secrets = h('input', { type: 'checkbox', name: 'include_secrets', checked: true, 'aria-label': 'Include saved passwords and keys' });
  const done = h('div.sys-done');
  const download = h('button.primary', { type: 'button', onclick: action(async () => {
    const r = await post('/api/system/config-backup', { include_secrets: secrets.checked });
    save(r);
    done.replaceChildren(notice('ok', `Downloaded ${r.filename} (${bytes(r.size)}). Keep it somewhere other than the NAS.`));
    toast('Settings file downloaded.');
  }) }, icon('download'), 'Download settings file');

  mount(el, page('backup', { title: 'Settings backup', text: 'One small file with all your TrueNAS settings: users and groups, shared folders, apps setup and schedules. It does not contain your files.' },
    done,
    info.supported
      ? card({ title: 'Download your settings', sub: 'Keep a copy on your computer or a USB stick. If the NAS\'s boot drive ever fails, a fresh TrueNAS can be brought back to how it was with this file.', foot: download },
        rows(settingRow('Include saved passwords and keys',
          'Needed to restore passwords for cloud backups and other accounts. Keep the file private: anyone with it can read those secrets.', switchFor(secrets))))
      : notice('warn', 'This build of OpenHex cannot fetch the settings file from TrueNAS yet. It needs an update to how OpenHex talks to TrueNAS.'),
    card({ title: 'Restoring' },
      h('p.sys-text', 'Restoring a settings file replaces every setting and restarts the NAS. OpenHex cannot upload a settings file yet; keep the file safe so you can restore it in TrueNAS when needed.'))));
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
