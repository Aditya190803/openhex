// Encrypted pools and folders, owned by the storage feature. Used by the
// setup wizard (the "Encrypt this pool" choice), the pool page (the
// Encryption card and the locked notice) and the shared-folder pages.
//
//   GET  /api/storage/encryption                 every encryption root and its lock
//   GET  /api/storage/encryption/summary?dataset what unlocking needs, and what comes back
//   POST /api/storage/encryption/unlock|lock     jobs
//   GET  /api/storage/encryption/key?dataset     the key file TrueNAS holds
//   POST /api/storage/encryption/key             change the passphrase or key (job)
//   GET  /api/storage/encryption/new-key         a random key, offered as a file first
import { h, get, post, modal, toast, action, followJob, field, notice, badge, icon, card, list, iconButton } from '../../ui.js';

const enc = encodeURIComponent;
export const MIN_PASSPHRASE = 8;
const names = (xs) => (xs.length <= 1 ? xs.join('') : `${xs.slice(0, -1).join(', ')} and ${xs[xs.length - 1]}`);
const short = (id) => id.split('/').pop();

// ---- key files ----

// The key file is TrueNAS's own format, so it also unlocks the pool in
// TrueNAS's web UI: {"<pool or folder>": "<64 hex digits>"}.
export function keyFileName(name) { return `${name.replace(/\//g, '-')}-key.json`; }

export function saveKeyFile(name, key) {
  const text = JSON.stringify({ [name]: key }, null, 2) + '\n';
  const a = h('a', { href: 'data:application/json;charset=utf-8,' + enc(text), download: keyFileName(name), hidden: true });
  document.body.append(a);
  try { a.click(); } catch { /* the browser saves it or not; the tick still asks */ }
  a.remove();
}

// A password field with a show/hide button.
function secretInput(attrs) {
  const input = h('input', { type: 'password', autocomplete: 'new-password', spellcheck: 'false', autocapitalize: 'off', ...attrs });
  const eye = iconButton('eye', 'Show the passphrase', () => {
    const show = input.type === 'password';
    input.type = show ? 'text' : 'password';
    eye.replaceChildren(icon(show ? 'eye-off' : 'eye'));
    eye.setAttribute('aria-label', show ? 'Hide the passphrase' : 'Show the passphrase');
    eye.dataset.tip = eye.getAttribute('aria-label');
  }, { cls: 'enc-eye' });
  return { input, el: h('span.enc-secret', input, eye) };
}

export function passphraseProblem(p, again) {
  if (!p) return 'Type a passphrase.';
  if ([...p].length < MIN_PASSPHRASE) return `Use at least ${MIN_PASSPHRASE} characters.`;
  if (p.trim() !== p) return 'The passphrase cannot start or end with a space.';
  if (again !== undefined && p !== again) return 'The two passphrases are not the same.';
  return '';
}

// ---- the wizard's choice ----

