// /people/me: my own account: password and two-step sign-in.
import { h, mount, get, post, put, del, modal, confirmDialog, toast, field, action, pill } from '../../ui.js';
import { tabs, avatar, passwordField } from './common.js';

export async function renderMe(el, ctx) {
  const me = await get('/api/people/me');
  const refresh = () => renderMe(el, ctx);
  const tf = me.twofactor || {};

  // Password
  const current = h('input', { type: 'password', name: 'current', autocomplete: 'current-password' });
  const pw = passwordField({ label: 'New password', name: 'new', username: me.username, generate: true });
  const pwForm = h('form.pp-form', { onsubmit: (e) => e.preventDefault() },
    field('Current password', current),
    pw.el,
    h('div.actions', h('button.primary', { type: 'button', onclick: action(async () => {
      if (!current.value) { toast('Enter your current password.', 'error'); return; }
      const problem = pw.problem();
      if (problem) { toast(problem, 'error'); return; }
      await post('/api/people/me/password', { current: current.value, new: pw.value() });
      current.value = ''; pw.input.value = ''; pw.refresh();
      toast('Your password was changed. Use the new one next time you sign in and to open shared folders.');
    }) }, 'Change password')));

  // Two-step sign-in
  const status = tf.configured
    ? (tf.nas_requires === false
      ? [pill('Set up', 'warn'), h('p.muted', 'Your code is set up, but this NAS does not ask for codes yet.' + (tf.can_change_policy ? ' Turn on "Ask for a code" below.' : ' An administrator can turn that on.'))]
      : [pill('On', 'ok'), h('p.muted', 'When you sign in, you also enter the 6-digit code from the authenticator app on your phone.')])
    : [pill('Off', 'muted'), h('p.muted', 'Two-step sign-in asks for a code from your phone as well as your password, so a stolen password alone is not enough.')];

  const buttons = [
    h('button' + (tf.configured ? '' : '.primary'), { type: 'button', onclick: () => setupDialog(me, refresh) },
      tf.configured ? 'Set up on a new phone' : 'Set up two-step sign-in'),
    tf.configured && tf.can_turn_off ? h('button.danger', { type: 'button', onclick: action(async () => {
      const ok = await confirmDialog({ title: 'Turn off two-step sign-in?', text: 'You will sign in with only your password. You can set it up again at any time.', confirm: 'Turn off', danger: true });
      if (!ok) return;
      await del('/api/people/me/twofactor');
      toast('Two-step sign-in is off for your account.');
      refresh();
    }) }, 'Turn off') : null,
  ];

  let policy = null;
  if (tf.can_change_policy && tf.nas_requires !== null && tf.nas_requires !== undefined) {
    const box = h('input', { type: 'checkbox', checked: tf.nas_requires, disabled: !tf.configured && !tf.nas_requires });
    policy = h('div.pp-policy',
      h('label.check', box, h('span', h('strong', 'Ask for a code on this NAS'), h('br'),
        h('span.muted', 'Everyone who has set up two-step sign-in must enter a code. People who have not set it up still sign in with only their password.'))),
      !tf.configured && !tf.nas_requires ? h('p.hint', 'Set it up for your own account first.') : null,
      h('button.small', { type: 'button', onclick: action(async () => {
        if (box.checked === tf.nas_requires) { toast('Nothing to change.'); return; }
        await put('/api/people/twofactor-policy', { enabled: box.checked });
        toast(box.checked ? 'This NAS now asks for codes.' : 'This NAS no longer asks for codes.');
        refresh();
      }) }, 'Save'));
  }

  mount(el,
    h('div.page-head', h('div.row', avatar(me.full_name || me.username),
      h('div', h('h1', 'My account'), h('p.muted', `${me.full_name || me.username} · signed in as ${me.username}`))),
    h('div.pp-pills', me.admin ? pill('Can manage this NAS', 'ok') : pill('Regular account', 'muted'))),
    tabs('me', me.admin),
    h('div.pp-grid',
      h('section.card.pp-section', h('h2', 'Change your password'),
        h('p.muted', 'This password is also the one you use to open shared folders.'), pwForm),
      h('section.card.pp-section', h('h2', 'Two-step sign-in'), h('div.pp-status', status), h('div.actions', buttons), policy)));
}

// Group the secret in blocks of four so it is easy to type into a phone.
function spaced(secret) { return secret.replace(/(.{4})/g, '$1 ').trim(); }

async function setupDialog(me, onDone) {
  const tf = me.twofactor || {};
  const ok = await confirmDialog({
    title: 'Set up two-step sign-in',
    text: (tf.configured ? 'Your current codes will stop working as soon as you continue. ' : '') +
      'Have your phone ready with an authenticator app, such as Aegis, Google Authenticator, Microsoft Authenticator or a password manager. Then press Continue.',
    confirm: 'Continue',
  });
  if (!ok) return;
  const st = await post('/api/people/me/twofactor/start');
  const code = h('input', { name: 'code', inputmode: 'numeric', autocomplete: 'one-time-code', pattern: '[0-9]*', maxlength: String(st.digits || 6) });
  const require = h('input', { type: 'checkbox', checked: true });
  const askRequire = tf.can_change_policy && tf.nas_requires === false;
  const uri = h('textarea.pp-uri', { readonly: true, rows: 3, spellcheck: 'false', 'aria-label': 'Setup link' });
  uri.value = st.uri;
  let finished = false;
  const d = modal({ title: 'Add OpenHex to your authenticator app', wide: true, closable: false, body: [
    h('ol.pp-steps',
      h('li', 'In your authenticator app, add an account and choose to enter a setup key by hand.'),
      h('li', 'Type this key (spaces don\'t matter). Choose "time based" if the app asks.',
        h('p.pp-secret', h('code', spaced(st.secret)))),
      h('li', 'On a phone, you can instead ', h('a', { href: st.uri }, 'open this setup link'), ' or copy it into the app:', uri),
      h('li', 'Enter the code the app now shows, to check it works.')),
    field('Code from the app', code),
    askRequire ? h('label.check', require, h('span', 'Also ask for codes when anyone with two-step sign-in signs in to this NAS (recommended)')) : null,
    h('p.hint', 'Keep the key somewhere safe, such as a password manager. If you lose your phone, an administrator can turn two-step sign-in off for you.'),
  ], actions: [
    { label: 'Cancel', cancel: true, onclick: async () => {
      if (finished) return true;
      if (tf.can_turn_off) {
        await del('/api/people/me/twofactor').catch(() => {});
        toast('Setup was cancelled. Two-step sign-in is off for your account.');
      } else {
        toast('Setup was not finished. Ask an administrator to check your two-step sign-in if signing in asks for a code you don\'t have.', 'error');
      }
      onDone && onDone();
      return true;
    } },
    { label: 'Check code and finish', primary: true, onclick: async () => {
      if (!code.value.trim()) { toast('Enter the code from your app.', 'error'); return false; }
      const r = await post('/api/people/me/twofactor/verify', { secret: st.secret, code: code.value.trim(), digits: st.digits, interval: st.interval, require: askRequire && require.checked });
      finished = true;
      toast(r.nas_requires === false ? 'Your app is set up. This NAS will ask for codes once an administrator turns that on.' : 'Two-step sign-in is on. You will be asked for a code next time you sign in.');
      onDone && onDone();
      return true;
    } },
  ] });
  void d;
  code.focus();
}
