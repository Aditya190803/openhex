// /people/me: my own account: password and two-step sign-in.
import { h, mount, get, post, put, del, modal, toast, field, action, badge, link, pageHead, card, list, icon } from '../../ui.js';
import { tabs, avatar, passwordField, settingRow, switchBox, personPath, roleBadge } from './common.js';

export async function renderMe(el, ctx) {
  const me = await get('/api/people/me');
  const refresh = () => renderMe(el, ctx);
  const tf = me.twofactor || {};
  const name = me.full_name || me.username;

  // Password
  const current = h('input', { type: 'password', name: 'current', autocomplete: 'current-password' });
  const pw = passwordField({ label: 'New password', name: 'new', username: me.username, generate: true });
  const pwCard = card({ title: 'Change your password', sub: 'This password is also the one you use to open shared folders.', tag: 'form', cls: 'pp-section',
    foot: h('button', { type: 'button', onclick: action(async () => {
      if (!current.value) { toast('Enter your current password.', 'error'); return; }
      const problem = pw.problem();
      if (problem) { toast(problem, 'error'); return; }
      await post('/api/people/me/password', { current: current.value, new: pw.value() });
      current.value = ''; pw.input.value = ''; pw.refresh();
      toast('Password changed. Use the new one next time you sign in and to open shared folders.');
    }) }, 'Change password') },
  h('div.pp-pw-fields', field('Current password', current), pw.el));
  pwCard.addEventListener('submit', (e) => e.preventDefault());

  // Two-step sign-in
  const state = tf.configured ? (tf.nas_requires === false ? 'partly' : 'on') : 'off';
  const status = {
    on: { badge: badge('ok', 'On'),
      text: 'When you sign in, you also enter the 6-digit code from the authenticator app on your phone.' },
    partly: { badge: badge('warn', 'Not asked for yet'),
      text: 'Your code is set up, but this NAS does not ask for codes yet.' + (tf.can_change_policy ? ' Turn on “Ask for a code on this NAS” below.' : ' An administrator can turn that on.') },
    off: { badge: badge('neutral', 'Off'),
      text: 'Only your password protects your account. Two-step sign-in also asks for a code from your phone, so a stolen password alone is not enough.' },
  }[state];

  const setup = h('button.sm' + (tf.configured ? '' : '.primary'), { type: 'button', onclick: () => setupDialog(me, refresh) },
    tf.configured ? 'Set up on a new phone' : 'Set up two-step sign-in');
  const turnOff = tf.configured && tf.can_turn_off ? h('button.sm.ghost.danger', { type: 'button', onclick: () => proveItsYou({
    title: 'Turn off two-step sign-in?',
    text: 'You will sign in with only your password. You can set it up again at any time.',
    needCode: asksForCode(tf), confirm: 'Turn off', danger: true,
    run: async (proof) => {
      await del('/api/people/me/twofactor', proof);
      toast('Two-step sign-in turned off for your account.');
      refresh();
    },
  }) }, 'Turn off') : null;

  const rows = [settingRow({ title: 'Code from your phone', text: status.text, control: status.badge })];
  let policyFoot = null;
  if (tf.can_change_policy && tf.nas_requires !== null && tf.nas_requires !== undefined) {
    const blocked = !tf.configured && !tf.nas_requires;
    const box = switchBox({ checked: tf.nas_requires, disabled: blocked, 'aria-label': 'Ask for a code on this NAS' });
    rows.push(settingRow({ tag: 'label', title: 'Ask for a code on this NAS',
      text: 'For everyone on this NAS: people who have set up two-step sign-in must enter a code. People who have not still sign in with only their password.'
        + (blocked ? ' Set it up for your own account first.' : ''),
      control: box }));
    if (!blocked) {
      policyFoot = h('button.sm', { type: 'button', onclick: action(async () => {
        if (box.checked === tf.nas_requires) { toast('Nothing to change.'); return; }
        await put('/api/people/twofactor-policy', { enabled: box.checked });
        toast(box.checked ? 'This NAS now asks for codes.' : 'This NAS no longer asks for codes.');
        refresh();
      }) }, 'Save');
    }
  }
  const tfCard = card({ title: 'Two-step sign-in', cls: 'pp-section',
    foot: [turnOff, h('span.grow'), policyFoot, setup] }, list(rows));

  mount(el,
    pageHead({
      title: 'My account', media: avatar(name, me.username, 'lg'), help: 'people',
      badges: [roleBadge(me)],
      text: `${name}, signed in as ${me.username}.`,
      actions: me.admin ? [link(personPath(me.username), h('span.button', icon('pencil'), 'Name, email and SSH key'))] : [],
    }),
    tabs('me', me.admin),
    h('div.pp-me', pwCard, tfCard));
}

// Group the secret in blocks of four so it is easy to type into a phone.
function spaced(secret) { return secret.replace(/(.{4})/g, '$1 ').trim(); }

async function copyText(text, what) {
  try { await navigator.clipboard.writeText(text); toast(`${what} copied.`); } catch { toast(`Copying is blocked here. Select the ${what.toLowerCase()} and copy it by hand.`, 'error'); }
}

// Signing in asks this account for a code when it has two-step sign-in and
// the NAS asks for codes.
function asksForCode(tf) { return !!tf.configured && tf.nas_requires !== false; }

