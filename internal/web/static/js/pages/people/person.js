// /people/person/<username>: change one person's account.
import { h, mount, get, put, field, toast, action, confirmDialog, link, badge, pageHead, moreList, card, list, notice, icon } from '../../ui.js';
import { infoRow, avatar, accessNames, problemLine, settingRow, switchBox, andList, roleBadge } from './common.js';
import { resetPasswordDialog, removePersonDialog } from './dialogs.js';

const enc = encodeURIComponent;

// One line under the name: how they sign in and which groups they are in.
function headline(p) {
  const groups = p.groups || [];
  const parts = [p.me ? `This is you, signed in as ${p.username}.` : `Signs in as ${p.username}.`];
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
  const details = card({ title: 'Details', sub: 'How this person shows up on the NAS.', cls: 'pp-section', tag: 'form',
    foot: h('button', { type: 'button', onclick: action(() =>
      save({ full_name: fullName.value.trim(), email: email.value.trim() }, 'Details saved.')) }, 'Save details') },
  h('div.pp-two',
    field('Full name', fullName),
    field('Email', email, 'Optional. Administrators get NAS alerts here.')));
  details.addEventListener('submit', (e) => e.preventDefault());

  // What they can do
  const adminBox = switchBox({ checked: p.admin, disabled: p.me && p.admin, 'aria-label': 'Can manage this NAS' });
  const smbBox = switchBox({ checked: p.smb, 'aria-label': 'Can open shared folders' });
  const access = card({ title: 'What they can do', cls: 'pp-section',
    foot: [h('span.grow', 'Changes apply when you press Save.'),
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
      }) }, 'Save')] },
  list([
    settingRow({ tag: 'label', title: 'Can manage this NAS',
      text: p.me && p.admin ? 'You can’t take this away from yourself. Another administrator can.'
        : 'They can change settings, storage, apps and other people’s accounts.',
      control: adminBox }),
    p.system ? null : settingRow({ tag: 'label', title: 'Can open shared folders',
      text: 'Lets them open shared folders from a computer or phone with their username and password.',
      control: smbBox }),
  ]));

  // Sign-in
  const lockButton = p.me ? null
    : h('button.sm', { type: 'button', onclick: action(async () => {
      if (!p.locked) {
        const ok = await confirmDialog({ title: `Lock ${p.username}?`, text: `${name} won’t be able to sign in or open shared folders until you unlock the account. Nothing of theirs is deleted.`, confirm: 'Lock account', danger: true });
        if (!ok) return;
      }
      await save({ locked: !p.locked }, p.locked ? 'Account unlocked.' : 'Account locked.');
    }) }, p.locked ? 'Unlock' : 'Lock');
  const signIn = card({ title: 'Signing in', cls: 'pp-section' },
    list([
      settingRow({ title: 'Password',
        text: p.me ? 'Change your own password under My account. It asks for your current password first.'
          : 'Set a new password if they forgot theirs. OpenHex never shows the old one.',
        control: p.me ? link('/people/me', h('span.button.sm', 'Open my account'))
          : h('button.sm', { type: 'button', onclick: () => resetPasswordDialog(p, refresh) }, 'Set a new password') }),
      settingRow({ title: p.locked ? 'Locked' : 'Lock account',
        text: p.me ? 'You can’t lock yourself out.'
          : p.locked ? 'They can’t sign in or open shared folders until you unlock the account. Nothing of theirs was deleted.'
            : 'Stops them signing in and opening shared folders, without deleting anything.',
        control: lockButton }),
      settingRow({ title: 'Two-step sign-in',
        text: p.twofactor ? 'They also enter a code from their phone when signing in.'
          : 'Each person sets this up for themselves under My account.',
        control: p.twofactor ? badge('ok', 'On') : badge('neutral', 'Off') }),
    ]));

  // Advanced: SSH key and home folder, folded away until asked for.
  const key = h('textarea', { name: 'ssh_key', rows: 4, spellcheck: 'false', placeholder: 'ssh-ed25519 AAAA… name@computer' });
  key.value = p.ssh_key || '';
  const keyProblem = problemLine();
  const homeSelect = !p.has_home && (p.home_choices || []).length
    ? h('select', { name: 'home' }, h('option', { value: '' }, 'No home folder'),
      p.home_choices.map((c) => h('option', { value: c.path }, `${c.label} (a folder called ${p.username} is made inside)`)))
    : null;
  const sshBody = h('div.card-body.pp-ssh-body', { hidden: true },
    p.has_home ? field('Home folder', h('div.pp-home', h('code', p.home)))
      : homeSelect ? field('Home folder', homeSelect, 'SSH keys are kept in a home folder on one of your pools.')
        : notice('warn', 'An SSH key needs a home folder on a pool. Create a pool and a shared folder first.'),
    field('SSH public key', key, 'Paste the public key (the file ending in .pub). One key per line. Leave empty to remove.'),
    keyProblem);
  const sshFoot = h('div.card-foot', { hidden: true }, h('button', { type: 'button', onclick: action(async () => {
    keyProblem.textContent = '';
    const body = { ssh_key: key.value };
    if (homeSelect && homeSelect.value) body.home = homeSelect.value;
    if (/PRIVATE KEY/.test(key.value)) { keyProblem.textContent = 'That is a private key. Paste the public key instead.'; return; }
    await save(body, 'SSH settings saved.');
  }) }, 'Save SSH settings'));
  const toggle = h('button.sm', { type: 'button', 'aria-expanded': 'false', onclick: () => {
    const open = sshBody.hidden;
    sshBody.hidden = !open; sshFoot.hidden = !open;
    toggle.setAttribute('aria-expanded', String(open));
    toggle.textContent = open ? 'Hide' : 'Show';
  } }, 'Show');
  const advanced = card({ title: 'Advanced: SSH access', cls: 'pp-section pp-advanced',
    sub: p.ssh_key ? 'A key is set for this person.' : 'Only for people who log in from a terminal.', actions: [toggle] }, sshBody);
  advanced.append(sshFoot);

  // Remove
  const danger = p.system ? null : card({ cls: 'pp-section danger-zone pp-remove flush' },
    list([settingRow({ title: 'Remove this person',
      text: p.me ? 'You can’t remove your own account while you are using it. Ask another administrator.'
        : 'They lose their sign-in and access to shared folders. Files they saved in shared folders are kept.',
      control: h('button.danger', { type: 'button', disabled: p.me, onclick: action(() => removePersonDialog(p)) }, 'Remove person') })]));

  // Side: the shared folders they can open, and their groups.
  const folderRow = (f) => infoRow({ media: 'folder', title: f.name, sub: f.path ? h('span.pp-path', f.path) : null,
    side: h('span.pp-access', accessNames[f.access] || f.access) });
  const foldersBody = !p.smb
    ? h('p.pp-note', p.system ? 'This is TrueNAS’s own administrator account, which is not used for shared folders. Add a person for yourself to open shared folders.'
      : 'File sharing is off, so they can’t open shared folders.')
    : p.folders.length ? moreList('ul.list.dense.pp-folders', p.folders, folderRow, { shown: 8 })
      : h('p.pp-note', 'No shared folders are open to them yet.');
  const nf = (p.folders || []).length;
  const folders = card({ title: 'Shared folders', sub: p.smb ? `${nf} ${nf === 1 ? 'folder' : 'folders'} they can open` : null, cls: 'pp-folders-card',
    foot: h('span.grow', 'Choose who opens each folder on the ', link('/shares', 'Shared folders'), ' page.') }, foldersBody);
  folders.querySelector('.card-foot').classList.add('start');

  mount(el,
    pageHead({
      title: name, media: avatar(name, p.username, 'lg'), back: { href: '/people', label: 'People' },
      badges: [roleBadge(p), p.locked ? badge('bad', 'Locked') : null], text: headline(p),
      actions: p.me ? [link('/people/me', h('span.button', icon('key-round'), 'Change my password'))] : [],
    }),
    h('div.pp-layout',
      h('div.pp-main', details, access, signIn, advanced, danger),
      h('div.pp-side', folders)));
}
