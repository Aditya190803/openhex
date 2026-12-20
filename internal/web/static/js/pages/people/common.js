// Helpers shared by the people pages: tabs, username rules, password field
// with strength hint and generator, and plain labels.
import { h, link, pill, toast, icon } from '../../ui.js';

const enc = encodeURIComponent;

export function personPath(username) { return `/people/person/${enc(username)}`; }

// Tabs across the people pages. current: 'people' | 'groups' | 'me'
export function tabs(current, canManage = true) {
  const items = [
    canManage ? ['people', '/people', 'People', 'users'] : null,
    canManage ? ['groups', '/people/groups', 'Groups', 'users-round'] : null,
    ['me', '/people/me', 'My account', 'user-cog'],
  ].filter(Boolean);
  const nav = h('nav.tabs.pp-tabs', { 'aria-label': 'People sections' },
    items.map(([id, path, label, ic]) => {
      const a = link(path, icon(ic), label);
      if (id === current) a.setAttribute('aria-current', 'page');
      return a;
    }));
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

// Each person keeps the same colour everywhere, picked from their username.
const HUES = 6;
export function hue(key) {
  let n = 0;
  for (const ch of String(key || '')) n += ch.codePointAt(0);
  return n % HUES;
}

// avatar('Jamie Rivera', 'jamie', 'lg') -> round badge with initials.
export function avatar(name, key = name, size = '') {
  return h(`span.avatar.pp-avatar.pp-hue-${hue(key)}${size ? '.pp-avatar-' + size : ''}`, { 'aria-hidden': 'true' }, initials(name));
}

export const accessLabels = { FULL: 'full control', CHANGE: 'can change files', READ: 'read only' };
export const accessNames = { FULL: 'Full control', CHANGE: 'Can change files', READ: 'Read only' };
const accessIcons = { FULL: 'key-round', CHANGE: 'pencil', READ: 'eye' };
const accessTone = { FULL: 'full', CHANGE: 'change', READ: 'read' };

// A folder with the access someone has to it, as a small chip.
export function folderChip(f) {
  return h('li.pp-folder-chip.' + (accessTone[f.access] || 'read'), { title: f.path || f.name },
    icon('folder'), h('strong', f.name),
    h('span.pp-access', icon(accessIcons[f.access] || 'eye'), accessNames[f.access] || f.access));
}

// Big numbers for the top of a person's page.
export function heroStats(items) {
  return h('div.pp-hero-stats', items.map(([value, label, tone]) =>
    h('div.pp-hero-stat', h('span.pp-hero-num' + (tone ? '.' + tone : ''), String(value)), h('span.pp-hero-label', label))));
}

// The role a person has, as one pill.
export function rolePill(p) {
  if (p.admin) return pill(p.main_admin ? 'Main administrator' : 'Can manage this NAS', 'ok');
  return pill('Regular account', 'muted');
}

// The pills besides the role: you, locked, no file sharing.
export function statusPills(p) {
  return [
    p.me ? pill('You', 'info') : null,
    p.locked ? pill('Locked', 'bad') : null,
    !p.smb && !p.locked ? pill('No file sharing', 'muted') : null,
  ];
}

export function personPills(p) {
  return [
    p.me ? pill('You', 'info') : null,
    p.admin ? pill(p.main_admin ? 'Main administrator' : 'Can manage this NAS', 'ok') : null,
    p.locked ? pill('Locked', 'bad') : null,
    !p.smb && !p.locked ? pill('No file sharing', 'muted') : null,
  ];
}

// One line of a settings list: icon, title and description on the left, the
// control on the right. Pass tag 'label' to make the whole row toggle a box.
export function settingRow({ ic, tone = '', title, text, control, tag = 'div' }) {
  return h(`${tag}.pp-setting`,
    ic ? h('span.tone-tile.pp-setting-ico' + (tone ? '.' + tone : ''), icon(ic)) : null,
    h('span.pp-setting-text', h('strong', title), text ? h('span.pp-setting-desc', text) : null),
    control ? h('div.pp-setting-control', control) : null);
}

// A checkbox drawn as a switch.
export function switchBox(attrs) {
  return h('input.pp-switch', { type: 'checkbox', role: 'switch', ...attrs });
}

// A card title row: tone tile, heading and an optional thing on the right.
export function cardHead(ic, tone, title, right, sub) {
  return h('div.card-head',
    h('div.card-title', h('span.tone-tile.' + tone, icon(ic)),
      h('div.pp-card-titles', h('h2', title), sub ? h('p.pp-card-sub', sub) : null)),
    right || null);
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
  const note = h('div.notice.warn.pp-generated', { hidden: true },
    h('p', h('strong', 'Copy this password now. '),
      'Write it down or copy it and give it to the person. OpenHex does not keep it and can\'t show it again.'));
  const setShow = (visible) => {
    input.type = visible ? 'text' : 'password';
    show.replaceChildren(icon(visible ? 'eye-off' : 'eye'), visible ? 'Hide' : 'Show');
    show.setAttribute('aria-pressed', String(visible));
  };
  const show = h('button.small.ghost.pp-show', { type: 'button', 'aria-pressed': 'false', onclick: () => setShow(input.type !== 'text') }, icon('eye'), 'Show');
  const copy = h('button.small', { type: 'button', hidden: true, onclick: async () => {
    try { await navigator.clipboard.writeText(input.value); toast('Password copied.'); } catch { toast('Copying is blocked here. Select the password and copy it by hand.', 'error'); }
  } }, icon('copy'), 'Copy');
  const gen = generate ? h('button.small', { type: 'button', onclick: () => {
    input.value = generatePassword();
    setShow(true);
    note.hidden = false;
    copy.hidden = false;
    update();
    input.select();
  } }, icon('sparkles'), 'Generate one') : null;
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
