// Helpers shared by the people pages: tabs, avatars, settings rows, username
// rules, password field with strength hint and generator, and plain labels.
import { h, toast, tabs as kitTabs, badge, notice, icon } from '../../ui.js';

const enc = encodeURIComponent;

// A list row that is not a link: the kit's row parts straight in the <li>
// (listRow without href nests a second padded row).
export function infoRow({ media, title, sub, side, cls } = {}) {
  return h('li' + (cls ? '.' + cls.split(/\s+/).join('.') : ''),
    media ? h('span.list-media', typeof media === 'string' ? icon(media) : media) : null,
    h('span.list-text', h('span.list-title', title), sub ? h('span.list-sub', sub) : null),
    [].concat(side || []).filter(Boolean).length ? h('span.list-side', side) : null);
}

export function personPath(username) { return `/people/person/${enc(username)}`; }

// Tabs across the people pages. current: 'people' | 'groups' | 'me'
export function tabs(current, canManage = true, counts = {}) {
  const items = [
    canManage ? { id: 'people', href: '/people', label: 'People', count: counts.people } : null,
    canManage ? { id: 'groups', href: '/people/groups', label: 'Groups', count: counts.groups } : null,
    { id: 'me', href: '/people/me', label: 'My account' },
  ].filter(Boolean);
  const cur = (items.find((i) => i.id === current) || {}).href;
  const nav = kitTabs(items, cur, { label: 'People sections' });
  nav.classList.add('pp-tabs');
  return nav;
}

// Initials for the round badge next to a name.
export function initials(name) {
  // Letters only: "External accountant (seasonal)" is EA, not E(.
  const parts = String(name || '?').trim().split(/\s+/).map((w) => w.replace(/[^\p{L}\p{N}]/gu, '')).filter(Boolean);
  const first = (w) => Array.from(w)[0];
  const letters = parts.length > 1 ? first(parts[0]) + first(parts[parts.length - 1]) : Array.from(parts[0] || '?').slice(0, 2).join('');
  return letters.toUpperCase();
}

// One of eight tints, always the same for the same username.
function tint(key) {
  let n = 0;
  for (const ch of String(key || '')) n = (n * 31 + ch.codePointAt(0)) >>> 0;
  return n % 8;
}

// avatar('Jamie Rivera', 'jamie', 'lg') -> initials on a tinted circle picked by the username.
export function avatar(name, key = name, size = '') {
  return h(`span.avatar.pp-avatar.pp-t${tint(key)}${size ? '.pp-avatar-' + size : ''}`, { 'aria-hidden': 'true' }, initials(name));
}

export const accessNames = { FULL: 'Full control', CHANGE: 'Can change files', READ: 'Read only' };

// "a", "a and b", "a, b and c"
export function andList(items) {
  const a = items.filter(Boolean);
  if (a.length < 2) return a.join('');
  return `${a.slice(0, -1).join(', ')} and ${a[a.length - 1]}`;
}

// What a person is, in words.
export function roleText(p) {
  if (p.admin) return p.main_admin ? 'Main administrator' : 'Administrator';
  return 'Regular account';
}

// The role as a badge: administrators stand out, everyone else is plain.
export function roleBadge(p) {
  return badge(p.admin ? 'accent' : 'neutral', p.admin ? (p.main_admin ? 'Main administrator' : 'Administrator') : 'Member');
}

// Which shared folders someone can open, as one short sentence.
export function folderSentence(p, sharesKnown = true) {
  if (!sharesKnown) return 'Not known';
  if (p.locked) return 'None while locked';
  if (!p.smb) return 'File sharing is off';
  const names = (p.folders || []).map((f) => f.name);
  if (!names.length) return 'No shared folders yet';
  if (names.length <= 4) return andList(names);
  return `${names.slice(0, 3).join(', ')} and ${names.length - 3} more`;
}

