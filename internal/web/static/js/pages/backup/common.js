// Shared bits for the Backups pages.
import { h, post, put, del, pill, link, empty, toast, action, followJob, confirmDialog, modal, field, bytes, ago, icon } from '../../ui.js';

export const enc = encodeURIComponent;

// Link to one folder's undo points: /backup/undo/tank/Photos
export function undoPath(folder) { return '/backup/undo/' + folder.split('/').map(enc).join('/'); }

export function baseName(id) { const i = id.lastIndexOf('/'); return i < 0 ? id : id.slice(i + 1); }

const tones = { ok: 'ok', warn: 'warn', bad: 'bad', off: 'muted', new: 'info', running: 'info' };
export function healthPill(health) { return pill(health.title, tones[health.level] || 'muted'); }

export const kindText = {
  buddy: 'Buddy backup', local: 'Copy to another pool', restore: 'Restore from a buddy', import: 'Bring over',
};
export const kindIcon = { buddy: 'users', local: 'hard-drive', restore: 'hard-drive-download', import: 'folder-input' };
const kindTone = { buddy: 'accent', local: 'teal', restore: 'violet', import: 'violet' };

// A button or link label with an icon in front.
export function ic(name, text) { return [icon(name), text]; }

// A tone tile with an icon in it.
export function tile(name, tone = 'accent', big = false) { return h(`span.tone-tile.${tone}${big ? '.big' : ''}`, icon(name)); }

// Card header: tone tile, title and optional extras on the right.
export function cardHead(iconName, tone, title, ...right) {
  return h('div.card-head', h('div.card-title', tile(iconName, tone), h('h2', title)), right.length ? h('div.bk-head-right', right) : null);
}

// Section heading between cards, with an optional button on the right.
export function sectionHead(title, text, ...right) {
  return h('div.bk-section-head', h('div', h('h2', title), text ? h('p.hint', text) : null), right.length ? h('div.bk-head-right', right) : null);
}

// A link that looks like a button.
export function buttonLink(path, iconName, text, cls = '') { return link(path, h('span.button' + cls, iconName ? icon(iconName) : null, text)); }

// A protection summary ("Hourly, kept 2 days + Daily, kept 4 weeks") as pills.
export function schedulePills(summary) {
  const m = /^(.*?)( \(set on .+\))?$/.exec(summary) || [];
  const parts = (m[1] || summary).split(' + ').filter(Boolean);
  return h('span.bk-scheds', parts.map((t) => h('span.bk-sched', icon('clock'), t)), m[2] ? h('span.hint', m[2].trim()) : null);
}

// Shown when there is no pool yet.
export function needPool(what) {
  return empty({ icon: 'hard-drive', title: 'Set up storage first' },
    `${what} need a storage pool. Once your disks are set up you can come back here.`,
    buttonLink('/setup', 'sparkles', 'Set up storage', '.primary'));
}

// Page header with a back link to /backup. title may be { title, icon, tone }.
export function head(title, text, ...actions) {
  const t = typeof title === 'object' && title ? title : { title };
  const back = link('/backup', icon('arrow-left'), 'Backups');
  back.className = 'back-link';
  return h('div.page-head.bk-head',
    h('div.bk-head-main', back,
      h('div.bk-head-row',
        t.icon ? tile(t.icon, t.tone || 'accent', true) : null,
        h('div', h('h1', t.title), text ? h('p.muted', text) : null))),
    actions.length ? h('div.actions', actions) : null);
}

export function hourSelect(name, value = 1) {
  return h('select', { name }, Array.from({ length: 24 }, (_, i) =>
    h('option', { value: String(i), selected: i === value }, `${String(i).padStart(2, '0')}:00`)));
}

