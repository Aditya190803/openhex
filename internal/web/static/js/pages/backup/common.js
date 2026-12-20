// Shared bits for the Backups pages.
import { h, post, put, del, pill, link, empty, toast, action, followJob, confirmDialog, modal, field, bytes, ago, pageHead, moreList } from '../../ui.js';

export const enc = encodeURIComponent;

// Link to one folder's undo points: /backup/undo/tank/Photos
export function undoPath(folder) { return '/backup/undo/' + folder.split('/').map(enc).join('/'); }

export function baseName(id) { const i = id.lastIndexOf('/'); return i < 0 ? id : id.slice(i + 1); }

const tones = { ok: 'ok', warn: 'warn', bad: 'bad', off: 'muted', new: 'muted', running: 'muted' };
export function healthPill(health) { return pill(health.title, tones[health.level] || 'muted'); }

export const kindText = {
  buddy: 'Buddy backup', local: 'Copy to another pool', restore: 'Restore from a buddy', import: 'Bring over',
};

// "a", "a and b", "a, b and c"
export function andList(items) {
  const a = items.filter(Boolean);
  if (a.length < 2) return a.join('');
  return `${a.slice(0, -1).join(', ')} and ${a[a.length - 1]}`;
}

// "Hourly, kept 2 days + Daily, kept 4 weeks (set on tank)" -> "Hourly, kept 2 days; daily, kept 4 weeks (set on tank)"
export function scheduleText(summary) {
  const m = /^(.*?)( \(set on .+\))?$/.exec(summary || '') || [];
  const parts = (m[1] || summary || '').split(' + ').filter(Boolean)
    .map((t, i) => (i ? t.charAt(0).toLowerCase() + t.slice(1) : t));
  return parts.join('; ') + (m[2] || '');
}

// A section of a page: a plain heading (with optional buttons on its right), then its content.
export function section(title, right, ...content) {
  const r = [].concat(right || []).filter(Boolean);
  return h('section.bk-section',
    r.length ? h('div.bk-section-head', h('h2', title), h('div.bk-section-actions', r)) : h('h2', title),
    content);
}

// A link that looks like a button.
export function buttonLink(path, text, cls = '') { return link(path, h('span.button' + cls, text)); }

// Shown when there is no pool yet.
export function needPool(what) {
  return empty('Set up storage first',
    `${what} need a storage pool. Once your disks are set up you can come back here.`,
    buttonLink('/setup', 'Set up storage', '.primary'));
}

// Page header with a back link (to /backup unless title.back says otherwise).
// title may be { title, back: {href, label} }.
export function head(title, text, ...actions) {
  const t = typeof title === 'object' && title ? title : { title };
  return pageHead({ title: t.title, back: t.back || { href: '/backup', label: 'Backups' },
    text, actions, help: 'backups' });
}

export function hourSelect(name, value = 1) {
  return h('select', { name }, Array.from({ length: 24 }, (_, i) =>
    h('option', { value: String(i), selected: i === value }, `${String(i).padStart(2, '0')}:00`)));
}

export function folderChecks(folders, name = 'folders', checked = []) {
  if (!folders.length) return h('p.muted', 'There are no folders yet.');
  return h('div.bk-checks', folders.map((f) => {
    const has = f.protection && f.protection.protected;
    return h('label.bk-check',
      h('input', { type: 'checkbox', name: `${name}:${f.id}`, value: f.id, checked: checked.includes(f.id) }),
      h('span.bk-check-text', h('strong', f.is_pool ? `${f.id} (whole pool)` : f.name),
        h('span.bk-sub', `${f.id}, ${bytes(f.used)}${has ? '' : '. No undo points yet; daily ones are turned on for it.'}`)));
  }));
}

export function checkedValues(form, name = 'folders') {
  return [...form.querySelectorAll(`input[type=checkbox][name^="${name}:"]`)].filter((i) => i.checked).map((i) => i.value);
}

// Where a plan sends its copies, in words.
function placeOf(p) {
  if (p.kind === 'buddy' || p.kind === 'restore') {
    return p.connection ? `${p.connection.name}${p.connection.host ? ' (' + p.connection.host + ')' : ''}` : 'a box that is no longer paired';
  }
  return 'this NAS';
}

// What a plan does, as one sentence.
function planSentence(p) {
  const where = placeOf(p);
  const folders = andList(p.folders) || 'no folders';
  const when = p.kind === 'restore' ? '' : p.enabled ? ` ${p.when.charAt(0).toLowerCase()}${p.when.slice(1)}` : '';
  if (p.kind === 'restore') return `Copies ${folders} from ${where} into ${p.target} on this NAS.`;
  return `Copies ${folders} to ${p.target} on ${where}${when}.`
    + (p.encrypted ? ' Locked with your passphrase.' : '')
    + (!p.enabled ? ' Paused: nothing is copied until you resume.' : '');
}