// One line of a settings card: label and hint on the left, the control on
// the right. Pass tag 'label' to make the whole row toggle a box.
// Put rows in list(...) so they get the kit's row height and hairlines.
export function settingRow({ title, text, control, tag = 'div' }) {
  return h('li.pp-row', h(`${tag}.pp-set`,
    h('span.pp-set-text', h('span.pp-set-title', title), text ? h('span.pp-set-hint', text) : null),
    control ? h('span.pp-set-control', control) : null));
}

// A checkbox drawn as a switch.
export function switchBox(attrs) {
  return h('input.pp-switch', { type: 'checkbox', role: 'switch', ...attrs });
}

// ---- usernames (same rules as TrueNAS; the server checks again) ----

const accentMap = [['àáâãäåāăą', 'a'], ['æ', 'ae'], ['çćĉċč', 'c'], ['ďđð', 'd'], ['èéêëēĕėęě', 'e'], ['ĝğġģ', 'g'],
  ['ĥħ', 'h'], ['ìíîïĩīĭįı', 'i'], ['ĵ', 'j'], ['ķ', 'k'], ['ĺļľŀł', 'l'], ['ñńņňŉ', 'n'], ['òóôõöøōŏő', 'o'],
  ['œ', 'oe'], ['ŕŗř', 'r'], ['śŝşšș', 's'], ['ß', 'ss'], ['ţťŧț', 't'], ['þ', 'th'], ['ùúûüũūŭůűų', 'u'],
  ['ŵ', 'w'], ['ýÿŷ', 'y'], ['źżž', 'z']];

function asciiWord(w) {
  let out = '';
  for (const ch of w.toLowerCase()) {
    if (/[a-z0-9]/.test(ch)) out += ch;
    else { const m = accentMap.find(([from]) => from.includes(ch)); if (m) out += m[1]; }
  }
  return out;
}

// "Zoë van Dijk" -> "zoe"; tries first name, first name + initial, first.last, then numbers.
export function suggestUsername(fullName, taken) {
  const words = String(fullName || '').split(/\s+/).map(asciiWord).filter(Boolean);
  if (!words.length) return '';
  const cands = [words[0]];
  if (words.length > 1) { const last = words[words.length - 1]; cands.push(words[0] + last[0], `${words[0]}.${last}`); }
  const fixed = cands.map((c) => { c = c.slice(0, 32); return /^[0-9]/.test(c) ? 'u' + c : c; });
  const isTaken = (n) => taken.has(n.toLowerCase());
  for (const c of fixed) if (!isTaken(c)) return c;
  const base = fixed[0].slice(0, 29);
  for (let n = 2; n < 1000; n++) if (!isTaken(base + n)) return base + n;
  return '';
}

export function usernameProblem(name, taken) {
  if (!name) return 'Choose a username.';
  if (name.length > 32) return 'Keep the username to 32 characters or fewer.';
  if (/^[-.]/.test(name)) return "A username can't start with - or a dot.";
  if (/^[0-9]/.test(name)) return 'A username must start with a letter.';
  if (!/^[A-Za-z_][A-Za-z0-9_.-]*$/.test(name)) return 'Use only letters, numbers and _ . - in a username, with no spaces.';
  if (taken && taken.has(name.toLowerCase())) return `The name "${name}" is already used. Try another.`;
  return '';
}

// ---- passwords ----

const common = new Set(['password', 'password1', 'password123', '12345678', '123456789', '1234567890', 'qwertyuiop',
  'qwerty123', 'iloveyou', '11111111', 'truenas', 'truenas123', 'openhex', 'letmein1', 'welcome1', 'admin123',
  'changeme', 'abc12345', '00000000', 'football']);

