// Small helpers shared by the storage pages and the setup wizard.
import { h, badge, notice, bytes, ago, link, icon, percent, meter, kvList } from '../../ui.js';

const tones = { good: 'ok', attention: 'warn', failing: 'bad' };
const enc = encodeURIComponent;

export function tone(v) {
  return tones[v && v.level] || 'muted';
}

// Status as the kit's badge: a dot and a word ({level, title}).
export function healthPill(v) {
  return badge(tone(v), (v && v.title) || 'Unknown');
}

// The reasons behind a verdict. A problem is the kit's notice with its fix
// button; the notes of a healthy verdict are a quiet line.
export function reasons(v, fix = null) {
  if (!v || !v.reasons || !v.reasons.length) return null;
  const t = tone(v);
  const list = v.reasons.length === 1 ? h('p', v.reasons[0]) : h('ul.st-reasons', v.reasons.map((r) => h('li', r)));
  if (t === 'ok' || t === 'muted') return h('div.st-notes', list);
  return notice(t, [h('strong', v.title + '.'), list], fix);
}

// A size as the shared formatter writes it, with the exact number of bytes on hover.
// shown lets a caller display a value nudged by addUp while the hover keeps the truth.
export function size(n, shown = n) {
  if (n === null || n === undefined || isNaN(n)) return bytes(n);
  return h('span.st-size', { title: `${Math.round(Number(n)).toLocaleString()} bytes` }, bytes(shown));
}

// The unit and display step the shared formatter uses for n, read from what it
// writes (decimal units; 4.4 TB has a step of 0.1 TB, 707 GB a step of 1 GB).
function stepOf(n) {
  let i = 0; let v = Math.abs(n);
  while (v >= 1000 && i < 5) { v /= 1000; i++; }
  const unit = 1000 ** i;
  const num = /^[^\d]*([\d.,\s\u00a0\u202f]+)/.exec(String(bytes(n))) || ['', ''];
  const dec = /[.,](\d+)\s*$/.exec(num[1].trim());
  return { unit, step: unit / 10 ** (dec ? dec[1].length : 0) };
}

// Values to show for parts of a total so that, once rounded for display, they
// add up to the total shown next to them (used + free = total).
// Parts shown more finely than the total (707 GB next to 13.2 TB) are left as
// they are; the rounding difference goes to the biggest part shown at the
// total's precision. Only the shown values change, never by more than the
// rounding of the total.
export function addUp(parts, total) {
  if (!total || parts.some((p) => !(p >= 0))) return parts;
  const { step } = stepOf(total);
  const coarse = parts.map((p) => stepOf(p).step === step);
  const out = parts.map((p, i) => (coarse[i] ? Math.round(p / step) * step : p));
  let big = -1;
  parts.forEach((p, i) => { if (coarse[i] && (big < 0 || p > parts[big])) big = i; });
  if (big < 0) return parts;
  const rest = out.reduce((a, p, i) => (i === big ? a : a + p), 0);
  const want = Math.round((Math.round(total / step) * step - rest) / step) * step;
  if (want > 0 && stepOf(want).step === step) out[big] = want;
  return out;
}

// How full something is: the kit's meter with its numbers, "707 GB of
// 13.2 TB used" over the bar on the left and "12.5 TB free" on the right.
export function capacity(used, free, total) {
  const [u, f] = addUp([used, free], total);
  const exact = total ? (used / total) * 100 : 0;
  const p = exact > 0 && exact < 1 ? 'under 1%' : `${percent(used, total)}%`;
  const bar = meter(used, total);
  bar.setAttribute('aria-label', `${p} used`);
  // A nearly empty bar still shows a sliver, so it reads as "a little" and not "nothing".
  if (exact > 0 && exact < 1) bar.firstChild.style.width = '4px';
  return h('div.meter-row.st-cap',
    h('div.meter-label',
      h('span', h('strong', size(used, u)), ' of ', size(total), ` used (${p})`),
      h('span', size(free, f), ' free')),
    bar);
}

export function temp(t) {
  return t === null || t === undefined ? '–' : `${Math.round(t)} °C`;
}