// One backup plan as a row of a list, with its buttons.
export function planCard(p, refresh) {
  const runLabel = p.kind === 'restore' ? 'Copy again' : 'Back up now';
  const where = placeOf(p);
  const running = p.health.level === 'running';
  const runBtn = h('button.small', { type: 'button', disabled: !p.enabled && p.kind !== 'restore' || running,
    onclick: action(async () => {
      const reply = await post(`/api/backup/plans/${p.id}/run`);
      try {
        await followJob(reply, p.kind === 'restore' ? 'Copying your files back…' : 'Backing up…');
        toast(p.kind === 'restore' ? 'Your files are back.' : 'Backup finished.');
      } finally { refresh(); }
    }) }, runLabel);
  const pauseBtn = p.kind === 'restore' ? null : h('button.small', { type: 'button', onclick: action(async () => {
    await put(`/api/backup/plans/${p.id}`, { enabled: !p.enabled });
    toast(p.enabled ? 'Paused. Nothing is copied until you resume.' : 'Resumed.');
    refresh();
  }) }, p.enabled ? 'Pause' : 'Resume');
  const timeBtn = p.kind === 'restore' ? null : h('button.small', { type: 'button', onclick: () => timeDialog(p, refresh) }, 'Change time');
  const delBtn = h('button.small.ghost.bk-remove', { type: 'button', onclick: action(async () => {
    const ok = await confirmDialog({ title: `Remove “${p.name}”?`, danger: true, confirm: 'Remove plan',
      text: p.kind === 'restore'
        ? `The restored folder ${p.target} stays. Only this restore job is removed.`
        : `Nothing new is copied after this. The copies already at ${p.target} on ${where} stay there; delete them on that box if you no longer want them.` });
    if (!ok) return;
    await del(`/api/backup/plans/${p.id}`);
    toast('Plan removed.');
    refresh();
  }) }, 'Remove');

  let bar = null;
  if (running && p.percent) {
    bar = h('div.meter.bk-progress', { role: 'progressbar', 'aria-valuenow': Math.round(p.percent), 'aria-valuemin': 0, 'aria-valuemax': 100 }, h('span'));
    bar.firstChild.style.width = `${Math.min(100, Math.round(p.percent))}%`;
  }
  const facts = running && p.percent ? `Copying, ${Math.round(p.percent)}% done.`
    : `${p.last_good ? `Last good copy ${ago(p.last_good)}` : 'No good copy yet'}${p.size ? `, ${bytes(p.size)}` : ''}.`;

  return h('li.bk-plan' + (p.enabled || p.kind === 'restore' ? '' : '.bk-paused'),
    h('div.bk-plan-top',
      h('div.bk-plan-text',
        h('h3.bk-title', p.name),
        h('p.bk-sentence', planSentence(p)),
        h('p.bk-sub', facts)),
      h('div.bk-plan-status', healthPill(p.health))),
    p.health.warning && p.health.level !== 'off' ? h('div.notice.warn.bk-stale', h('p', p.health.warning)) : null,
    !p.health.warning && p.error ? h('div.notice.warn', h('p', `Last try: ${p.error}`)) : null,
    bar,
    h('div.bk-buttons', runBtn, pauseBtn, timeBtn, delBtn));
}

// A list of plans in one panel.
export function planList(plans, refresh, shown = 8) {
  return h('div.card.bk-list-card', moreList('ul.bk-plans', plans, (p) => planCard(p, refresh), { shown }));
}

function timeDialog(p, refresh) {
  const sel = hourSelect('hour', Number((/at (\d+):/.exec(p.when) || [])[1] || 1));
  modal({ title: 'When should it run?', body: [
    h('p.muted', 'Pick a time when the NAS is on but nobody needs the network much, like the middle of the night.'),
    field('Every night at', sel)],
  actions: [{ label: 'Save', primary: true, onclick: async () => {
    await put(`/api/backup/plans/${p.id}`, { hour: Number(sel.value) });
    toast('Time changed.');
    refresh();
  } }] });
}

// Connections (paired boxes) as a list with an unpair button.
export function connectionList(conns, refresh) {
  if (!conns.length) return h('p.bk-card-note', 'No other box is paired yet.');
  return h('ul.list.bk-rows', conns.map((c) => h('li',
    h('div.bk-row-text', h('strong', c.name),
      h('span.bk-sub', `${c.username ? c.username + '@' : ''}${c.host || 'address hidden'}${c.port && c.port !== 22 ? ':' + c.port : ''}. `
        + (c.used_by.length ? `Used by ${andList(c.used_by)}.` : 'Not used by a plan yet.'))),
    h('button.small.ghost', { type: 'button', onclick: action(async () => {
      if (c.used_by.length) { toast(`Remove ${andList(c.used_by)} first.`, 'error'); return; }
      if (!await confirmDialog({ title: `Unpair ${c.name}?`, text: 'OpenHex forgets how to reach this box. Nothing on either box is deleted.', confirm: 'Unpair' })) return;
      await del(`/api/backup/connections/${c.id}`);
      toast('Unpaired.');
      refresh();
    }) }, 'Unpair'))));
}

