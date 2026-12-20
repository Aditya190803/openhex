// An installed app's live log (see internal/features/apps/logs.go): pick a
// part (container), follow new lines as they come, copy what is shown.
import { h, mount, get, card, empty, notice, toast, iconButton, action, field } from '../../ui.js';
import { enc } from './common.js';

const MAX_LINES = 3000;
const EVERY = 1500;

// logsCard(app, { start }): the Logs card for an app view ({name, title,
// state, containers}). start, when given, is a Start button for a stopped
// app. While Follow is on, new lines come every second or two and the view
// stays at the bottom unless the person scrolled up to read.
export function logsCard(a, { start = null } = {}) {
  const containers = a.containers || [];
  if (!containers.length || a.state === 'STOPPED') {
    return card({ title: 'Logs', cls: 'apps-logs' },
      empty({ icon: 'square-terminal', title: 'No logs right now' },
        a.state === 'STOPPED' ? `${a.title} is stopped, so nothing is writing to its log. Start it to see what it does.`
          : `None of the parts of ${a.title} is running, so there is no log to show yet.`,
        start));
  }
  let current = containers[0].id;
  let next = 0;
  let follow = true;
  let timer = null;
  let busy = false;
  let lineCount = 0;

  const view = h('div.apps-logview.flush', { role: 'log', tabindex: '0', 'aria-label': `Log of ${a.title}` });
  const status = h('div.apps-logs-status.flush', { role: 'status' });
  const picker = containers.length > 1 ? h('select.apps-logs-part', { 'aria-label': 'Part' },
    containers.map((c) => h('option', { value: c.id }, c.service))) : null;
  const followBox = h('input', { type: 'checkbox', checked: true });
  const followLbl = h('label.check.apps-logs-follow', followBox, h('span', 'Follow'));
  const copy = iconButton('copy', 'Copy the log', async () => {
    const text = [...view.querySelectorAll('.apps-logline')].map((l) => l.dataset.raw).join('\n');
    if (!text) return toast('There is nothing to copy yet.');
    try { await navigator.clipboard.writeText(text); toast(`Copied ${lineCount} ${lineCount === 1 ? 'line' : 'lines'}.`); } catch {
      const r = document.createRange(); r.selectNodeContents(view);
      const sel = getSelection(); sel.removeAllRanges(); sel.addRange(r);
      toast('Press Ctrl+C to copy it.');
    }
  });
  const node = card({
    title: 'Logs', cls: 'apps-logs',
    sub: containers.length > 1 ? `${a.title} runs as ${containers.length} parts. Each has its own log.` : 'What the app writes as it runs. The newest lines are at the bottom.',
    actions: [picker ? field('Part', picker) : null, followLbl, copy],
  }, view, status);
  view.append(h('div.apps-logs-wait', h('span.spinner'), 'Loading the log…'));

  const fmtTime = (iso) => {
    if (!iso) return '';
    const d = new Date(iso);
    return isNaN(d) ? '' : d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' });
  };
  const atBottom = () => view.scrollHeight - view.scrollTop - view.clientHeight < 24;
  const add = (lines, reset) => {
    if (reset) { view.replaceChildren(); lineCount = 0; }
    const wait = view.querySelector('.apps-logs-wait');
    if (wait) wait.remove();
    const stick = follow && (reset || atBottom() || lineCount === 0);
    const frag = document.createDocumentFragment();
    for (const l of lines) {
      const t = fmtTime(l.time);
      const row = h('div.apps-logline', h('span.apps-logtime', t), h('span.apps-logtext', l.text || ' '));
      row.dataset.raw = (t ? t + '  ' : '') + l.text;
      if (/\b(error|fatal|panic|exception|failed)\b/i.test(l.text)) row.classList.add('bad');
      else if (/\b(warn|warning)\b|\[WARN\]/i.test(l.text)) row.classList.add('warn');
      frag.append(row);
    }
    view.append(frag);
    lineCount += lines.length;
    while (lineCount > MAX_LINES && view.firstChild) { view.firstChild.remove(); lineCount--; }
    if (!lineCount) view.append(h('div.apps-logs-empty', 'Nothing in the log yet.'));
    else { const e = view.querySelector('.apps-logs-empty'); if (e) e.remove(); }
    if (stick) view.scrollTop = view.scrollHeight;
  };

  const schedule = () => {
    clearTimeout(timer);
    if (follow && node.isConnected) timer = setTimeout(poll, EVERY);
  };
  async function poll(reset = false) {
    if (busy) return;
    if (!node.isConnected && next) return;
    busy = true;
    try {
      const r = await get(`/api/apps/installed/${enc(a.name)}/logs?container=${enc(current)}&after=${reset ? 0 : next}`);
      if (!r.running) {
        mount(status, notice('info', `${a.title} stopped, so its log stopped too.`));
        follow = false;
        followBox.checked = false;
        return;
      }
      add(r.lines || [], reset || r.reset || !next);
      next = r.next || next;
      if (r.skipped) mount(status, notice('info', 'Older lines were left out. Copy shows what is on screen.'));
      if (r.ended) {
        follow = false;
        followBox.checked = false;
        mount(status, notice(r.error ? 'warn' : 'info', r.error ? `The log stopped: ${r.error}` : 'The log stopped. The part restarted or stopped.',
          h('button.sm', { type: 'button', onclick: action(async () => { mount(status); follow = true; followBox.checked = true; next = 0; await poll(true); }) }, 'Follow again')));
        return;
      }
    } catch (err) {
      mount(status, notice('bad', err.message));
      follow = false;
      followBox.checked = false;
      return;
    } finally {
      busy = false;
    }
    schedule();
  }

  followBox.addEventListener('change', () => {
    follow = followBox.checked;
    if (follow) { mount(status); view.scrollTop = view.scrollHeight; poll(); } else clearTimeout(timer);
  });
  if (picker) picker.addEventListener('change', () => { current = picker.value; next = 0; mount(status); follow = followBox.checked = true; poll(true); });
  queueMicrotask(() => poll(true));
  return node;
}