export function folderChecks(folders, name = 'folders', checked = []) {
  if (!folders.length) return h('p.muted', 'There are no folders yet.');
  return h('div.bk-checks', folders.map((f) => {
    const has = f.protection && f.protection.protected;
    return h('label.choice.bk-option',
      h('input', { type: 'checkbox', name: `${name}:${f.id}`, value: f.id, checked: checked.includes(f.id) }),
      tile(f.is_pool ? 'layers' : 'folder', has ? 'accent' : 'muted'),
      h('span.bk-option-text', h('strong', f.is_pool ? `${f.id} (whole pool)` : f.name),
        h('span.hint', `${f.id}, ${bytes(f.used)}${has ? '' : ', no undo points yet'}`)),
      has ? null : pill('No undo points', 'warn'));
  }));
}

export function checkedValues(form, name = 'folders') {
  return [...form.querySelectorAll(`input[type=checkbox][name^="${name}:"]`)].filter((i) => i.checked).map((i) => i.value);
}

// One end of a source → destination picture.
function routeEnd(iconName, tone, label, value, sub) {
  return h('div.bk-end', tile(iconName, tone),
    h('div.bk-end-text', h('span.bk-end-label', label), h('strong.bk-end-value', value), sub ? h('span.hint', sub) : null));
}

