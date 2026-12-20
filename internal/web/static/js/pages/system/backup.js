// /system/backup: download a copy of all TrueNAS settings, or restore one.
// Both need TrueNAS's full administrator role (config.save, config.upload).
import { h, mount, get, post, action, toast, bytes, card, list, notice, icon, modal, field } from '../../ui.js';
import { page, rows, settingRow, switchFor, staticRow } from './common.js';

// TrueNAS takes settings files up to 10 MB (plugins/config.py).
const MAX_FILE = 10 * 1024 * 1024;

export async function renderBackup(el) {
  const [info, about] = await Promise.all([get('/api/system/config-backup'), get('/api/system/about').catch(() => ({}))]);
  const admin = info.full_admin !== false;
  const secrets = h('input', { type: 'checkbox', name: 'include_secrets', checked: true, 'aria-label': 'Include saved passwords and keys', disabled: !admin });
  const done = h('div.sys-done');
  const download = h('button.primary', { type: 'button', onclick: action(async () => {
    const r = await post('/api/system/config-backup', { include_secrets: secrets.checked });
    save(r);
    done.replaceChildren(notice('ok', `Downloaded ${r.filename} (${bytes(r.size)}). Keep it somewhere other than the NAS.`));
    toast('Settings file downloaded.');
  }) }, icon('download'), 'Download settings file');
  const onlyAdmin = (what) => h('span.grow', `Only a full administrator can ${what} the settings file.`);

  const downloadCard = info.supported
    ? card({ title: 'Download your settings', sub: 'Keep a copy on your computer or a USB stick. If the NAS\'s boot drive ever fails, a fresh TrueNAS can be brought back to how it was with this file.',
      foot: admin ? download : onlyAdmin('download') },
    rows(settingRow('Include saved passwords and keys',
      'Needed to restore passwords for cloud backups and other accounts. Keep the file private: anyone with it can read those secrets.', switchFor(secrets))))
    : notice('warn', 'This build of OpenHex cannot fetch the settings file from TrueNAS yet. It needs an update to how OpenHex talks to TrueNAS.');

  const restoreBtn = h('button', { type: 'button', onclick: () => restoreDialog(about.hostname || '') }, icon('upload'), 'Restore from a file');
  let restoreFoot;
  if (!admin) restoreFoot = onlyAdmin('restore');
  else if (!info.restore_supported) restoreFoot = h('span.grow', 'This build of OpenHex cannot send a settings file to TrueNAS yet. Restore it in TrueNAS itself for now.');
  else restoreFoot = restoreBtn;
  const restoreCard = card({ title: 'Restore a settings backup', sub: 'Puts every setting back the way it was when the file was saved, for example after replacing the boot drive.', foot: restoreFoot },
    list([
      staticRow({ media: 'rotate-ccw', title: 'Replaces every setting', sub: 'Users, passwords, shared folders, network and schedules go back to what the file holds. Changes made since then are lost.' }),
      staticRow({ media: 'power', title: 'Restarts the NAS', sub: 'Straight after, by itself. It is unavailable for a few minutes, and everyone signs in again.' }),
      staticRow({ media: 'folder', title: 'Leaves your files alone', sub: 'Files, pools and apps\' data are not touched.' }),
    ]));

  mount(el, page('backup', { title: 'Settings backup', text: 'One small file with all your TrueNAS settings: users and groups, shared folders, apps setup and schedules. It does not contain your files.' },
    done, downloadCard, restoreCard));
}