// encryptionChoice(state) -> element. state: { on, mode: 'passphrase'|'key', passphrase, again }.
// It edits state as the person types; checkEncryption(state) says what is missing.
export function encryptionChoice(state) {
  const toggle = h('input', { type: 'checkbox', name: 'encrypt', checked: !!state.on });
  const pass = secretInput({ name: 'enc_passphrase', value: state.passphrase || '', 'aria-describedby': 'enc-pass-help' });
  const again = secretInput({ name: 'enc_again', value: state.again || '' });
  const err = h('p.error.enc-error', { role: 'alert' });
  pass.input.addEventListener('input', () => { state.passphrase = pass.input.value; err.textContent = ''; });
  again.input.addEventListener('input', () => { state.again = again.input.value; err.textContent = ''; });

  const choices = h('div.enc-modes', { role: 'radiogroup', 'aria-label': 'How to lock the pool' },
    [['passphrase', 'lock-keyhole', 'A passphrase', 'You type it to unlock the pool after every restart of the NAS. Nothing is stored on the NAS.'],
      ['key', 'key-round', 'A key file', 'TrueNAS keeps the key and unlocks the pool by itself at start-up. You keep a copy of the file in case the NAS fails.']]
      .map(([value, ic, title, text]) => h('label.choice.enc-mode',
        h('input', { type: 'radio', name: 'enc_mode', value, checked: (state.mode || 'passphrase') === value }),
        h('span.enc-mode-ico', icon(ic)),
        h('span.enc-mode-text', h('strong', title), h('span', text)))));
  const passFields = h('div.enc-pass',
    h('label.field', h('span.label', 'Passphrase'), pass.el,
      h('small.muted#enc-pass-help', `At least ${MIN_PASSPHRASE} characters. A short sentence is easy to remember and hard to guess.`)),
    h('label.field', h('span.label', 'Type it again'), again.el));
  const keyText = h('p.enc-note', icon('download'), h('span', 'OpenHex makes a random key when you create the pool and has you download it first.'));
  const body = h('div.enc-body',
    choices, passFields, keyText,
    notice('warn', [h('strong', 'Without the passphrase or key file, the files are gone. '),
      'Nobody can read them: not you, not TrueNAS, not OpenHex. There is no reset.']),
    err);
  const paint = () => {
    body.hidden = !state.on;
    const key = state.mode === 'key';
    passFields.hidden = key;
    keyText.hidden = !key;
  };
  toggle.addEventListener('change', () => { state.on = toggle.checked; err.textContent = ''; paint(); });
  choices.addEventListener('change', (e) => { if (e.target.name === 'enc_mode') { state.mode = e.target.value; err.textContent = ''; paint(); } });
  state.mode = state.mode || 'passphrase';
  paint();
  const el = h('section.enc-choice', { 'aria-label': 'Encryption' },
    h('label.check.enc-toggle', toggle,
      h('span.enc-toggle-text', h('strong', 'Encrypt this pool'),
        h('span.hint', 'Off by default. Encrypted disks are unreadable without a passphrase or key, for example if they are stolen.'))),
    body);
  el.showError = (m) => { err.textContent = m; };
  return el;
}

export function checkEncryption(state) {
  if (!state || !state.on) return '';
  if (state.mode === 'key') return '';
  return passphraseProblem(state.passphrase || '', state.again || '');
}

// saveSecretDialog({ name, mode, passphrase, key }) -> Promise<{passphrase}|{key}|null>.
// The key must be downloaded, and the person must tick that they saved it,
// before anything is made. With mode 'key' and no key, one is fetched.
export async function saveSecretDialog({ name, mode, passphrase, key, what = 'pool' }) {
  if (mode === 'key' && !key) key = (await get('/api/storage/encryption/new-key')).key;
  return new Promise((resolve) => {
    let downloaded = mode !== 'key';
    let done = false;
    const tick = h('input', { type: 'checkbox', name: 'saved' });
    const status = h('span.enc-file-state', { 'aria-live': 'polite' }, 'Not downloaded yet');
    const dl = h('button' + (mode === 'key' ? '.primary' : ''), { type: 'button', onclick: () => {
      saveKeyFile(name, key);
      downloaded = true;
      status.replaceChildren(icon('check'), 'Downloaded. Check your Downloads folder.');
      status.classList.add('ok');
      dl.classList.remove('primary');
      paint();
    } }, icon('download'), 'Download key file');
    const body = mode === 'key' ? [
      h('p', `This file unlocks ${name}. TrueNAS keeps a copy and unlocks the ${what} by itself, but if its system disk fails or you move the disks to another NAS, only this file opens the files.`),
      h('div.enc-file',
        h('span.enc-file-ico', icon('key-round')),
        h('span.enc-file-text', h('strong', keyFileName(name)), status),
        dl),
      h('label.check.enc-saved', tick, h('span', 'I saved the key file somewhere safe, away from this NAS (a password manager, a USB stick in a drawer).')),
    ] : [
      h('p', `You will type this passphrase to unlock ${name} after every restart of the NAS. It is not stored anywhere, so it cannot be looked up later.`),
      h('label.check.enc-saved', tick, h('span', 'I wrote the passphrase down or saved it in a password manager.')),
    ];
    body.push(h('p.enc-loss', icon('triangle-alert'), h('span', 'If it is lost, the files are gone for good. Nobody can reset it.')));
    const d = modal({ title: mode === 'key' ? `Save the key for ${name}` : 'Keep your passphrase safe', body, actions: [
      { label: 'Continue', primary: true, onclick: () => {
        if (!downloaded || !tick.checked) return false;
        done = true;
        resolve(mode === 'key' ? { key } : { passphrase });
        return true;
      } },
    ] });
    const go = d.el.querySelector('.actions button.primary');
    const paint = () => { go.disabled = !(downloaded && tick.checked); };
    tick.addEventListener('change', paint);
    paint();
    d.el.addEventListener('close', () => { if (!done) resolve(null); });
  });
}

