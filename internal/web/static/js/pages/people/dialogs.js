// Dialogs of the people pages: add a person, set a password, groups.
import { h, post, put, del, modal, confirmDialog, toast, field, go, icon } from '../../ui.js';
import { passwordField, suggestUsername, usernameProblem, problemLine, personPath, avatar } from './common.js';

const enc = encodeURIComponent;

// Names already used by a person or a group (usernames and group names share one space).
function takenSet(data) {
  const s = new Set();
  for (const p of data.people || []) s.add(p.username.toLowerCase());
  for (const g of data.groups || []) s.add(g.name.toLowerCase());
  return s;
}

// Add a person. data is the /api/people reply.
export function addPersonDialog(data, onDone) {
  const taken = takenSet(data);
  const fullName = h('input', { name: 'full_name', autocomplete: 'off', required: true, placeholder: 'For example: Jamie Rivera' });
  const username = h('input', { name: 'username', autocomplete: 'off', spellcheck: 'false', autocapitalize: 'off', required: true });
  const userProblem = problemLine();
  let typedUsername = false;
  const pw = passwordField({ username: () => username.value.trim() });
  const email = h('input', { name: 'email', type: 'email', autocomplete: 'off', placeholder: 'Optional' });
  const admin = h('input', { type: 'checkbox', name: 'admin' });
  const smb = h('input', { type: 'checkbox', name: 'smb', checked: true });

  const checkUser = () => { userProblem.textContent = username.value ? usernameProblem(username.value.trim(), taken) : ''; };
  fullName.addEventListener('input', () => {
    if (!typedUsername) { username.value = suggestUsername(fullName.value, taken); checkUser(); pw.refresh(); }
  });
  username.addEventListener('input', () => { typedUsername = username.value !== ''; checkUser(); pw.refresh(); });

  const option = (box, ic, tone, title, text) => h('label.choice.pp-option',
    h('span.tone-tile.' + tone, icon(ic)),
    h('span.pp-option-text', h('strong', title), h('span.muted', text)),
    box);
  const form = h('form.pp-form.pp-add-form', { onsubmit: (e) => e.preventDefault() },
    h('div.pp-form-section',
      h('span.pp-eyebrow', 'Who they are'),
      h('div.pp-two',
        field('Full name', fullName),
        h('label.field', h('span.label', 'Username'), username,
          h('small.muted', 'Used to sign in and to open shared folders. Lowercase letters work best on every device.'), userProblem)),
      field('Email', email, 'Optional. Administrators get NAS alerts here.')),
    h('div.pp-form-section',
      h('span.pp-eyebrow', 'Their password'),
      pw.el),
    h('div.pp-form-section',
      h('span.pp-eyebrow', 'What they can do'),
      option(smb, 'folder-open', 'teal', 'Can open shared folders',
        'Lets them open shared folders from a computer or phone with this username and password.'),
      option(admin, 'shield-check', 'warn', 'Can manage this NAS',
        'They can change settings, storage, apps and other people\'s accounts. Only give this to people you trust completely.')));

  modal({ title: 'Add a person', body: [form], wide: true, actions: [{ label: 'Add person', primary: true, onclick: async () => {
    const problems = [
      fullName.value.trim() ? '' : 'Enter the person\'s name.',
      usernameProblem(username.value.trim(), taken),
      pw.problem(),
    ].filter(Boolean);
    if (problems.length) { toast(problems[0], 'error'); return false; }
    const name = username.value.trim();
    await post('/api/people/users', { full_name: fullName.value.trim(), username: name, password: pw.value(),
      email: email.value.trim(), admin: admin.checked, smb: smb.checked });
    toast(`${fullName.value.trim()} can now sign in as ${name}.`);
    onDone && onDone(name);
    return true;
  } }] });
  fullName.focus();
}