// Same limits the server uses for its verdict: from warm to hot.
const tempLimits = { HDD: [46, 55], SSD: [60, 70] };
export function tempTone(t, type) {
  if (t === null || t === undefined || t <= 0) return 'muted';
  const [warm, hot] = tempLimits[type === 'SSD' ? 'SSD' : 'HDD'];
  return t >= hot ? 'bad' : t >= warm ? 'warn' : 'ok';
}

// A ZFS state word (DEGRADED) in sentence case (Degraded).
export function stateWord(s) {
  const w = String(s || '').toLowerCase();
  return w.charAt(0).toUpperCase() + w.slice(1);
}

// Temperature as plain text; coloured only when it is too warm.
export function tempText(t, type) {
  const tt = tempTone(t, type);
  return h('span.st-temp' + (tt === 'warn' || tt === 'bad' ? '.' + tt : ''), temp(t));
}

export function diskKind(type) {
  return type === 'SSD' ? 'SSD' : 'Hard drive';
}

// "4 TB hard drive" style label for a disk.
export function diskLabel(d) {
  return `${bytes(d.size)} ${d.type === 'SSD' ? 'SSD' : 'hard drive'}`;
}

// A disk's name as a link to its page.
export function diskLink(name) {
  return link(`/storage/disks/${enc(name)}`, name);
}

// How many disks of a group hold protection rather than files.
export function parityOf(type, n) {
  const t = String(type || '').toUpperCase();
  const m = /^RAIDZ(\d)$/.exec(t);
  if (m) return Math.min(Number(m[1]), n);
  if (t === 'MIRROR') return Math.max(n - 1, 0);
  if (/^DRAID(\d)/.test(t)) return Number(/^DRAID(\d)/.exec(t)[1]);
  return 0;
}

// A small strip of blocks, one per disk: space for files, then protection, then spares.
export function layoutBar(type, n, spares = 0) {
  const p = parityOf(type, n);
  const blocks = Array.from({ length: n }, (_, i) => h('span.st-seg' + (i >= n - p ? '.prot' : '')));
  for (let i = 0; i < spares; i++) blocks.push(h('span.st-seg.spare'));
  const words = [];
  if (n) words.push(`${n - p} of ${n} disks hold files`, `${p} hold protection`);
  if (spares) words.push(`${spares} spare${spares === 1 ? '' : 's'}`);
  const label = words.join(', ');
  return h('span.st-segs', { role: 'img', 'aria-label': label, title: label ? label.charAt(0).toUpperCase() + label.slice(1) : null }, blocks);
}

// The key to the block strip: only the kinds of block that are shown.
export function layoutKey({ prot = true, spare = false } = {}) {
  const item = (cls, text) => h('span', h('span.st-key' + cls, { 'aria-hidden': 'true' }), text);
  return h('p.st-legend', item('', 'Holds files'), prot ? item('.prot', 'Holds protection') : null, spare ? item('.spare', 'Spare') : null);
}

// The name of a kind of disk group in words.
export function groupType(type) {
  const t = String(type || '').toUpperCase();
  if (t === 'STRIPE') return 'Single disks';
  if (t === 'MIRROR') return 'Mirror';
  if (t === 'SPARE') return 'Spare';
  return t;
}

export const dayNames = { 1: 'Mondays', 2: 'Tuesdays', 3: 'Wednesdays', 4: 'Thursdays', 5: 'Fridays', 6: 'Saturdays', 7: 'Sundays', 0: 'Sundays', '*': 'every day' };

function clock(s) {
  return `${String(s.hour || '00').padStart(2, '0')}:${String(s.minute || '00').padStart(2, '0')}`;
}

// How the automatic check is set up, in one sentence.
export function scheduleText(s) {
  if (!s) return 'No automatic check is set up.';
  if (!s.enabled) return 'Automatic checks are turned off.';
  const day = dayNames[s.day] || `day ${s.day}`;
  return `TrueNAS looks ${day === 'every day' ? 'every day' : 'on ' + day} at ${clock(s)} and runs a check when the last one is more than ${s.every_days} days old.`;
}

