// Shared bits for the Backups pages.
import { h, post, put, del, pill, link, empty, toast, action, followJob, confirmDialog, modal, field, bytes, ago, pageHead, moreList, icon, iconButton, openMenu, card, list, listRow, meter } from '../../ui.js';

export const enc = encodeURIComponent;

// A list row that is not a link: the kit's row parts straight in the <li>
// (listRow without href nests a second padded row).
export function infoRow({ media, title, sub, side, cls } = {}) {
  return h('li' + (cls ? '.' + cls.split(/\s+/).join('.') : ''),
    media ? h('span.list-media', typeof media === 'string' ? icon(media) : media) : null,
    h('span.list-text', h('span.list-title', title), sub ? h('span.list-sub', sub) : null),
    [].concat(side || []).filter(Boolean).length ? h('span.list-side', side) : null);
}

// Link to one folder's undo points: /backup/undo/tank/Photos
export function undoPath(folder) { return '/backup/undo/' + folder.split('/').map(enc).join('/'); }

export function baseName(id) { const i = id.lastIndexOf('/'); return i < 0 ? id : id.slice(i + 1); }

const tones = { ok: 'ok', warn: 'warn', bad: 'bad', off: 'muted', new: 'muted', running: 'info' };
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

// A card of the page: section(title, rightActions, ...content). Kept as a
// thin wrapper over the kit card so older callers read the same.
export function section(title, right, ...content) {
  return card({ title, actions: right, cls: 'bk-section' }, content);
}

// An empty state inside its own card.
export function emptyCard(opts, text, ...actions) {
  return card({ cls: 'bk-empty' }, empty(opts, text, ...actions));
}

// A link that looks like a button.
export function buttonLink(path, text, cls = '') { return link(path, h('span.button' + cls, text)); }