// Choose a file, confirm with the NAS's name, then follow the upload, the
// restore and the restart in the same dialog.
function restoreDialog(hostname) {
  const file = h('input', { type: 'file', name: 'file', accept: '.db,.tar,application/x-tar,application/octet-stream' });
  const typed = h('input', { type: 'text', name: 'confirm', autocomplete: 'off', spellcheck: 'false', placeholder: hostname });
  const picked = h('p.hint', 'The .db or .tar file that Download settings file saved.');
  file.addEventListener('change', () => {
    const f = file.files[0];
    picked.textContent = f ? `${f.name}, ${bytes(f.size)}` : 'The .db or .tar file that Download settings file saved.';
  });
  const form = h('form', { onsubmit: (e) => e.preventDefault() },
    notice('bad', [h('strong', 'The NAS restarts with the restored settings.'),
      h('p', 'Every current setting is replaced, including users, passwords, shared folders and network settings. Anyone copying files is interrupted.')]),
    field('Settings file', file),
    picked,
    field(hostname ? `Type ${hostname} to confirm` : 'Type the NAS\'s name to confirm', typed));
  const dlg = modal({ title: 'Restore a settings backup?', body: form, actions: [{ label: 'Restore and restart', danger: true, onclick: async () => {
    const f = file.files[0];
    if (!f) { toast('Choose the settings file first.', 'error'); return false; }
    if (f.size > MAX_FILE) { toast('That file is too big to be a TrueNAS settings file (10 MB at most).', 'error'); return false; }
    if (hostname && typed.value.trim() !== hostname) { toast(`Type ${hostname} exactly to go ahead.`, 'error'); return false; }
    await run(dlg, f, typed.value.trim());
    return false;
  } }] });
  dlg.el.classList.add('sys-restore-dialog');
  setTimeout(() => file.focus(), 0);
  return dlg;
}

// The dialog's body becomes the progress: sending, restoring, restarting.
async function run(dlg, f, confirm) {
  const bar = h('progress', { max: 100, value: 0, 'aria-label': 'Restore progress' });
  const step = h('p.sys-testing-note', `Sending ${f.name}…`);
  const note = h('p.hint', 'Keep this page open.');
  const body = dlg.el.querySelector('.modal-body');
  const actions = dlg.el.querySelector('.actions');
  const prevBody = [...body.childNodes];
  const spin = h('span.spinner');
  body.replaceChildren(h('div.sys-testing', spin, h('div.grow', step, h('p', bar), note)));
  if (actions) actions.hidden = true;
  const block = (e) => e.preventDefault();
  dlg.el.addEventListener('cancel', block);
  try {
    const reply = await upload(f, confirm, (p) => { bar.value = Math.round(p * 40); });
    step.textContent = 'TrueNAS is checking and restoring the settings…';
    await follow(reply.job, (pct, desc) => {
      bar.value = 40 + Math.round(pct * 0.6);
      if (desc) note.textContent = desc;
    });
    bar.value = 100;
    spin.replaceWith(icon('circle-check'));
    step.textContent = 'Settings restored. The NAS is restarting now.';
    note.textContent = 'It is unavailable for a few minutes. Sign in again once it is back.';
    toast('Settings restored. The NAS is restarting.');
  } catch (err) {
    dlg.el.removeEventListener('cancel', block);
    body.replaceChildren(...prevBody, notice('bad', err.message || 'The restore did not finish. Nothing was changed.'));
    if (actions) actions.hidden = false;
  }
}

// POST the raw file (fetch has no upload progress, so XMLHttpRequest).
function upload(f, confirm, onProgress) {
  return new Promise((resolve, reject) => {
    const x = new XMLHttpRequest();
    x.open('POST', `/api/system/config-backup/restore?name=${encodeURIComponent(f.name)}&confirm=${encodeURIComponent(confirm)}`);
    x.setRequestHeader('X-OpenHex', '1');
    x.setRequestHeader('Content-Type', 'application/octet-stream');
    x.upload.onprogress = (e) => { if (e.lengthComputable) onProgress(e.loaded / e.total); };
    x.onload = () => {
      let data = null;
      try { data = JSON.parse(x.responseText); } catch { /* not JSON */ }
      if (x.status === 200 && data && data.job) resolve(data);
      else reject(new Error((data && data.error) || `The file was not taken (${x.status}).`));
    };
    x.onerror = () => reject(new Error('The file could not be sent. Check the connection and try again.'));
    x.send(f);
  });
}

// Follow the restore job. Once it succeeds TrueNAS restarts, so the job may
// stop answering: that counts as done only after success.
async function follow(id, onStep) {
  for (let wait = 400; ; wait = Math.min(wait * 1.4, 2000)) {
    const st = await get(`/api/jobs/${id}`);
    onStep(Math.max(0, Math.min(100, st.percent || 0)), st.description);
    if (st.done) {
      if (st.state !== 'SUCCESS') throw new Error(`TrueNAS did not restore the settings: ${st.error || 'it gave no reason.'} Nothing was changed.`);
      return;
    }
    await new Promise((r) => setTimeout(r, wait));
  }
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
