// Shared bits for the Backups pages.
import { h, post, put, del, pill, link, empty, toast, action, followJob, confirmDialog, modal, field, bytes, ago } from '../../ui.js';

export const enc = encodeURIComponent;

// Link to one folder's undo points: /backup/undo/tank/Photos
export function undoPath(folder) { return '/backup/undo/' + folder.split('/').map(enc).join('/'); }

export function baseName(id) { const i = id.lastIndexOf('/'); return i < 0 ? id : id.slice(i + 1); }

const tones = { ok: 'ok', warn: 'warn', bad: 'bad', off: 'muted', new: 'info', running: 'info' };
export function healthPill(health) { return pill(health.title, tones[health.level] || 'muted'); }

export const kindText = {
  buddy: 'Buddy backup', local: 'Copy to another pool', restore: 'Restore from a buddy', import: 'Bring over',
};

// Shown when there is no pool yet.
export function needPool(what) {
  return empty('Set up storage first',
    `${what} need a storage pool. Once your disks are set up you can come back here.`,
    link('/setup', h('span.button.primary', 'Set up storage')));
}

// Page header with a back link to /backup.
export function head(title, text, ...actions) {
  return h('div.page-head',
    h('div', h('p.bk-crumb', link('/backup', '← Backups')), h('h1', title), text ? h('p.muted', text) : null),
    actions.length ? h('div.actions', actions) : null);
}

export function hourSelect(name, value = 1) {
  return h('select', { name }, Array.from({ length: 24 }, (_, i) =>
    h('option', { value: String(i), selected: i === value }, `${String(i).padStart(2, '0')}:00`)));
}

export function folderChecks(folders, name = 'folders', checked = []) {
  if (!folders.length) return h('p.muted', 'There are no folders yet.');
  return h('div.bk-checks', folders.map((f) => h('label.check',
    h('input', { type: 'checkbox', name: `${name}:${f.id}`, value: f.id, checked: checked.includes(f.id) }),
    h('span', h('strong', f.is_pool ? `${f.id} (whole pool)` : f.name), h('br'),
      h('span.hint', `${f.id}, ${bytes(f.used)}${f.protection && f.protection.protected ? '' : ', no undo points yet'}`)))));
}

export function checkedValues(form, name = 'folders') {
  return [...form.querySelectorAll(`input[type=checkbox][name^="${name}:"]`)].filter((i) => i.checked).map((i) => i.value);
}

