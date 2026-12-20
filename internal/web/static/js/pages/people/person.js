// /people/person/<username>: change one person's account.
import { h, mount, get, put, field, toast, action, confirmDialog, link, pill, pageHead, moreList } from '../../ui.js';
import { avatar, accessNames, problemLine, settingRow, switchBox, section, andList, roleText } from './common.js';
import { resetPasswordDialog, removePersonDialog } from './dialogs.js';

const enc = encodeURIComponent;

// One sentence under the name: who this is and what they can do.
function headline(p) {
  const groups = p.groups || [];
  const parts = [p.me ? `This is you, signed in as ${p.username}.` : `Signs in as ${p.username}.`];
  parts.push(p.admin ? `${roleText(p)}: can manage this NAS.` : 'Regular account.');
  if (groups.length) parts.push(`In the ${andList(groups)} group${groups.length === 1 ? '' : 's'}.`);
  return parts.join(' ');
}

export async function renderPerson(el, ctx, username) {
  const p = await get(`/api/people/users/${enc(username)}`);
  const refresh = () => renderPerson(el, ctx, username);
  const path = `/api/people/users/${enc(p.username)}`;
  const save = async (body, msg = 'Saved.') => { await put(path, body); toast(msg); refresh(); };
  const name = p.full_name || p.username;

  // Details
  const fullName = h('input', { name: 'full_name', value: p.full_name, autocomplete: 'off' });
  const email = h('input', { name: 'email', type: 'email', value: p.email, autocomplete: 'off', placeholder: 'Optional' });
  const details = section('Details',
    h('form.card.pp-form', { onsubmit: (e) => e.preventDefault() },
      h('div.pp-two',
        field('Full name', fullName),
        field('Email', email, 'Optional. Administrators get NAS alerts here.')),
      h('div.pp-form-foot', h('button', { type: 'button', onclick: action(() =>
        save({ full_name: fullName.value.trim(), email: email.value.trim() }, 'Details saved.')) }, 'Save details'))));

  // What they can do
  const adminBox = switchBox({ checked: p.admin, disabled: p.me && p.admin, 'aria-label': 'Can manage this NAS' });
  const smbBox = switchBox({ checked: p.smb, 'aria-label': 'Can open shared folders' });
  const access = section('What they can do',
    h('div.card.pp-rows',
      settingRow({ tag: 'label', title: 'Can manage this NAS',
        text: p.me && p.admin ? 'You can’t take this away from yourself. Another administrator can.'
          : 'They can change settings, storage, apps and other people’s accounts.',
        control: adminBox }),
      p.system ? null : settingRow({ tag: 'label', title: 'Can open shared folders',
        text: 'Lets them open shared folders from a computer or phone with their username and password.',
        control: smbBox }),
      h('div.pp-form-foot',
        h('span.pp-sub', 'Changes apply when you press Save.'),
        h('button', { type: 'button', onclick: action(async () => {
          if (!p.system && smbBox.checked && !p.smb) {
            resetPasswordDialog(p, refresh, { enableSharing: true });
            return;
          }
          const body = {};
          if (adminBox.checked !== p.admin) body.admin = adminBox.checked;
          if (!p.system && smbBox.checked !== p.smb) body.smb = smbBox.checked;
          if (body.admin) {
            const ok = await confirmDialog({ title: `Let ${p.username} manage this NAS?`,
              text: 'They will be able to change every setting, delete storage and change other people’s accounts, including yours.', confirm: 'Make administrator' });
            if (!ok) return;
          }
          if (!Object.keys(body).length) { toast('Nothing to change.'); return; }
          await save(body);
        }) }, 'Save'))));

  // Shared folders they can open
  const folderRow = (f) => h('li.pp-folder',
    h('span.pp-row-text', h('strong.pp-row-title', f.name), f.path ? h('span.pp-row-desc.pp-path', f.path) : null),
    h('span.pp-access', accessNames[f.access] || f.access));
  const foldersBody = !p.smb
    ? h('p.pp-card-note', p.system ? 'This is TrueNAS’s own administrator account, which is not used for shared folders. Add a person for yourself to open shared folders.'
      : 'File sharing is off, so they can’t open shared folders.')
    : p.folders.length ? moreList('ul.list.pp-folders', p.folders, folderRow, { shown: 10 })
      : h('p.pp-card-note', 'No shared folders are open to them yet.');
  const folders = section('Shared folders',
    h('div.card.pp-list-card', foldersBody),
    h('p.pp-after', 'Choose who can open each folder on the ', link('/shares', 'Shared folders'), ' page.'));

  // Sign-in
  const lockButton = p.me ? null
    : h('button.small', { type: 'button', onclick: action(async () => {
      if (!p.locked) {
        const ok = await confirmDialog({ title: `Lock ${p.username}?`, text: `${name} won’t be able to sign in or open shared folders until you unlock the account. Nothing of theirs is deleted.`, confirm: 'Lock account', danger: true });
        if (!ok) return;
      }
      await save({ locked: !p.locked }, p.locked ? 'Account unlocked.' : 'Account locked.');
    }) }, p.locked ? 'Unlock' : 'Lock');
  const signIn = section('Signing in',
    h('div.card.pp-rows',
      settingRow({ title: 'Password',
        text: p.me ? 'Change your own password under My account. It asks for your current password first.'
          : 'Set a new password if they forgot theirs. OpenHex never shows the old one.',
        control: p.me ? link('/people/me', h('span.button.small', 'Open my account'))
          : h('button.small', { type: 'button', onclick: () => resetPasswordDialog(p, refresh) }, 'Set a new password') }),
      settingRow({ title: p.locked ? 'Locked' : 'Lock account',
        text: p.me ? 'You can’t lock yourself out.'
          : p.locked ? 'They can’t sign in or open shared folders until you unlock the account. Nothing of theirs was deleted.'
            : 'Stops them signing in and opening shared folders, without deleting anything.',
        control: lockButton }),
      settingRow({ title: 'Two-step sign-in',
        text: p.twofactor ? 'They also enter a code from their phone when signing in.'
          : 'Each person sets this up for themselves under My account.',
        control: h('span.pp-state', p.twofactor ? 'On' : 'Off') })));

  // Advanced: SSH key and home folder
  const key = h('textarea', { name: 'ssh_key', rows: 4, spellcheck: 'false', placeholder: 'ssh-ed25519 AAAA… name@computer' });
  key.value = p.ssh_key || '';
  const keyProblem = problemLine();
  const homeSelect = !p.has_home && (p.home_choices || []).length
    ? h('select', { name: 'home' }, h('option', { value: '' }, 'No home folder'),
      p.home_choices.map((c) => h('option', { value: c.path }, `${c.label} (a folder called ${p.username} is made inside)`)))
    : null;
  const advanced = h('details.pp-section.pp-advanced',
    h('summary', h('span.pp-summary-title', 'Advanced: SSH access'),
      h('span.pp-sub', p.ssh_key ? 'A key is set for this person.' : 'Only for people who log in from a terminal.')),
    h('div.card.pp-form',
      p.has_home ? h('p.pp-home', 'Home folder: ', h('code', p.home))
        : homeSelect ? field('Home folder', homeSelect, 'SSH keys are kept in a home folder on one of your pools.')
          : h('div.notice.warn', h('p', 'An SSH key needs a home folder on a pool. Create a pool and a shared folder first.')),
      field('SSH public key', key, 'Paste the public key (the file ending in .pub). One key per line. Leave empty to remove.'),
      keyProblem,
      h('div.pp-form-foot', h('button', { type: 'button', onclick: action(async () => {
        keyProblem.textContent = '';
        const body = { ssh_key: key.value };
        if (homeSelect && homeSelect.value) body.home = homeSelect.value;
        if (/PRIVATE KEY/.test(key.value)) { keyProblem.textContent = 'That is a private key. Paste the public key instead.'; return; }
        await save(body, 'SSH settings saved.');
      }) }, 'Save SSH settings'))));

  // Remove
  const danger = p.system ? null : h('section.pp-section.pp-remove',
    h('div.card.pp-rows.danger-zone',
      settingRow({ title: 'Remove this person',
        text: p.me ? 'You can’t remove your own account while you are using it. Ask another administrator.'
          : 'They lose their sign-in and access to shared folders. Files they saved in shared folders are kept.',
        control: h('button.danger', { type: 'button', disabled: p.me, onclick: action(() => removePersonDialog(p)) }, 'Remove person') })));

  mount(el,
    pageHead({
      title: name, media: avatar(name, p.username, 'lg'), back: { href: '/people', label: 'People' },
      badges: p.locked ? [pill('Locked', 'bad')] : [], text: headline(p),
    }),
    h('div.pp-page', details, access, folders, signIn, advanced, danger));
}
