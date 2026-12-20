// /people/person/<username>: change one person's account.
import { h, mount, get, put, field, toast, action, confirmDialog, link, pill, icon } from '../../ui.js';
import { avatar, rolePill, statusPills, accessNames, problemLine, settingRow, switchBox, cardHead, heroStats } from './common.js';
import { resetPasswordDialog, removePersonDialog } from './dialogs.js';

const enc = encodeURIComponent;
const accessIcons = { FULL: 'key-round', CHANGE: 'pencil', READ: 'eye' };
const accessTones = { FULL: 'ok', CHANGE: 'info', READ: 'muted' };

export async function renderPerson(el, ctx, username) {
  const p = await get(`/api/people/users/${enc(username)}`);
  const refresh = () => renderPerson(el, ctx, username);
  const path = `/api/people/users/${enc(p.username)}`;
  const save = async (body, msg = 'Saved.') => { await put(path, body); toast(msg); refresh(); };
  const name = p.full_name || p.username;

  // Details
  const fullName = h('input', { name: 'full_name', value: p.full_name, autocomplete: 'off' });
  const email = h('input', { name: 'email', type: 'email', value: p.email, autocomplete: 'off', placeholder: 'Optional' });
  const details = h('section.card.pp-section',
    cardHead('user', 'accent', 'Details', null, 'Their name and where alerts go.'),
    h('form.pp-form', { onsubmit: (e) => e.preventDefault() },
      h('div.pp-two',
        field('Full name', fullName),
        field('Email', email, 'Optional. Administrators get NAS alerts here.')),
      h('div.actions.pp-actions', h('button.primary', { type: 'button', onclick: action(() =>
        save({ full_name: fullName.value.trim(), email: email.value.trim() })) }, icon('save'), 'Save details'))));

  // What they can do
  const adminBox = switchBox({ checked: p.admin, disabled: p.me && p.admin, 'aria-label': 'Can manage this NAS' });
  const smbBox = switchBox({ checked: p.smb, 'aria-label': 'Can open shared folders' });
  const access = h('section.card.pp-section',
    cardHead('shield', 'violet', 'What they can do', null, 'Changes apply when you press Save.'),
    h('div.pp-settings',
      settingRow({ tag: 'label', ic: 'shield-check', tone: 'ok', title: 'Can manage this NAS',
        text: p.me && p.admin ? 'You can\'t take this away from yourself. Another administrator can.'
          : 'They can change settings, storage, apps and other people\'s accounts.',
        control: adminBox }),
      p.system ? null : settingRow({ tag: 'label', ic: 'folder-open', tone: 'teal', title: 'Can open shared folders',
        text: 'Lets them open shared folders from a computer or phone with their username and password.',
        control: smbBox })),
    h('div.actions.pp-actions', h('button.primary', { type: 'button', onclick: action(async () => {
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
    }) }, icon('check'), 'Save')));

  // Shared folders they can open
  const folderNote = (ic, text) => h('div.pp-folder-empty', h('span.tone-tile', icon(ic)), h('p.muted', text));
  const folders = h('section.card.pp-section',
    cardHead('folder-open', 'teal', 'Shared folders', link('/shares', 'Manage', icon('chevron-right')),
      p.smb && p.folders.length ? `${p.folders.length} folder${p.folders.length === 1 ? '' : 's'} open to them` : null),
    !p.smb ? folderNote('folder-lock', p.system ? 'This is TrueNAS\'s own administrator account, which is not used for shared folders. Add a person for yourself to open shared folders.'
      : 'File sharing is off, so they can\'t open shared folders.')
      : p.folders.length ? h('ul.pp-folders', p.folders.map((f) => h('li',
        h('span.pp-folder-ico', icon('folder')),
        h('div.pp-folder-text', h('strong', f.name), f.path ? h('span.muted', f.path) : null),
        h('span.pill.' + (accessTones[f.access] || 'muted') + '.pp-access-pill', icon(accessIcons[f.access] || 'eye'), accessNames[f.access] || f.access))))
        : folderNote('folder', 'No shared folders are open to them yet.'),
    h('p.hint.pp-foot-hint', 'Choose who can open each folder on the ', link('/shares', 'Shared folders'), ' page.'));

  // Sign-in
  const signIn = h('section.card.pp-section',
    cardHead('key-round', 'accent', 'Signing in'),
    h('div.pp-settings',
      settingRow({ ic: 'key', title: 'Password',
        text: p.me ? 'Change your own password under My account. It asks for your current password first.'
          : 'Set a new password if they forgot theirs. OpenHex never shows the old one.',
        control: p.me ? link('/people/me', h('span.button.small', icon('user-cog'), 'My account'))
          : h('button.small', { type: 'button', onclick: () => resetPasswordDialog(p, refresh) }, 'Set a new password') }),
      settingRow({ ic: p.locked ? 'lock' : 'lock-open', tone: p.locked ? 'bad' : '', title: p.locked ? 'Locked' : 'Lock account',
        text: p.locked ? 'They can\'t sign in or open shared folders until you unlock the account. Nothing of theirs was deleted.'
          : 'Stops them signing in and opening shared folders, without deleting anything.',
        control: p.me ? h('span.pp-note', 'You can\'t lock yourself out.')
          : h('button.small' + (p.locked ? '.primary' : '.pp-danger-soft'), { type: 'button', onclick: action(async () => {
            if (!p.locked) {
              const ok = await confirmDialog({ title: `Lock ${p.username}?`, text: `${name} won't be able to sign in or open shared folders until you unlock the account.`, confirm: 'Lock account', danger: true });
              if (!ok) return;
            }
            await save({ locked: !p.locked }, p.locked ? 'Account unlocked.' : 'Account locked.');
          }) }, icon(p.locked ? 'lock-open' : 'lock'), p.locked ? 'Unlock' : 'Lock') }),
      settingRow({ ic: 'smartphone', tone: p.twofactor ? 'ok' : '', title: 'Two-step sign-in',
        text: p.twofactor ? 'Set up: they also enter a code from their phone when signing in.'
          : 'Not set up. Each person sets this up for themselves under My account.',
        control: p.twofactor ? pill('On', 'ok') : pill('Off', 'muted') })));

  // Advanced: SSH key and home folder
  const key = h('textarea', { name: 'ssh_key', rows: 4, spellcheck: 'false', placeholder: 'ssh-ed25519 AAAA… name@computer' });
  key.value = p.ssh_key || '';
  const keyProblem = problemLine();
  const homeSelect = !p.has_home && (p.home_choices || []).length
    ? h('select', { name: 'home' }, h('option', { value: '' }, 'No home folder'),
      p.home_choices.map((c) => h('option', { value: c.path }, `${c.label} (a folder called ${p.username} is made inside)`)))
    : null;
  const advanced = h('details.card.pp-section.pp-advanced',
    h('summary',
      h('span.tone-tile', icon('terminal')),
      h('span.pp-summary-text', h('strong', 'Advanced: SSH access'),
        h('span.muted', p.ssh_key ? 'A key is set for this person.' : 'Only for people who log in from a terminal.')),
      p.ssh_key ? pill('Key set', 'info') : null,
      h('span.pp-summary-chev', icon('chevron-down'))),
    h('div.pp-advanced-body',
      h('p.muted', 'Only needed if this person uses a terminal to log in over SSH. Most people can skip this.'),
      p.has_home ? h('div.pp-home', icon('folder'), h('span', 'Home folder'), h('code', p.home))
        : homeSelect ? field('Home folder', homeSelect, 'SSH keys are kept in a home folder on one of your pools.')
          : h('div.notice.warn', h('p', 'An SSH key needs a home folder on a pool. Create a pool and a shared folder first.')),
      field('SSH public key', key, 'Paste the public key (the file ending in .pub). One key per line. Leave empty to remove.'),
      keyProblem,
      h('div.actions.pp-actions', h('button.primary', { type: 'button', onclick: action(async () => {
        keyProblem.textContent = '';
        const body = { ssh_key: key.value };
        if (homeSelect && homeSelect.value) body.home = homeSelect.value;
        if (/PRIVATE KEY/.test(key.value)) { keyProblem.textContent = 'That is a private key. Paste the public key instead.'; return; }
        await save(body, 'SSH settings saved.');
      }) }, icon('save'), 'Save SSH settings'))));

  // Danger zone
  const danger = p.system ? null : h('section.card.danger-zone.pp-section.pp-danger',
    h('div.pp-danger-row',
      h('span.tone-tile.bad', icon('trash-2')),
      h('div.pp-setting-text', h('h2', 'Remove this person'),
        h('p.muted', p.me ? 'You can\'t remove your own account while you are using it. Ask another administrator.'
          : 'They lose their sign-in and access to shared folders. Files they saved in shared folders are kept.')),
      h('button.danger', { type: 'button', disabled: p.me, onclick: action(() => removePersonDialog(p)) }, icon('trash-2'), 'Remove person')));

  const facts = [
    h('span', icon('at-sign'), p.username),
    p.email ? h('span', icon('mail'), p.email) : null,
    p.groups && p.groups.length ? h('span', icon('users-round'), p.groups.join(', ')) : null,
  ].filter(Boolean);

  const back = link('/people', icon('arrow-left'), 'People');
  back.className = 'back-link';
  mount(el,
    back,
    h('section.card.pp-hero',
      avatar(name, p.username, 'xl'),
      h('div.pp-hero-text',
        h('h1', name),
        h('p.pp-hero-facts', facts),
        h('div.pp-pills', rolePill(p), statusPills(p))),
      heroStats([
        [p.smb ? p.folders.length : 0, p.smb && p.folders.length === 1 ? 'shared folder' : 'shared folders'],
        [(p.groups || []).length, (p.groups || []).length === 1 ? 'group' : 'groups'],
        [p.twofactor ? 'On' : 'Off', 'two-step sign-in', p.twofactor ? 'ok' : 'muted'],
      ])),
    h('div.pp-cols',
      h('div.pp-col', details, access, folders),
      h('div.pp-col', signIn, advanced)),
    danger);
}