// One backup plan as a card, with its buttons.
export function planCard(p, refresh) {
  const lastGood = p.last_good ? `Last good copy ${ago(p.last_good)}` : 'No good copy yet';
  const runLabel = p.kind === 'restore' ? 'Copy again' : 'Back up now';
  const where = p.kind === 'buddy' || p.kind === 'restore'
    ? (p.connection ? `${p.connection.name}${p.connection.host ? ' (' + p.connection.host + ')' : ''}` : 'a box that is no longer paired')
    : 'this NAS';
  const runBtn = h('button.small.primary', { type: 'button', disabled: !p.enabled && p.kind !== 'restore' || p.health.level === 'running',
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
  const delBtn = h('button.small.danger', { type: 'button', onclick: action(async () => {
    const ok = await confirmDialog({ title: `Remove “${p.name}”?`, danger: true, confirm: 'Remove plan',
      text: p.kind === 'restore'
        ? `The restored folder ${p.target} stays. Only this restore job is removed.`
        : `Nothing new is copied after this. The copies already at ${p.target} on ${where} stay there; delete them on that box if you no longer want them.` });
    if (!ok) return;
    await del(`/api/backup/plans/${p.id}`);
    toast('Plan removed.');
    refresh();
  }) }, 'Remove');

  return h('section.card.bk-plan',
    h('div.row.spread', h('div.row', h('h3.bk-title', p.name), healthPill(p.health)), h('span.pill.muted', kindText[p.kind] || p.kind)),
    p.health.warning ? h('p.notice.warn.bk-stale', h('strong', p.health.stale ? 'Check this backup. ' : ''), p.health.warning) : null,
    !p.health.warning && p.error ? h('p.notice.warn', `Last try: ${p.error}`) : null,
    h('dl.bk-facts',
      h('dt', p.kind === 'restore' ? 'From' : 'Folders'), h('dd', p.folders.join(', ') || '–'),
      h('dt', p.kind === 'restore' ? 'Into' : 'Kept at'), h('dd', `${p.target} on ${p.kind === 'restore' ? 'this NAS' : where}`),
      h('dt', 'When'), h('dd', p.enabled || p.kind === 'restore' ? p.when : 'Paused'),
      h('dt', 'Status'), h('dd', p.health.level === 'running' && p.percent ? `Copying, ${Math.round(p.percent)}% done` : lastGood),
      h('dt', 'Size'), h('dd', bytes(p.size)),
      p.encrypted ? [h('dt', 'Locked'), h('dd', 'Yes, with your passphrase')] : null),
    h('div.row.bk-buttons', runBtn, pauseBtn, timeBtn, h('span.grow'), delBtn));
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

// Connections (paired boxes) as a list with a remove button.
export function connectionList(conns, refresh) {
  if (!conns.length) return h('p.muted', 'No other box is paired yet.');
  return h('ul.list', conns.map((c) => h('li',
    h('div.grow', h('strong', c.name), h('br'), h('span.hint', `${c.username ? c.username + '@' : ''}${c.host || 'address hidden'}${c.port && c.port !== 22 ? ':' + c.port : ''}`
      + (c.used_by.length ? `, used by ${c.used_by.join(', ')}` : ', not used yet'))),
    h('button.small', { type: 'button', onclick: action(async () => {
      if (c.used_by.length) { toast(`Remove ${c.used_by.join(', ')} first.`, 'error'); return; }
      if (!await confirmDialog({ title: `Unpair ${c.name}?`, text: 'OpenHex forgets how to reach this box. Nothing on either box is deleted.', confirm: 'Unpair' })) return;
      await del(`/api/backup/connections/${c.id}`);
      toast('Unpaired.');
      refresh();
    }) }, 'Unpair'))));
}

// pairDialog asks for the other box's address and admin sign-in, once.
// The password goes straight to TrueNAS and is cleared from the form.
export function pairDialog(done, intro) {
  const form = h('form.stack', { autocomplete: 'off' },
    intro ? h('p.muted', intro) : null,
    field('Address of the other box', h('input', { name: 'url', required: true, placeholder: 'nas.example.com or 192.168.1.20', autocapitalize: 'off' }),
      'The address you use to open its web page. Over the internet, your buddy needs to forward a port to it.'),
    field('Name for it', h('input', { name: 'name', placeholder: 'Sam’s NAS' })),
    field('Admin username on that box', h('input', { name: 'admin_username', value: 'truenas_admin', autocapitalize: 'off' })),
    field('Admin password on that box', h('input', { name: 'password', type: 'password', autocomplete: 'new-password' }),
      'Used once to set up a key. OpenHex does not keep it. Your buddy can type it themselves.'),
    field('Two-factor code (if they use one)', h('input', { name: 'otp', inputmode: 'numeric', autocomplete: 'one-time-code' })),
    h('details', h('summary', 'More options'),
      field('One-time pairing token instead of a password', h('input', { name: 'token', autocomplete: 'off' }),
        'An authentication token made on that box. Leave the password empty if you use this.'),
      field('Sign in there as', h('input', { name: 'ssh_username', placeholder: 'root', autocapitalize: 'off' }),
        'The account the backups arrive as. Leave empty for the default.'),
      h('label.check', h('input', { type: 'checkbox', name: 'verify_ssl' }), h('span', 'Check the box’s security certificate (only if it has a real one)'))));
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
    await navigator.clipboard.writeText(kp.public_key); toast('Copied.');
  }) }, 'Copy key');
  const form = h('form.stack', { autocomplete: 'off' },
    h('ol.bk-steps',
      h('li', 'Send this key to the other side. It is safe to share: it only lets this NAS in, nobody else.'),
      purpose === 'backups'
        ? h('li', 'Your buddy opens OpenHex, goes to Backups → Be someone’s buddy, and adds you with this key. They tell you the username they made.')
        : h('li', 'On the computer, add the key to the ~/.ssh/authorized_keys file of the account you copy from.'),
      h('li', 'Fill in the address and username below.')),
    key, h('div.row', copy),
    field('Address of the other box', h('input', { name: 'host', required: true, autocapitalize: 'off' })),
    field('Port', h('input', { name: 'port', type: 'number', value: '22', min: 1, max: 65535 })),
    field('Username there', h('input', { name: 'username', required: true, autocapitalize: 'off' })),
    field('Name for it', h('input', { name: 'name', placeholder: 'Sam’s NAS' })));
  modal({ title: 'Pair using a key', wide: true, body: form, actions: [{ label: 'Pair', primary: true, onclick: async () => {
    const v = (n) => form.querySelector(`[name=${n}]`).value.trim();
    const conn = await post('/api/backup/connections/manual', { keypair_id: kp.id, host: v('host'), port: Number(v('port')) || 22, username: v('username'), name: v('name') });
    toast(`Paired with ${conn.name}.`);
    done(conn);
  } }] });
}