// When the next automatic check will start: the first scheduled day and hour
// after the last check has grown old enough (or from now, if never checked).
export function nextCheck(p, now = new Date()) {
  const s = p.schedule;
  if (!s || !s.enabled) return null;
  let from = now;
  if (p.last_check) {
    const due = new Date(new Date(p.last_check).getTime() + (Number(s.every_days) || 0) * 86400000);
    if (!isNaN(due.getTime()) && due > from) from = due;
  }
  const want = String(s.day) === '*' ? null : Number(s.day) % 7;
  for (let i = 0; i < 15; i++) {
    const d = new Date(from.getFullYear(), from.getMonth(), from.getDate() + i, Number(s.hour) || 0, Number(s.minute) || 0);
    if (d >= from && (want === null || d.getDay() === want)) return d;
  }
  return null;
}

// The latest integrity check of a pool, in a few words.
export function lastCheckText(p) {
  const s = p.scan;
  if (s && s.running) {
    const pct = Math.round(s.percent || 0);
    return s.kind === 'repair' ? `A replacement disk is being filled in, ${pct}% done.` : `Checking now, ${pct}% done.`;
  }
  if (p.last_check) {
    const found = s && s.kind === 'check' && s.errors ? `found ${s.errors} problem${s.errors === 1 ? '' : 's'}` : 'no problems found';
    const when = String(ago(p.last_check));
    return `${when.charAt(0).toUpperCase()}${when.slice(1)}, ${found}.`;
  }
  if (s && s.canceled) return 'Stopped before it finished.';
  return 'Not checked yet.';
}

// The next check, in a few words.
export function nextCheckText(p) {
  const s = p.schedule;
  if (!s) return 'Not scheduled.';
  if (!s.enabled) return 'None, automatic checks are off.';
  const d = nextCheck(p);
  if (!d) return scheduleText(s);
  const day = new Intl.DateTimeFormat(undefined, { weekday: 'long', day: 'numeric', month: 'long' }).format(d);
  return `${day} at ${clock(s)}.`;
}

// Last and next integrity check as label/value rows, with a bar while one runs.
export function checkFacts(p, schedule = null) {
  const running = p.scan && p.scan.running;
  return kvList([
    ['Last check', running ? h('span', lastCheckText(p), meter(p.scan.percent || 0, 100)) : lastCheckText(p)],
    // The boot drive has no schedule of its own to show.
    p.schedule !== undefined ? ['Next check', nextCheckText(p)] : null,
    schedule ? ['Schedule', schedule] : null,
  ].filter(Boolean));
}

// The same in one sentence for a card's foot: "Last checked 5 days ago, no problems found."
export function checkLine(p) {
  const s = p.scan;
  if ((s && s.running) || !p.last_check) {
    const t = lastCheckText(p);
    return s && s.running ? t : `Integrity check: ${t.charAt(0).toLowerCase()}${t.slice(1)}`;
  }
  const found = s && s.kind === 'check' && s.errors ? `found ${s.errors} problem${s.errors === 1 ? '' : 's'}` : 'no problems found';
  return `Last checked ${ago(p.last_check)}, ${found}.`;
}

// "1 more disk can fail" in plain words.
export function canFailText(n, more = true) {
  if (!n) return more ? 'No more disks can fail' : 'None';
  return `${n}${more ? ' more' : ''} disk${n === 1 ? '' : 's'}${more ? ' can fail' : ''}`;
}

// A chevron link at the end of a row.
export function goLink(path, label) {
  const a = link(path, icon('chevron-right'));
  a.className = 'button ghost icon-btn';
  a.setAttribute('aria-label', label);
  return a;
}

// A plain list of names: "sda, sdb and sdc".
export function andList(items) {
  if (items.length < 2) return items.join('');
  return `${items.slice(0, -1).join(', ')} and ${items[items.length - 1]}`;
}

// One line about how a pool is built, for under its heading.
export function poolLine(p, withSize = false) {
  const types = [...new Set(p.groups.map((g) => groupType(g.type)))];
  const n = `${p.disk_count} disk${p.disk_count === 1 ? '' : 's'}`;
  const groups = p.groups.length > 1 ? ` in ${p.groups.length} groups` : '';
  const built = types.length === 1 && types[0] === 'Single disks' ? `${n} with no protection` : `${andList(types)} with ${n}${groups}`;
  const spares = p.spares.length ? `, plus ${p.spares.length} spare${p.spares.length === 1 ? '' : 's'}` : '';
  return `${built}${spares}${withSize ? `, ${bytes(p.size)} in total` : ''}. ${canFailText(p.can_lose)}.${p.apps_pool ? ' Apps live here.' : ''}`;
}
