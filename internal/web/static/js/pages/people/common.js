// Helpers shared by the people pages: tabs, username rules, password field
// with strength hint and generator, and plain labels.
import { h, link, pill, toast } from '../../ui.js';

const enc = encodeURIComponent;

export function personPath(username) { return `/people/person/${enc(username)}`; }

// Tabs across the people pages. current: 'people' | 'groups' | 'me'
export function tabs(current, canManage = true) {
  const items = [
    canManage ? ['people', '/people', 'People'] : null,
    canManage ? ['groups', '/people/groups', 'Groups'] : null,
    ['me', '/people/me', 'My account'],
  ].filter(Boolean);
  const nav = h('nav.pp-tabs', { 'aria-label': 'People sections' },
    items.map(([id, path, label]) => {
      const a = link(path, label);
      if (id === current) a.setAttribute('aria-current', 'page');
      return a;
    }));
  return nav;
}

// Initials for the round badge next to a name.
export function initials(name) {
  const parts = String(name || '?').trim().split(/\s+/).filter(Boolean);
  const letters = parts.length > 1 ? parts[0][0] + parts[parts.length - 1][0] : (parts[0] || '?').slice(0, 2);
  return letters.toUpperCase();
}

export function avatar(name) { return h('span.pp-avatar', { 'aria-hidden': 'true' }, initials(name)); }

export const accessLabels = { FULL: 'full control', CHANGE: 'can change files', READ: 'read only' };

export function personPills(p) {
  return [
    p.me ? pill('You', 'info') : null,
    p.admin ? pill(p.main_admin ? 'Main administrator' : 'Can manage this NAS', 'ok') : null,
    p.locked ? pill('Locked', 'bad') : null,
    !p.smb && !p.locked ? pill('No file sharing', 'muted') : null,
  ];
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
  if (len >= 16 || (len >= 12 && kinds >= 3)) return { tone: 'ok', text: 'Strong password.', blocking: false };
  if (len >= 12 || kinds >= 3) return { tone: 'warn', text: 'Good. A few more characters would make it stronger.', blocking: false };
  return { tone: 'warn', text: 'Weak: easy to guess. Make it longer, or mix in numbers and symbols.', blocking: false };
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
  const note = h('small.pp-generated', { hidden: true },
    'Write this password down or copy it now and give it to the person. OpenHex does not keep it and can\'t show it again.');
  const show = h('button.small', { type: 'button', 'aria-pressed': 'false', onclick: () => {
    const visible = input.type === 'text';
    input.type = visible ? 'password' : 'text';
    show.textContent = visible ? 'Show' : 'Hide';
    show.setAttribute('aria-pressed', String(!visible));
  } }, 'Show');
  const copy = h('button.small', { type: 'button', hidden: true, onclick: async () => {
    try { await navigator.clipboard.writeText(input.value); toast('Password copied.'); } catch { toast('Copying is blocked here. Select the password and copy it by hand.', 'error'); }
  } }, 'Copy');
  const gen = generate ? h('button.small', { type: 'button', onclick: () => {
    input.value = generatePassword();
    input.type = 'text';
    show.textContent = 'Hide';
    note.hidden = false;
    copy.hidden = false;
    update();
    input.select();
  } }, 'Generate one') : null;
  function update() {
    const s = strength(input.value, typeof username === 'function' ? username() : username);
    hint.textContent = s.text;
    hint.className = 'pp-strength ' + s.tone;
  }
  input.addEventListener('input', () => { note.hidden = true; copy.hidden = !input.value || input.type !== 'text'; update(); });
  update();
  const el = h('div.field.pp-password',
    h('span.label', label),
    h('div.pp-password-row', input, show, gen, copy),
    hint, note);
  return {
    el, input,
    value: () => input.value,
    problem: () => { const s = strength(input.value, typeof username === 'function' ? username() : username); return s.blocking ? s.text : ''; },
    refresh: update,
  };
}

// A line under a field that shows a problem in red.
export function problemLine() { return h('small.pp-problem', { role: 'alert' }); }
