// /people/me: my own account: password and two-step sign-in.
import { h, mount, get, post, put, del, modal, confirmDialog, toast, field, action, pill, icon, link, pageHead } from '../../ui.js';
import { tabs, avatar, passwordField, cardHead, settingRow, switchBox, personPath } from './common.js';

export async function renderMe(el, ctx) {
  const me = await get('/api/people/me');
  const refresh = () => renderMe(el, ctx);
  const tf = me.twofactor || {};
  const name = me.full_name || me.username;

  // Password
  const current = h('input', { type: 'password', name: 'current', autocomplete: 'current-password' });
  const pw = passwordField({ label: 'New password', name: 'new', username: me.username, generate: true });
  const pwForm = h('form.pp-form', { onsubmit: (e) => e.preventDefault() },
    field('Current password', current),
    pw.el,
    h('div.actions.pp-actions', h('button.primary', { type: 'button', onclick: action(async () => {
      if (!current.value) { toast('Enter your current password.', 'error'); return; }
      const problem = pw.problem();
      if (problem) { toast(problem, 'error'); return; }
      await post('/api/people/me/password', { current: current.value, new: pw.value() });
      current.value = ''; pw.input.value = ''; pw.refresh();
      toast('Your password was changed. Use the new one next time you sign in and to open shared folders.');
    }) }, icon('key-round'), 'Change password')));

  // Two-step sign-in
  const state = tf.configured ? (tf.nas_requires === false ? 'partly' : 'on') : 'off';
  const status = {
    on: { tone: 'ok', ic: 'shield-check', pill: pill('On', 'ok'), title: 'Your account is protected',
      text: 'When you sign in, you also enter the 6-digit code from the authenticator app on your phone.' },
    partly: { tone: 'warn', ic: 'shield-alert', pill: pill('Set up', 'warn'), title: 'Set up, but not asked for yet',
      text: 'Your code is set up, but this NAS does not ask for codes yet.' + (tf.can_change_policy ? ' Turn on "Ask for a code" below.' : ' An administrator can turn that on.') },
    off: { tone: 'muted', ic: 'shield-off', pill: pill('Off', 'muted'), title: 'Only a password protects your account',
      text: 'Two-step sign-in asks for a code from your phone as well as your password, so a stolen password alone is not enough.' },
  }[state];

  const buttons = [
    tf.configured && tf.can_turn_off ? h('button.ghost.pp-delete', { type: 'button', onclick: action(async () => {
      const ok = await confirmDialog({ title: 'Turn off two-step sign-in?', text: 'You will sign in with only your password. You can set it up again at any time.', confirm: 'Turn off', danger: true });
      if (!ok) return;
      await del('/api/people/me/twofactor');
      toast('Two-step sign-in is off for your account.');
      refresh();
    }) }, icon('shield-off'), 'Turn off') : null,
    h('button' + (tf.configured ? '' : '.primary'), { type: 'button', onclick: () => setupDialog(me, refresh) },
      icon(tf.configured ? 'smartphone' : 'shield-check'), tf.configured ? 'Set up on a new phone' : 'Set up two-step sign-in'),
  ];

  let policy = null;
  if (tf.can_change_policy && tf.nas_requires !== null && tf.nas_requires !== undefined) {
    const box = switchBox({ checked: tf.nas_requires, disabled: !tf.configured && !tf.nas_requires, 'aria-label': 'Ask for a code on this NAS' });
    policy = h('div.pp-policy',
      h('span.pp-eyebrow', 'For everyone on this NAS'),
      h('div.pp-settings',
        settingRow({ tag: 'label', ic: 'users', title: 'Ask for a code on this NAS',
          text: 'Everyone who has set up two-step sign-in must enter a code. People who have not set it up still sign in with only their password.',
          control: box })),
      h('div.pp-policy-foot',
        !tf.configured && !tf.nas_requires ? h('p.hint', icon('info'), 'Set it up for your own account first.') : h('span'),
        h('button.small', { type: 'button', onclick: action(async () => {
          if (box.checked === tf.nas_requires) { toast('Nothing to change.'); return; }
          await put('/api/people/twofactor-policy', { enabled: box.checked });
          toast(box.checked ? 'This NAS now asks for codes.' : 'This NAS no longer asks for codes.');
          refresh();
        }) }, icon('check'), 'Save')));
  }

  mount(el,
    pageHead({ title: 'My account', icon: 'user-cog', text: 'Your own password and how you sign in.', help: 'people' }),
    tabs('me', me.admin),
    h('section.card.pp-hero.pp-hero-me',
      avatar(name, me.username, 'xl'),
      h('div.pp-hero-text',
        h('h2.pp-hero-name', name),
        h('p.pp-hero-facts', h('span', icon('at-sign'), `signed in as ${me.username}`)),
        h('div.pp-pills', me.admin ? pill('Can manage this NAS', 'ok') : pill('Regular account', 'muted'),
          tf.configured ? pill('Two-step sign-in on', 'info') : null)),
      me.admin ? link(personPath(me.username), h('span.button.pp-hero-action', icon('square-pen'), 'Name, email and SSH key')) : null),
    h('div.pp-me-grid',
      h('section.card.pp-section',
        cardHead('lock-keyhole', 'accent', 'Change your password', null, 'This password is also the one you use to open shared folders.'),
        pwForm),
      h('section.card.pp-section',
        cardHead('smartphone', 'violet', 'Two-step sign-in', status.pill),
        h('div.pp-status.' + status.tone,
          h('span.pp-status-ico', icon(status.ic)),
          h('div', h('strong', status.title), h('p.muted', status.text))),
        h('div.actions.pp-actions', buttons),
        policy)));
}

// Group the secret in blocks of four so it is easy to type into a phone.
function spaced(secret) { return secret.replace(/(.{4})/g, '$1 ').trim(); }

async function copyText(text, what) {
  try { await navigator.clipboard.writeText(text); toast(`${what} copied.`); } catch { toast(`Copying is blocked here. Select the ${what.toLowerCase()} and copy it by hand.`, 'error'); }
}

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
          h('button.small', { type: 'button', onclick: () => copyText(st.secret, 'Key') }, icon('copy'), 'Copy key'))),
      step(3, 'Or use the setup link', h('p.muted', 'On a phone, you can instead ', h('a', { href: st.uri }, 'open this setup link'), ' or copy it into the app:'), uri),
      step(4, 'Check that it works', h('p.muted', 'Enter the code the app now shows.'),
        h('div.pp-code-row', field('Code from the app', code)))),
    askRequire ? h('label.check.choice.pp-require', require, h('span', h('strong', 'Also ask for codes on this NAS'), h('br'),
      h('span.muted', 'When anyone with two-step sign-in signs in to this NAS (recommended).'))) : null,
    h('div.notice.pp-keep', h('p', 'Keep the key somewhere safe, such as a password manager. If you lose your phone, an administrator can turn two-step sign-in off for you.')),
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