// One backup plan as a card, with its buttons.
export function planCard(p, refresh) {
  const lastGood = p.last_good ? `Last good copy ${ago(p.last_good)}` : 'No good copy yet';
  const runLabel = p.kind === 'restore' ? 'Copy again' : 'Back up now';
  const where = p.kind === 'buddy' || p.kind === 'restore'
    ? (p.connection ? `${p.connection.name}${p.connection.host ? ' (' + p.connection.host + ')' : ''}` : 'a box that is no longer paired')
    : 'this NAS';
  const running = p.health.level === 'running';
  const runBtn = h('button.small.primary', { type: 'button', disabled: !p.enabled && p.kind !== 'restore' || running,
    onclick: action(async () => {
      const reply = await post(`/api/backup/plans/${p.id}/run`);
      try {
        await followJob(reply, p.kind === 'restore' ? 'Copying your files back…' : 'Backing up…');
        toast(p.kind === 'restore' ? 'Your files are back.' : 'Backup finished.');
      } finally { refresh(); }
    }) }, icon(p.kind === 'restore' ? 'refresh-cw' : 'play'), runLabel);
  const pauseBtn = p.kind === 'restore' ? null : h('button.small', { type: 'button', onclick: action(async () => {
    await put(`/api/backup/plans/${p.id}`, { enabled: !p.enabled });
    toast(p.enabled ? 'Paused. Nothing is copied until you resume.' : 'Resumed.');
    refresh();
  }) }, icon(p.enabled ? 'pause' : 'play'), p.enabled ? 'Pause' : 'Resume');
  const timeBtn = p.kind === 'restore' ? null : h('button.small', { type: 'button', onclick: () => timeDialog(p, refresh) }, icon('clock'), 'Change time');
  const delBtn = h('button.small.ghost.bk-remove', { type: 'button', onclick: action(async () => {
    const ok = await confirmDialog({ title: `Remove “${p.name}”?`, danger: true, confirm: 'Remove plan',
      text: p.kind === 'restore'
        ? `The restored folder ${p.target} stays. Only this restore job is removed.`
        : `Nothing new is copied after this. The copies already at ${p.target} on ${where} stay there; delete them on that box if you no longer want them.` });
    if (!ok) return;
    await del(`/api/backup/plans/${p.id}`);
    toast('Plan removed.');
    refresh();
  }) }, icon('trash-2'), 'Remove');

  const folders = p.folders.join(', ') || '–';
  const route = p.kind === 'restore'
    ? [routeEnd('server', 'violet', 'From', folders, `on ${where}`), routeEnd('house', 'accent', 'Into', p.target, 'on this NAS')]
    : [routeEnd('folder', 'accent', 'Folders', folders, 'on this NAS'),
      routeEnd(p.kind === 'local' ? 'hard-drive' : 'server', p.kind === 'local' ? 'teal' : 'violet', 'Kept at', p.target, `on ${where}`)];
  const tone = { ok: 'ok', bad: 'bad', warn: 'warn' }[p.health.level] || kindTone[p.kind] || 'accent';
  let bar = null;
  if (running && p.percent) {
    bar = h('div.meter.bk-progress', h('span'));
    bar.firstChild.style.width = `${Math.min(100, Math.round(p.percent))}%`;
  }
  const stat = (label, value, ico) => [h('dt', ico ? icon(ico) : null, label), h('dd', value)];

  return h('section.card.bk-plan' + (p.enabled || p.kind === 'restore' ? '' : '.bk-paused'),
    h('div.bk-plan-head',
      tile(kindIcon[p.kind] || 'history', tone),
      h('div.bk-plan-title', h('h3.bk-title', p.name), h('span.hint', kindText[p.kind] || p.kind)),
      healthPill(p.health)),
    p.health.warning ? h('div.notice.warn.bk-stale', h('p', p.health.stale ? h('strong', 'Check this backup. ') : null, p.health.warning)) : null,
    !p.health.warning && p.error ? h('div.notice.warn', h('p', `Last try: ${p.error}`)) : null,
    h('div.bk-route', route[0],
      h('div.bk-arrow', { 'aria-hidden': 'true' }, h('span.bk-arrow-line'), h('span.bk-arrow-head' + (p.encrypted ? '.bk-lock' : ''), icon(p.encrypted ? 'lock' : 'arrow-right'))),
      route[1]),
    bar,
    h('dl.bk-stats',
      stat('Status', running && p.percent ? `Copying, ${Math.round(p.percent)}% done` : lastGood, 'circle-check'),
      stat('When', p.enabled || p.kind === 'restore' ? p.when : 'Paused', 'calendar-clock'),
      stat('Size', bytes(p.size), 'database'),
      p.encrypted ? stat('Locked', 'Yes, with your passphrase', 'lock') : null),
    h('div.bk-buttons', runBtn, pauseBtn, timeBtn, h('span.grow'), delBtn));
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
  if (!conns.length) {
    return h('div.bk-none', icon('unplug'), h('span', 'No other box is paired yet.'));
  }
  return h('ul.list.bk-rows', conns.map((c) => h('li',
    tile('server', 'violet'),
    h('div.bk-row-main', h('strong', c.name),
      h('span.hint', `${c.username ? c.username + '@' : ''}${c.host || 'address hidden'}${c.port && c.port !== 22 ? ':' + c.port : ''}`
        + (c.used_by.length ? `, used by ${c.used_by.join(', ')}` : ', not used yet'))),
    c.used_by.length ? pill('In use', 'ok') : pill('Not used yet', 'muted'),
    h('button.small.ghost', { type: 'button', onclick: action(async () => {
      if (c.used_by.length) { toast(`Remove ${c.used_by.join(', ')} first.`, 'error'); return; }
      if (!await confirmDialog({ title: `Unpair ${c.name}?`, text: 'OpenHex forgets how to reach this box. Nothing on either box is deleted.', confirm: 'Unpair' })) return;
      await del(`/api/backup/connections/${c.id}`);
      toast('Unpaired.');
      refresh();
    }) }, icon('unplug'), 'Unpair'))));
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
    await navigator.clipboard.writeText(kp.public_key); toast('Copied.');
  }) }, icon('copy'), 'Copy key');
  const form = h('form.stack.bk-form', { autocomplete: 'off' },
    h('ol.bk-steps',
      h('li', 'Send this key to the other side. It is safe to share: it only lets this NAS in, nobody else.'),
      purpose === 'backups'
        ? h('li', 'Your buddy opens OpenHex, goes to Backups → Be someone’s buddy, and adds you with this key. They tell you the username they made.')
        : h('li', 'On the computer, add the key to the ~/.ssh/authorized_keys file of the account you copy from.'),
      h('li', 'Fill in the address and username below.')),
    h('div.bk-keybox', h('div.bk-keybox-head', h('span.bk-end-label', icon('key-round'), 'This NAS’s public key'), copy), key),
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