// ---- reading the state ----

// encryptionRoots() -> [{name, pool, is_pool, kind, locked, folders, shares, nfs, apps}] ([] on error).
export async function encryptionRoots() {
  try { return (await get('/api/storage/encryption')).roots || []; } catch { return []; }
}

// The words for what stops while a root is locked.
export function usesText(u, { back = false } = {}) {
  const parts = [];
  const shares = (u && u.shares) || [];
  const apps = (u && u.apps) || [];
  if (shares.length) parts.push(`${shares.length === 1 ? 'shared folder' : 'shared folders'} ${names(shares)}`);
  if (u && u.nfs) parts.push(u.nfs === 1 ? 'a Linux (NFS) share' : `${u.nfs} Linux (NFS) shares`);
  if (apps.length) parts.push(apps.length === 1 ? `the app ${apps[0]}` : `${apps.length} apps (${names(apps)})`);
  if (!parts.length) return '';
  const s = names(parts);
  return back ? `${s[0].toUpperCase()}${s.slice(1)} ${parts.length === 1 && !(shares.length > 1 || apps.length > 1 || (u.nfs || 0) > 1) ? 'is' : 'are'} back.` : s;
}

// ---- unlock ----

// unlockDialog(dataset, onDone): asks for what the lock needs (a passphrase,
// a key file, or nothing when TrueNAS has the key) and unlocks the encryption
// root with everything under it.
export async function unlockDialog(dataset, onDone) {
  const s = await get(`/api/storage/encryption/summary?dataset=${enc(dataset)}`);
  if (!s.locked) {
    toast(`${s.root} is already unlocked.`);
    if (onDone) onDone();
    return;
  }
  const what = s.is_pool ? 'pool' : 'folder';
  const err = h('p.error.enc-error', { role: 'alert' });
  const state = h('p.enc-progress', { 'aria-live': 'polite', hidden: true });
  let pass = null;
  let file = null;
  let fileText = '';
  const ask = [];
  if (s.needs === 'passphrase') {
    pass = secretInput({ name: 'passphrase', autocomplete: 'current-password', 'aria-label': 'Passphrase' });
    pass.input.addEventListener('input', () => { err.textContent = ''; });
    ask.push(h('label.field', h('span.label', 'Passphrase'), pass.el));
  } else if (s.needs === 'key') {
    file = h('input', { type: 'file', name: 'key_file', accept: '.json,.txt,application/json,text/plain' });
    file.addEventListener('change', async () => {
      err.textContent = '';
      const f = file.files && file.files[0];
      fileText = f ? await f.text() : '';
    });
    ask.push(h('label.field', h('span.label', 'Key file'), file,
      h('small.muted', `The .json file you saved when you made the ${what}, or the keys file exported from TrueNAS.`)));
  } else {
    ask.push(h('p', 'TrueNAS holds the key, so no passphrase is needed.'));
  }
  const intro = dataset !== s.root
    ? `${short(dataset)} uses the lock of ${s.is_pool ? 'pool' : 'folder'} ${s.root}. Unlocking ${s.root} opens it and everything else inside.`
    : `${s.root} is locked, so its files cannot be read or changed.`;
  const uses = usesText(s.uses);
  const others = (s.children || []).filter((c) => c.locked && !c.ready);
  const body = [
    h('p', intro),
    ask,
    uses ? h('div.enc-uses', icon('lock-open'), h('span', `Unlocking it brings back ${uses}.`)) : null,
    others.length ? h('p.hint.enc-others', `${names(others.map((c) => c.name))} ${others.length === 1 ? 'has' : 'have'} a lock of ${others.length === 1 ? 'its' : 'their'} own. ${others.length === 1 ? 'It opens' : 'They open'} too if the passphrase is the same; otherwise unlock ${others.length === 1 ? 'it' : 'them'} afterwards.`) : null,
    err, state,
  ];
  let finished = false;
  const d = modal({ title: `Unlock ${s.root}`, body, actions: [
    { label: 'Unlock', primary: true, onclick: async () => {
      err.textContent = '';
      const req = { dataset: s.root };
      if (pass) {
        if (!pass.input.value) { err.textContent = 'Type the passphrase.'; pass.input.focus(); return false; }
        req.passphrase = pass.input.value;
      } else if (file) {
        if (!fileText && file.files && file.files[0]) fileText = await file.files[0].text();
        if (!fileText) { err.textContent = 'Choose the key file.'; return false; }
        req.key_file = fileText;
      }
      state.hidden = false;
      state.replaceChildren(h('span.spinner'), 'Checking…');
      let result;
      try {
        const job = await post('/api/storage/encryption/unlock', req);
        state.replaceChildren(h('span.spinner'), `Unlocking ${s.root}…`);
        result = await followJob(job, `Unlocking ${s.root}…`);
      } catch (e) {
        state.hidden = true;
        err.textContent = e.message;
        if (pass) { pass.input.select(); pass.input.focus(); }
        return false;
      }
      finished = true;
      reportUnlock(s, result);
      if (onDone) onDone();
      return true;
    } },
  ] });
  d.el.classList.add('enc-dialog');
  if (pass) setTimeout(() => pass.input.focus(), 0);
  d.el.addEventListener('close', () => { if (!finished && pass) pass.input.value = ''; });
  return d;
}