// Set a new password for someone else.
export function resetPasswordDialog(p, onDone, { enableSharing = false } = {}) {
  const pw = passwordField({ label: 'New password', username: p.username });
  const intro = enableSharing
    ? `To let ${p.full_name || p.username} open shared folders, TrueNAS needs a new password for them. Give it to them afterwards.`
    : `${p.full_name || p.username} will sign in with this password from now on. Their old password stops working.`;
  modal({ title: `New password for ${p.username}`, body: [h('div.pp-dialog-who', avatar(p.full_name || p.username, p.username, 'md'), h('p', intro)), pw.el], actions: [{ label: 'Set password', primary: true, onclick: async () => {
    const problem = pw.problem();
    if (problem) { toast(problem, 'error'); return false; }
    const body = { password: pw.value() };
    if (enableSharing) body.smb = true;
    await put(`/api/people/users/${enc(p.username)}`, body);
    toast(enableSharing ? 'Done. They can open shared folders with the new password.' : 'Password changed.');
    onDone && onDone();
    return true;
  } }] });
  pw.input.focus();
}

// Remove a person, after typing their username.
export async function removePersonDialog(p) {
  const ok = await confirmDialog({
    title: `Remove ${p.full_name || p.username}?`,
    text: `${p.username} will no longer be able to sign in or open shared folders. Files they saved in shared folders stay where they are. Their personal group is removed too. This can't be undone.`,
    confirm: 'Remove person', danger: true, typeToConfirm: p.username,
  });
  if (!ok) return false;
  await del(`/api/people/users/${enc(p.username)}`, { confirm: p.username, delete_group: true });
  toast(`${p.username} was removed.`);
  go('/people');
  return true;
}

// Create or change a group. g is null for a new group.
export function groupDialog(g, people, onDone) {
  const name = h('input', { name: 'name', autocomplete: 'off', value: g ? g.name : '', placeholder: 'For example: family' });
  const problem = problemLine();
  const members = new Set(g ? g.members : []);
  const boxes = people.map((p) => h('label.pp-member',
    avatar(p.full_name || p.username, p.username, 'sm'),
    h('span.pp-member-text', h('strong', p.full_name || p.username), h('span.muted', p.username)),
    h('input', { type: 'checkbox', value: p.username, checked: members.has(p.username) })));
  const count = h('span.count-badge', String(members.size));
  const form = h('form.pp-form', { onsubmit: (e) => e.preventDefault() },
    h('label.field', h('span.label', 'Group name'), name, h('small.muted', 'Letters, numbers and _ . - only, no spaces.'), problem),
    h('fieldset.pp-members', h('legend', 'Who is in this group', count),
      people.length ? h('div.pp-member-list', boxes) : h('p.muted', 'Add some people first.')));
  form.addEventListener('change', () => { count.textContent = String(form.querySelectorAll('.pp-member input:checked').length); });
  name.addEventListener('input', () => {
    const v = name.value.trim();
    problem.textContent = v && !/^[A-Za-z0-9_.][A-Za-z0-9_.-]*$/.test(v) ? 'Use only letters, numbers and _ . - with no spaces.' : '';
  });
  modal({ title: g ? `Change ${g.name}` : 'New group', body: [form], wide: true, actions: [{ label: g ? 'Save' : 'Create group', primary: true, onclick: async () => {
    const v = name.value.trim();
    if (!v) { toast('Give the group a name.', 'error'); return false; }
    const list = [...form.querySelectorAll('.pp-member input')].filter((i) => i.checked).map((i) => i.value);
    if (g) await put(`/api/people/groups/${g.id}`, { name: v, members: list });
    else await post('/api/people/groups', { name: v, members: list });
    toast(g ? 'Group saved.' : `Group ${v} created.`);
    onDone && onDone();
    return true;
  } }] });
  name.focus();
}

export async function deleteGroupDialog(g, onDone) {
  const ok = await confirmDialog({
    title: `Delete the group ${g.name}?`,
    text: 'The people in it keep their accounts. Shared folders that were open to this group will no longer be open to them through it.',
    confirm: 'Delete group', danger: true, typeToConfirm: g.name,
  });
  if (!ok) return;
  await del(`/api/people/groups/${g.id}`, { confirm: g.name });
  toast(`Group ${g.name} deleted.`);
  onDone && onDone();
}

export { personPath };