// A plain-language strength hint: {tone: bad|warn|ok, text, blocking}
export function strength(pw, username = '') {
  if (!pw) return { tone: 'muted', text: 'Use at least 8 characters. Longer is better: a short sentence is easy to remember and hard to guess.', blocking: true };
  if ([...pw].length < 8) return { tone: 'bad', text: `Too short: ${8 - [...pw].length} more character${8 - [...pw].length === 1 ? '' : 's'} needed.`, blocking: true };
  if (pw.trim() !== pw) return { tone: 'bad', text: "It can't start or end with a space.", blocking: true };
  if (common.has(pw.toLowerCase())) return { tone: 'bad', text: 'This is one of the first passwords people try when guessing.', blocking: true };
  if (username && pw.toLowerCase() === username.toLowerCase()) return { tone: 'bad', text: "It can't be the same as the username.", blocking: true };
  const kinds = [/[a-z]/, /[A-Z]/, /[0-9]/, /[^A-Za-z0-9]/].filter((r) => r.test(pw)).length;
  const len = [...pw].length;
  if (len >= 16 || (len >= 12 && kinds >= 3)) return { tone: 'ok', text: 'Strong password.', blocking: false, level: 4 };
  if (len >= 12 || kinds >= 3) return { tone: 'warn', text: 'Good. A few more characters would make it stronger.', blocking: false, level: 3 };
  return { tone: 'warn', text: 'Weak: easy to guess. Make it longer, or mix in numbers and symbols.', blocking: false, level: 2 };
}

const alphabet = 'abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789';

// A random password made in the browser. It never goes anywhere but TrueNAS.
export function generatePassword(groups = 4, size = 5) {
  const out = [];
  const buf = new Uint8Array(1);
  for (let g = 0; g < groups; g++) {
    let part = '';
    while (part.length < size) {
      crypto.getRandomValues(buf);
      if (buf[0] < 256 - (256 % alphabet.length)) part += alphabet[buf[0] % alphabet.length];
    }
    out.push(part);
  }
  return out.join('-');
}

// A password input with show/hide, "Generate one", copy and a strength hint.
// Returns {el, input, value(), problem()}.
export function passwordField({ label = 'Password', name = 'password', username = () => '', autocomplete = 'new-password', generate = true } = {}) {
  const input = h('input', { type: 'password', name, autocomplete, spellcheck: 'false', autocapitalize: 'off' });
  const hint = h('small.pp-strength', { 'aria-live': 'polite' });
  const bar = h('div.pp-strength-bar', { 'aria-hidden': 'true' }, h('span'), h('span'), h('span'), h('span'));
  const note = notice('warn', 'Copy this password now and give it to the person. OpenHex does not keep it and can\'t show it again.');
  note.classList.add('pp-generated');
  note.hidden = true;
  const setShow = (visible) => {
    input.type = visible ? 'text' : 'password';
    show.textContent = visible ? 'Hide' : 'Show';
    show.setAttribute('aria-pressed', String(visible));
  };
  const show = h('button.sm.ghost.pp-show', { type: 'button', 'aria-pressed': 'false', onclick: () => setShow(input.type !== 'text') }, 'Show');
  const copy = h('button', { type: 'button', hidden: true, onclick: async () => {
    try { await navigator.clipboard.writeText(input.value); toast('Password copied.'); } catch { toast('Copying is blocked here. Select the password and copy it by hand.', 'error'); }
  } }, 'Copy');
  const gen = generate ? h('button', { type: 'button', onclick: () => {
    input.value = generatePassword();
    setShow(true);
    note.hidden = false;
    copy.hidden = false;
    update();
    input.select();
  } }, 'Generate one') : null;
  function update() {
    const s = strength(input.value, typeof username === 'function' ? username() : username);
    hint.textContent = s.text;
    hint.className = 'pp-strength ' + s.tone;
    const level = s.level || (input.value ? 1 : 0);
    bar.className = `pp-strength-bar ${s.tone} level-${level}`;
  }
  input.addEventListener('input', () => { note.hidden = true; copy.hidden = !input.value || input.type !== 'text'; update(); });
  update();
  const el = h('div.field.pp-password',
    h('span.label', label),
    h('div.pp-password-row', h('div.pp-password-box', input, show), gen, copy),
    bar, hint, note);
  return {
    el, input,
    value: () => input.value,
    problem: () => { const s = strength(input.value, typeof username === 'function' ? username() : username); return s.blocking ? s.text : ''; },
    refresh: update,
  };
}

// A line under a field that shows a problem in red.
export function problemLine() { return h('small.pp-problem', { role: 'alert' }); }