// Shown when there is no pool yet.
export function needPool(what) {
  return emptyCard({ icon: 'hard-drive', title: 'Set up storage first' },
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
      h('span.bk-check-text', h('span.bk-check-title', f.is_pool ? `${f.id} (whole pool)` : f.name),
        h('span.bk-check-sub', `${f.id}, ${bytes(f.used)}${has ? '' : '. No undo points yet; daily ones are turned on for it.'}`)));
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

const kindIcon = { buddy: 'users', local: 'hard-drive-download', restore: 'download', import: 'folder-input' };

// A row of a plan list: icon, name, what it does, how it went, status, one
// button and a ⋯ menu for the rest. Plans and copy jobs share it.
export function jobRow({ kind, name, sentence, facts, badge: status, warning, percent, button, menu, paused }) {
  let bar = null;
  if (percent) bar = h('div.bk-progress', meter(Math.round(percent), 100));
  const more = menu && menu.length ? iconButton('ellipsis', `More for ${name}`, (e) => openMenu(e.currentTarget, menu)) : null;
  if (more) more.setAttribute('aria-haspopup', 'menu');
  return h('li.bk-plan' + (paused ? '.bk-paused' : ''),
    h('span.list-media.bk-plan-media', icon(kindIcon[kind] || 'history')),
    h('span.list-text',
      h('span.list-title', name),
      h('span.list-sub.wrap.bk-sentence', sentence),
      facts ? h('span.bk-facts', facts) : null,
      warning ? h('span.bk-warning', icon('triangle-alert'), h('span', warning)) : null,
      bar),
    h('span.list-side.bk-plan-side', status, button, more));
}

// One backup plan as a row of a list.
export function planCard(p, refresh) {
  const runLabel = p.kind === 'restore' ? 'Copy again' : 'Back up now';
  const where = placeOf(p);
  const running = p.health.level === 'running';
  const runBtn = h('button.sm', { type: 'button', disabled: !p.enabled && p.kind !== 'restore' || running,
    onclick: action(async () => {
      const reply = await post(`/api/backup/plans/${p.id}/run`);
      try {
        await followJob(reply, p.kind === 'restore' ? 'Copying your files back…' : 'Backing up…');
        toast(p.kind === 'restore' ? 'Your files are back.' : 'Backup finished.');
      } finally { refresh(); }
    }) }, runLabel);
  const pause = async () => {
    try {
      await put(`/api/backup/plans/${p.id}`, { enabled: !p.enabled });
      toast(p.enabled ? 'Paused. Nothing is copied until you resume.' : 'Resumed.');
      refresh();
    } catch (err) { toast(err.message, 'error'); }
  };
  const remove = async () => {
    const ok = await confirmDialog({ title: `Remove “${p.name}”?`, danger: true, confirm: 'Remove plan',
      text: p.kind === 'restore'
        ? `The restored folder ${p.target} stays. Only this restore job is removed.`
        : `Nothing new is copied after this. The copies already at ${p.target} on ${where} stay there; delete them on that box if you no longer want them.` });
    if (!ok) return;
    try {
      await del(`/api/backup/plans/${p.id}`);
      toast('Plan removed.');
      refresh();
    } catch (err) { toast(err.message, 'error'); }
  };
  const menu = [
    p.kind === 'restore' ? null : { label: p.enabled ? 'Pause' : 'Resume', icon: p.enabled ? 'pause' : 'play', onclick: pause },
    p.kind === 'restore' ? null : { label: 'Change time', icon: 'clock', onclick: () => timeDialog(p, refresh) },
    p.kind === 'restore' ? null : 'sep',
    { label: 'Remove plan', icon: 'trash-2', danger: true, onclick: remove },
  ];
  const facts = running && p.percent ? `Copying, ${Math.round(p.percent)}% done`
    : `${p.last_good ? `Last good copy ${ago(p.last_good)}` : 'No good copy yet'}${p.size ? `, ${bytes(p.size)}` : ''}`;
  const warning = p.health.warning && p.health.level !== 'off' ? p.health.warning
    : p.error ? `Last try: ${p.error}` : null;
  return jobRow({ kind: p.kind, name: p.name, sentence: planSentence(p), facts, badge: healthPill(p.health), warning,
    percent: running ? p.percent : 0, button: runBtn, menu, paused: !p.enabled && p.kind !== 'restore' });
}

// The rows of a list of plans, for a card (the list runs edge to edge).
export function planRows(plans, refresh, shown = 8) {
  return moreList('ul.list.bk-plans', plans, (p) => planCard(p, refresh), { shown });
}

// A card listing plans.
export function planList(plans, refresh, shown = 8, opts = {}) {
  return card({ title: opts.title || 'Plans', sub: opts.sub, actions: opts.actions, cls: 'bk-plans-card' }, planRows(plans, refresh, shown));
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

// Connections (paired boxes) as list rows with an unpair button.
export function connectionList(conns, refresh) {
  if (!conns.length) return null;
  return list(conns.map((c) => infoRow({
    media: 'server', title: c.name, cls: 'bk-wrap-row',
    sub: `${c.username ? c.username + '@' : ''}${c.host || 'address hidden'}${c.port && c.port !== 22 ? ':' + c.port : ''}. `
      + (c.used_by.length ? `Used by ${andList(c.used_by)}.` : 'Not used by a plan yet.'),
    side: h('button.sm.ghost', { type: 'button', onclick: action(async () => {
      if (c.used_by.length) { toast(`Remove ${andList(c.used_by)} first.`, 'error'); return; }
      if (!await confirmDialog({ title: `Unpair ${c.name}?`, text: 'OpenHex forgets how to reach this box. Nothing on either box is deleted.', confirm: 'Unpair' })) return;
      await del(`/api/backup/connections/${c.id}`);
      toast('Unpaired.');
      refresh();
    }) }, 'Unpair'),
  })));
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
  const copy = h('button.sm', { type: 'button', onclick: action(async () => {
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