// pairDialog asks for the other box's address and admin sign-in, once.
// The password goes straight to TrueNAS and is cleared from the form.
export function pairDialog(done, intro) {
  const form = h('form.stack.bk-form', { autocomplete: 'off' },
    intro ? h('p.muted.bk-intro', intro) : null,
    field('Address of the other box', h('input', { name: 'url', required: true, placeholder: 'nas.example.com or 192.168.1.20', autocapitalize: 'off' }),
      'The address you use to open its web page. Over the internet, your buddy needs to forward a port to it.'),
    field('Name for it', h('input', { name: 'name', placeholder: 'Sam’s NAS' })),
    h('fieldset.bk-fieldset', h('legend', 'Sign in on that box, once'),
      h('div.bk-grid2',
        field('Admin username on that box', h('input', { name: 'admin_username', value: 'truenas_admin', autocapitalize: 'off' })),
        field('Admin password on that box', h('input', { name: 'password', type: 'password', autocomplete: 'new-password' }))),
      h('p.hint.bk-under', 'Used once to set up a key. OpenHex does not keep it. Your buddy can type it themselves.'),
      field('Two-factor code (if they use one)', h('input', { name: 'otp', inputmode: 'numeric', autocomplete: 'one-time-code' }))),
    h('details.bk-more', h('summary', 'More options'),
      h('div.bk-more-body',
        field('One-time pairing token instead of a password', h('input', { name: 'token', autocomplete: 'off' }),
          'An authentication token made on that box. Leave the password empty if you use this.'),
        field('Sign in there as', h('input', { name: 'ssh_username', placeholder: 'root', autocapitalize: 'off' }),
          'The account the backups arrive as. Leave empty for the default.'),
        h('label.check', h('input', { type: 'checkbox', name: 'verify_ssl' }), h('span', 'Check the box’s security certificate (only if it has a real one)')))));
  modal({ title: 'Pair with another box', body: form, actions: [{ label: 'Pair', primary: true, onclick: async () => {
    const d = Object.fromEntries([...form.querySelectorAll('[name]')].map((i) => [i.name, i.type === 'checkbox' ? i.checked : i.value.trim()]));
    form.querySelector('[name=password]').value = '';
    form.querySelector('[name=token]').value = '';
    const conn = await post('/api/backup/connections/pair', d);
    toast(`Paired with ${conn.name}.`);
    done(conn);
  } }] });
}

// keyDialog makes a key on this NAS and pairs with a box that has it.
export async function keyDialog(done, purpose = 'backups') {
  const kp = await post('/api/backup/connections/keypair', {});
  const key = h('textarea.bk-key', { readonly: true, rows: 4, 'aria-label': 'Public key' });
  key.value = kp.public_key;
  const copy = h('button.small', { type: 'button', onclick: action(async () => {
    await navigator.clipboard.writeText(kp.public_key); toast('Key copied.');
  }) }, 'Copy key');
  const form = h('form.stack.bk-form', { autocomplete: 'off' },
    h('ol.bk-steps',
      h('li', 'Send this key to the other side. It is safe to share: it only lets this NAS in, nobody else.'),
      purpose === 'backups'
        ? h('li', 'Your buddy opens Backups, then Be someone’s buddy, in their OpenHex and adds you with this key. They tell you the username they made.')
        : h('li', 'On the computer, add the key to the ~/.ssh/authorized_keys file of the account you copy from.'),
      h('li', 'Fill in the address and username below.')),
    h('div.bk-keybox', h('div.bk-keybox-head', h('span.bk-label', 'This NAS’s public key'), copy), key),
    h('div.bk-grid-host',
      field('Address of the other box', h('input', { name: 'host', required: true, autocapitalize: 'off' })),
      field('Port', h('input', { name: 'port', type: 'number', value: '22', min: 1, max: 65535 }))),
    h('div.bk-grid2',
      field('Username there', h('input', { name: 'username', required: true, autocapitalize: 'off' })),
      field('Name for it', h('input', { name: 'name', placeholder: 'Sam’s NAS' }))));
  modal({ title: 'Pair using a key', wide: true, body: form, actions: [{ label: 'Pair', primary: true, onclick: async () => {
    const v = (n) => form.querySelector(`[name=${n}]`).value.trim();
    const conn = await post('/api/backup/connections/manual', { keypair_id: kp.id, host: v('host'), port: Number(v('port')) || 22, username: v('username'), name: v('name') });
    toast(`Paired with ${conn.name}.`);
    done(conn);
  } }] });
}
