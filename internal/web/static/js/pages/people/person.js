// /people/person/<username>: change one person's account.
import { h, mount, get, put, field, toast, action, confirmDialog, link, pill } from '../../ui.js';
import { avatar, personPills, accessLabels, problemLine } from './common.js';
import { resetPasswordDialog, removePersonDialog } from './dialogs.js';

const enc = encodeURIComponent;

export async function renderPerson(el, ctx, username) {
  const p = await get(`/api/people/users/${enc(username)}`);
  const refresh = () => renderPerson(el, ctx, username);
  const path = `/api/people/users/${enc(p.username)}`;
  const save = async (body, msg = 'Saved.') => { await put(path, body); toast(msg); refresh(); };

  // Details
  const fullName = h('input', { name: 'full_name', value: p.full_name, autocomplete: 'off' });
  const email = h('input', { name: 'email', type: 'email', value: p.email, autocomplete: 'off', placeholder: 'Optional' });
  const details = h('section.card.pp-section',
    h('h2', 'Details'),
    h('form.pp-form', { onsubmit: (e) => e.preventDefault() },
      field('Full name', fullName),
      field('Email', email, 'Optional. Administrators get NAS alerts here.'),
      h('div.actions', h('button.primary', { type: 'button', onclick: action(() =>
        save({ full_name: fullName.value.trim(), email: email.value.trim() })) }, 'Save details'))));

  // What they can do
  const adminBox = h('input', { type: 'checkbox', checked: p.admin, disabled: p.me && p.admin });
  const smbBox = h('input', { type: 'checkbox', checked: p.smb });
  const access = h('section.card.pp-section',
    h('h2', 'What they can do'),
    h('label.check', adminBox, h('span', h('strong', 'Can manage this NAS'), h('br'),
      h('span.muted', p.me && p.admin ? 'You can\'t take this away from yourself. Another administrator can.'
        : 'They can change settings, storage, apps and other people\'s accounts.'))),
    p.system ? null : h('label.check', smbBox, h('span', h('strong', 'Can open shared folders'), h('br'),
      h('span.muted', 'Lets them open shared folders from a computer or phone with their username and password.'))),
    h('div.actions', h('button.primary', { type: 'button', onclick: action(async () => {
      if (!p.system && smbBox.checked && !p.smb) {
        resetPasswordDialog(p, refresh, { enableSharing: true });
        return;
      }
      const body = {};
      if (adminBox.checked !== p.admin) body.admin = adminBox.checked;
      if (!p.system && smbBox.checked !== p.smb) body.smb = smbBox.checked;
      if (body.admin) {
        const ok = await confirmDialog({ title: `Let ${p.username} manage this NAS?`,
          text: 'They will be able to change every setting, delete storage and change other people\'s accounts, including yours.', confirm: 'Yes, make administrator' });
        if (!ok) return;
      }
      if (!Object.keys(body).length) { toast('Nothing to change.'); return; }
      await save(body);
    }) }, 'Save')),
    h('h3.pp-sub', 'Shared folders'),
    !p.smb ? h('p.muted', p.system ? 'This is TrueNAS\'s own administrator account, which is not used for shared folders. Add a person for yourself to open shared folders.'
      : 'File sharing is off, so they can\'t open shared folders.')
      : p.folders.length ? h('ul.pp-folders', p.folders.map((f) => h('li', h('strong', f.name), ' ', h('span.muted', accessLabels[f.access] || f.access))))
        : h('p.muted', 'No shared folders are open to them yet.'),
    h('p.hint', 'Choose who can open each folder on the ', link('/shares', 'Shared folders'), ' page.'));

  // Sign-in
  const signIn = h('section.card.pp-section',
    h('h2', 'Signing in'),
    h('div.pp-setting',
      h('div', h('strong', 'Password'), h('p.muted', p.me ? 'Change your own password under My account. It asks for your current password first.'
        : 'Set a new password if they forgot theirs. OpenHex never shows the old one.')),
      p.me ? link('/people/me', h('span.button', 'My account'))
        : h('button', { type: 'button', onclick: () => resetPasswordDialog(p, refresh) }, 'Set a new password')),
    h('div.pp-setting',
      h('div', h('strong', p.locked ? 'Locked' : 'Lock account'),
        h('p.muted', p.locked ? 'They can\'t sign in or open shared folders until you unlock the account. Nothing of theirs was deleted.'
          : 'Stops them signing in and opening shared folders, without deleting anything.')),
      p.me ? h('span.muted', 'You can\'t lock yourself out.')
        : h('button' + (p.locked ? '' : '.danger'), { type: 'button', onclick: action(async () => {
          if (!p.locked) {
            const ok = await confirmDialog({ title: `Lock ${p.username}?`, text: `${p.full_name || p.username} won't be able to sign in or open shared folders until you unlock the account.`, confirm: 'Lock account', danger: true });
            if (!ok) return;
          }
          await save({ locked: !p.locked }, p.locked ? 'Account unlocked.' : 'Account locked.');
        }) }, p.locked ? 'Unlock' : 'Lock')),
    h('div.pp-setting',
      h('div', h('strong', 'Two-step sign-in'),
        h('p.muted', p.twofactor ? 'Set up: they also enter a code from their phone when signing in.'
          : 'Not set up. Each person sets this up for themselves under My account.')),
      p.twofactor ? pill('On', 'ok') : pill('Off', 'muted')));

  // Advanced: SSH key and home folder
  const key = h('textarea', { name: 'ssh_key', rows: 4, spellcheck: 'false', placeholder: 'ssh-ed25519 AAAA… name@computer' });
  key.value = p.ssh_key || '';
  const keyProblem = problemLine();
  const homeSelect = !p.has_home && (p.home_choices || []).length
    ? h('select', { name: 'home' }, h('option', { value: '' }, 'No home folder'),
      p.home_choices.map((c) => h('option', { value: c.path }, `${c.label} (a folder called ${p.username} is made inside)`)))
    : null;
  const advanced = h('details.card.pp-section.pp-advanced',
    h('summary', h('strong', 'Advanced: SSH access')),
    h('p.muted', 'Only needed if this person uses a terminal to log in over SSH. Most people can skip this.'),
    p.has_home ? h('p', 'Home folder: ', h('code', p.home))
      : homeSelect ? field('Home folder', homeSelect, 'SSH keys are kept in a home folder on one of your pools.')
        : h('p.notice.warn', 'An SSH key needs a home folder on a pool. Create a pool and a shared folder first.'),
    field('SSH public key', key, 'Paste the public key (the file ending in .pub). One key per line. Leave empty to remove.'),
    keyProblem,
    h('div.actions', h('button.primary', { type: 'button', onclick: action(async () => {
      keyProblem.textContent = '';
      const body = { ssh_key: key.value };
      if (homeSelect && homeSelect.value) body.home = homeSelect.value;
      if (/PRIVATE KEY/.test(key.value)) { keyProblem.textContent = 'That is a private key. Paste the public key instead.'; return; }
      await save(body, 'SSH settings saved.');
    }) }, 'Save SSH settings')));

  // Danger zone
  const danger = p.system ? null : h('section.card.pp-section.pp-danger',
    h('h2', 'Remove this person'),
    h('div.pp-setting',
      h('div', h('p.muted', p.me ? 'You can\'t remove your own account while you are using it. Ask another administrator.'
        : 'They lose their sign-in and access to shared folders. Files they saved in shared folders are kept.')),
      h('button.danger', { type: 'button', disabled: p.me, onclick: action(() => removePersonDialog(p)) }, 'Remove person')));

  mount(el,
    h('p.pp-back', link('/people', '← People')),
    h('div.page-head.pp-head',
      h('div.row', avatar(p.full_name || p.username),
        h('div', h('h1', p.full_name || p.username), h('p.muted', `Username: ${p.username}`))),
      h('div.pp-pills', personPills(p))),
    h('div.pp-grid', details, access, signIn),
    advanced, danger);
}