// Tell what the unlock did, in plain words.
function reportUnlock(s, result) {
  const failed = Object.entries((result && result.failed) || {});
  const back = usesText(s.uses, { back: true });
  if (!failed.length) {
    toast(`${s.root} is unlocked.${back ? ' ' + back : ''}`);
    return;
  }
  const why = (e) => (/invalid key/i.test(e || '') ? 'its passphrase is different' : /missing key/i.test(e || '') ? 'it needs its own passphrase or key' : (e || 'TrueNAS could not open it'));
  const lines = failed.map(([name, f]) => `${name} stays locked: ${why(f && f.error)}.`);
  const opened = failed.some(([name]) => name === s.root) ? '' : `${s.root} is unlocked. `;
  toast(`${opened}${lines.join(' ')} Unlock it from its own page.`, opened ? 'warn' : 'error', { duration: 12000 });
}

// ---- lock ----

// lockDialog(dataset, onDone): locks the encryption root of a dataset (only
// passphrase ones can be locked), after saying what stops.
export async function lockDialog(dataset, onDone) {
  const s = await get(`/api/storage/encryption/summary?dataset=${enc(dataset)}`);
  const what = s.is_pool ? 'pool' : 'folder';
  const uses = usesText(s.uses);
  const err = h('p.error.enc-error', { role: 'alert' });
  const body = [
    h('p', `Locking ${s.root} makes its files unreadable until someone types the passphrase again.${dataset !== s.root ? ` ${short(dataset)} uses the ${what}'s lock, so the whole ${what} locks.` : ''}`),
    uses || s.folders.length ? notice('warn', [h('strong', 'These stop until you unlock it: '),
      uses || `${s.folders.length === 1 ? 'the folder' : 'the folders'} ${names(s.folders.map(short))}`,
      '. Computers and phones lose the shared folders, and apps that keep files there stop.']) : null,
    h('p.hint', 'Make sure you have the passphrase before you lock it.'),
    err,
  ];
  let done = false;
  modal({ title: `Lock ${s.root}?`, body, actions: [
    { label: 'Lock', primary: true, onclick: async () => {
      try {
        await followJob(await post('/api/storage/encryption/lock', { dataset: s.root }), `Locking ${s.root}…`);
      } catch (e) { err.textContent = e.message; return false; }
      done = true;
      toast(`${s.root} is locked.`);
      if (onDone) onDone();
      return true;
    } },
  ] });
  return done;
}

// ---- change the passphrase or key ----

export async function changeSecretDialog(root, onDone) {
  const what = root.is_pool ? 'pool' : 'folder';
  if (root.kind === 'key') {
    const ok = await saveSecretDialog({ name: root.name, mode: 'key', what });
    if (!ok) return;
    await followJob(await post('/api/storage/encryption/key', { dataset: root.name, key: ok.key, saved: true }), 'Changing the key…');
    toast(`${root.name} has a new key. The old key file no longer opens it.`);
    if (onDone) onDone();
    return;
  }
  const pass = secretInput({ name: 'passphrase', 'aria-label': 'New passphrase' });
  const again = secretInput({ name: 'again', 'aria-label': 'Type it again' });
  const tick = h('input', { type: 'checkbox', name: 'saved' });
  const err = h('p.error.enc-error', { role: 'alert' });
  modal({ title: `Change the passphrase of ${root.name}`, body: [
    h('p', `The files stay as they are. From now on, the new passphrase unlocks the ${what}; the old one no longer does.`),
    h('label.field', h('span.label', 'New passphrase'), pass.el, h('small.muted', `At least ${MIN_PASSPHRASE} characters.`)),
    h('label.field', h('span.label', 'Type it again'), again.el),
    h('label.check.enc-saved', tick, h('span', 'I wrote the new passphrase down or saved it in a password manager.')),
    err,
  ], actions: [
    { label: 'Change passphrase', primary: true, onclick: async () => {
      const p = passphraseProblem(pass.input.value, again.input.value);
      if (p) { err.textContent = p; return false; }
      if (!tick.checked) { err.textContent = 'Tick that you saved the new passphrase. Without it the files cannot be read again.'; return false; }
      try {
        await followJob(await post('/api/storage/encryption/key', { dataset: root.name, passphrase: pass.input.value, saved: true }), 'Changing the passphrase…');
      } catch (e) { err.textContent = e.message; return false; }
      toast(`The passphrase of ${root.name} is changed.`);
      if (onDone) onDone();
      return true;
    } },
  ] });
}

// ---- pool page ----

export function lockBadge(root) {
  return root.locked ? badge('warn', 'Locked') : badge('ok', 'Unlocked');
}

// lockedNotice(root, refresh): the notice at the top of a page while a pool or folder is locked.
export function lockedNotice(root, refresh) {
  const what = root.is_pool ? 'pool' : 'folder';
  const uses = usesText(root);
  return notice('warn', [h('strong', `${root.name} is locked. `),
    uses ? `Its files are out of reach, and so are ${uses}, until you unlock it.` : `Its files are out of reach until you unlock the ${what}.`],
  h('button.sm.primary', { type: 'button', onclick: action(() => unlockDialog(root.name, refresh)) }, icon('lock-open'), 'Unlock'));
}

// encryptionFor(pool, refresh) -> { notice, card, encrypted }: the pool page's parts.
export async function encryptionFor(pool, refresh) {
  const roots = (await encryptionRoots()).filter((r) => r.pool === pool);
  const top = roots.find((r) => r.is_pool);
  if (!roots.length) return { notice: null, card: null, encrypted: false };
  // One notice per lock: a folder inside a locked pool opens with the pool.
  const locked = roots.filter((r) => r.locked && !roots.some((o) => o !== r && o.locked && r.name.startsWith(o.name + '/')));
  const rows = [];
  if (top) rows.push(...rootRows(top, refresh));
  for (const r of roots.filter((x) => !x.is_pool)) {
    rows.push(rowOf({
      media: r.locked ? 'folder-lock' : 'folder',
      title: `Folder ${short(r.name)}`,
      sub: `${r.kind === 'key' ? 'Its own key file' : 'Its own passphrase'}. ${r.locked ? 'Locked.' : 'Unlocked.'}`,
      side: [lockBadge(r), lockButton(r, refresh)],
    }));
  }
  const c = card({
    title: ['Encryption', top ? lockBadge(top) : null], label: 'Encryption', cls: 'enc-card',
    sub: top ? (top.kind === 'key' ? 'Encrypted with a key file that TrueNAS keeps.' : 'Encrypted with a passphrase.') : 'Some folders in this pool are encrypted.',
  }, list(rows));
  return { notice: locked.length ? locked.map((r) => lockedNotice(r, refresh)) : null, card: c, encrypted: !!top };
}

function rowOf({ media, title, sub, side }) {
  return h('li', h('div.list-row.enc-row', h('span.list-media', icon(media)),
    h('span.list-text', h('span.list-title', title), h('span.list-sub.wrap', sub)),
    [].concat(side || []).filter(Boolean).length ? h('span.list-side', side) : null));
}

function lockButton(r, refresh) {
  // The locked notice above holds the page's primary Unlock.
  if (r.locked) return h('button.sm', { type: 'button', onclick: action(() => unlockDialog(r.name, refresh)) }, 'Unlock');
  if (r.kind !== 'passphrase') return null;
  return h('button.sm', { type: 'button', onclick: action(() => lockDialog(r.name, refresh)) }, 'Lock');
}

function rootRows(r, refresh) {
  const rows = [];
  rows.push(rowOf({
    media: r.locked ? 'lock' : 'lock-open',
    title: r.locked ? 'Locked' : 'Unlocked',
    sub: r.locked
      ? 'Files, shared folders and apps on this pool are out of reach until you unlock it.'
      : r.kind === 'key' ? 'TrueNAS unlocks it by itself when it starts.' : 'After a restart you type the passphrase here to unlock it. You can also lock it by hand.',
    side: lockButton(r, refresh),
  }));
  if (r.kind === 'key') {
    const a = h('a.button.sm', { href: `/api/storage/encryption/key?dataset=${enc(r.name)}`, download: keyFileName(r.name) }, icon('download'), 'Download key');
    rows.push(rowOf({
      media: 'key-round', title: 'Key file',
      sub: 'Keep a copy away from the NAS. You need it if TrueNAS\'s system disk fails or you move the disks to another NAS.',
      side: r.locked ? null : a,
    }));
  }
  rows.push(rowOf({
    media: r.kind === 'key' ? 'key' : 'lock-keyhole',
    title: r.kind === 'key' ? 'Replace the key' : 'Change the passphrase',
    sub: r.kind === 'key' ? 'Makes a new key file. The old one stops working.' : 'The files stay as they are; only the passphrase changes.',
    side: h('button.sm', { type: 'button', disabled: r.locked, onclick: action(() => changeSecretDialog(r, refresh)) }, r.kind === 'key' ? 'New key' : 'Change'),
  }));
  return rows;
}
