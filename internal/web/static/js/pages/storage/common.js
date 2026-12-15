// Small helpers shared by the storage pages and the setup wizard.
import { h, pill, bytes, ago, link } from '../../ui.js';

const tones = { good: 'ok', attention: 'warn', failing: 'bad' };

// A pill for a verdict ({level, title}).
export function healthPill(v) {
  return pill((v && v.title) || 'Unknown', tones[v && v.level] || 'muted');
}

// Reasons as a short list, or nothing.
export function reasons(v, cls = '') {
  if (!v || !v.reasons || !v.reasons.length) return null;
  return h('ul.st-reasons' + cls, v.reasons.map((r) => h('li', r)));
}

export function temp(t) {
  return t === null || t === undefined ? '–' : `${Math.round(t)} °C`;
}

export function diskKind(type) {
  return type === 'SSD' ? 'SSD' : 'Hard drive';
}

// "4 TB hard drive" style label for a disk.
export function diskLabel(d) {
  return `${bytes(d.size)} ${diskKind(d.type).toLowerCase()}`;
}

// A small coloured chip for one disk inside a pool, linking to its page.
export function diskChip(m) {
  const name = m.disk || 'missing disk';
  const tone = tones[m.verdict && m.verdict.level] || 'muted';
  const inner = [h('span.st-dot.' + tone, { 'aria-hidden': 'true' }), name];
  const title = m.verdict ? `${name}: ${m.verdict.title}` : name;
  return m.disk ? h('span.st-chip', { title }, link(`/storage/disks/${encodeURIComponent(m.disk)}`, inner))
    : h('span.st-chip', { title }, inner);
}

export const dayNames = { 1: 'Mondays', 2: 'Tuesdays', 3: 'Wednesdays', 4: 'Thursdays', 5: 'Fridays', 6: 'Saturdays', 7: 'Sundays', 0: 'Sundays', '*': 'every day' };

export function scheduleText(s) {
  if (!s) return 'No automatic check is set up.';
  if (!s.enabled) return 'Automatic checks are turned off.';
  const hour = `${String(s.hour || '00').padStart(2, '0')}:${String(s.minute || '00').padStart(2, '0')}`;
  const day = dayNames[s.day] || `day ${s.day}`;
  return `TrueNAS looks ${day === 'every day' ? 'every day' : 'on ' + day} at ${hour} and runs a check when the last one is more than ${s.every_days} days old.`;
}

// One line about the latest integrity check of a pool.
export function checkText(p) {
  const s = p.scan;
  if (s && s.running) {
    const pct = Math.round(s.percent || 0);
    return s.kind === 'repair' ? `A replacement disk is being filled in: ${pct}% done.` : `Checking now: ${pct}% done.`;
  }
  if (p.last_check) {
    const found = s && s.kind === 'check' && s.errors ? `found ${s.errors} problem${s.errors === 1 ? '' : 's'}` : 'no problems found';
    return `Last checked ${ago(p.last_check)}, ${found}.`;
  }
  if (s && s.canceled) return 'The last check was stopped before it finished.';
  return 'Not checked yet.';
}

export function poolSpace(p) {
  return `${bytes(p.used)} used of ${bytes(p.size)}, ${bytes(p.free)} free`;
}