// proveItsYou asks for the current password (and code) before a change to
// how this account signs in, then runs it. Wrong answers keep the dialog open.
function proveItsYou({ title, text, needCode, confirm, danger = false, run }) {
  const pw = h('input', { type: 'password', name: 'current-password', autocomplete: 'current-password' });
  const code = needCode ? h('input.pp-code', { name: 'current-code', inputmode: 'numeric', autocomplete: 'one-time-code', pattern: '[0-9]*', maxlength: '8', placeholder: '000000' }) : null;
  const go = async () => {
    if (!pw.value) { toast('Enter your current password.', 'error'); pw.focus(); return false; }
    if (code && !code.value.trim()) { toast('Enter the code from your authenticator app.', 'error'); code.focus(); return false; }
    await run({ password: pw.value, code: code ? code.value.trim() : '' });
    return true;
  };
  const d = modal({ title, body: [
    h('p', text),
    h('div.pp-prove', field('Current password', pw), code ? field('Code from your app', code, 'The one you use to sign in now.') : null),
  ], actions: [{ label: confirm, primary: !danger, danger, onclick: go }] });
  for (const input of [pw, code].filter(Boolean)) {
    input.addEventListener('keydown', (e) => { if (e.key === 'Enter') { e.preventDefault(); d.el.querySelector('.actions button:last-child').click(); } });
  }
  pw.focus();
}

function setupDialog(me, onDone) {
  const tf = me.twofactor || {};
  proveItsYou({
    title: 'Set up two-step sign-in',
    text: (tf.configured ? 'Your current codes will stop working as soon as you continue. ' : '') +
      'Have your phone ready with an authenticator app, such as Aegis, Google Authenticator, Microsoft Authenticator or a password manager. To continue, enter your current password.',
    needCode: asksForCode(tf), confirm: 'Continue',
    run: async (proof) => {
      const st = await post('/api/people/me/twofactor/start', proof);
      setTimeout(() => showSecret(tf, st, onDone), 0);
    },
  });
}

function showSecret(tf, st, onDone) {
  const code = h('input.pp-code', { name: 'code', inputmode: 'numeric', autocomplete: 'one-time-code', pattern: '[0-9]*', maxlength: String(st.digits || 6), placeholder: '000000' });
  const require = h('input', { type: 'checkbox', checked: true });
  const askRequire = tf.can_change_policy && tf.nas_requires === false;
  const uri = h('textarea.pp-uri', { readonly: true, rows: 2, spellcheck: 'false', 'aria-label': 'Setup link' });
  uri.value = st.uri;
  let finished = false;
  const step = (n, title, ...body) => h('li', h('span.pp-step-num', String(n)), h('div.pp-step-body', h('strong', title), body));
  const d = modal({ title: 'Add OpenHex to your authenticator app', wide: true, closable: false, body: [
    h('ol.pp-steps',
      step(1, 'Add an account in your app', h('p.muted', 'In your authenticator app, add an account and choose to enter a setup key by hand.')),
      step(2, 'Type this setup key', h('p.muted', 'Spaces don\'t matter. Choose "time based" if the app asks.'),
        h('div.pp-secret-box',
          h('p.pp-secret', h('code', spaced(st.secret))),
          h('button.sm', { type: 'button', onclick: () => copyText(st.secret, 'Key') }, icon('copy'), 'Copy key'))),
      step(3, 'Or use the setup link', h('p.muted', 'On a phone, you can instead ', h('a', { href: st.uri }, 'open this setup link'), ' or copy it into the app:'), uri),
      step(4, 'Check that it works', h('p.muted', 'Enter the code the app now shows.'),
        h('div.pp-code-row', field('Code from the app', code)))),
    askRequire ? h('label.check.pp-require', require, h('span', h('strong', 'Also ask for codes on this NAS'), h('br'),
      h('span.pp-hint', 'When anyone with two-step sign-in signs in to this NAS. Recommended.'))) : null,
    h('p.pp-hint.pp-keep', 'Keep the key somewhere safe, such as a password manager. If you lose your phone, an administrator can turn two-step sign-in off for you.'),
  ], actions: [
    { label: 'Cancel', cancel: true, onclick: async () => {
      if (finished) return true;
      const r = await post('/api/people/me/twofactor/cancel').catch(() => ({}));
      if (r.off) toast('Setup was cancelled. Two-step sign-in is off for your account.');
      else if (r.had) toast('Setup was cancelled. Your old codes no longer work: set up two-step sign-in again before you sign out.', 'error');
      else toast('Setup was not finished. Ask an administrator to check your two-step sign-in if signing in asks for a code you don\'t have.', 'error');
      onDone && onDone();
      return true;
    } },
    { label: 'Check code and finish', primary: true, onclick: async () => {
      if (!code.value.trim()) { toast('Enter the code from your app.', 'error'); return false; }
      const r = await post('/api/people/me/twofactor/verify', { code: code.value.trim(), require: askRequire && require.checked });
      finished = true;
      toast(r.nas_requires === false ? 'Your app is set up. This NAS will ask for codes once an administrator turns that on.' : 'Two-step sign-in is on. You will be asked for a code next time you sign in.');
      onDone && onDone();
      return true;
    } },
  ] });
  void d;
  code.focus();
}
