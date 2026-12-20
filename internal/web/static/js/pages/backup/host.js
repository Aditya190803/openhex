// /backup/host: be someone's buddy. Keep a friend's backups on this NAS.
import { h, mount, get, post, toast, action, field, bytes, pill, empty, card, list, notice } from '../../ui.js';
import { head, needPool, infoRow } from './common.js';

// A numbered step (a real sequence): a card whose title carries the number.
function step(n, title, done, opts, ...content) {
  const t = h('span.bk-step-title', h('span.bk-step-num', { 'aria-hidden': 'true' }, String(n)), h('span.sr-only', `Step ${n}: `), title);
  return card({ title: t, label: `Step ${n}: ${title}`, actions: done ? [pill('Done', 'ok')] : [], cls: 'bk-step' + (done ? ' bk-done' : ''), ...opts }, content);
}

export async function renderHost(el, ctx) {
  const data = await get('/api/backup/host');
  const refresh = () => renderHost(el, ctx);
  const top = head({ title: 'Be someone’s buddy' },
    'Keep a backup for a friend or family member. Their files arrive in a folder on this NAS that only their backups fill. In return, you can back up to them.');
  if (!data.has_pools) { mount(el, top, needPool('Keeping a buddy’s backup')); return; }
  const address = location.hostname || 'this NAS';
  const ready = data.receiving.length > 0;
  const ssh = `SSH is ${data.ssh.running ? 'on' : 'off'}${data.ssh.enabled ? ' and starts with the NAS' : ''}.`;

  const poolSel = h('select', { 'aria-label': 'Pool' }, data.pools.map((p) => h('option', { value: p }, p)));
  const step1 = step(1, 'Make room', ready, { sub: ready
    ? `Backups from buddies go into ${data.receiving.map((r) => r.id).join(', ')}. ${ssh}`
    : `Pick the pool for your buddy’s backups. OpenHex makes a folder called openhex-backups there and turns on SSH, which backups travel over. ${ssh}` },
  h('div.bk-inline-form', field('Pool', poolSel),
    h('button' + (ready ? '' : '.primary'), { type: 'button', onclick: action(async () => {
      const r = await post('/api/backup/host/folder', { pool: poolSel.value });
      toast(`Ready. Backups from your buddy go into ${r.folder}.`);
      refresh();
    }) }, ready ? 'Add on this pool too' : 'Make room')));

  const userForm = h('form.bk-form', { autocomplete: 'off' },
    h('div.bk-trust-note', notice('warn', 'To save backups, their NAS runs storage commands here as an administrator. TrueNAS has no narrower way to receive them, so whoever has their key could change or delete anything on this NAS’s pools. Only do this for someone you would trust with this NAS.')),
    h('div.bk-grid2',
      field('Their name', h('input', { name: 'name', placeholder: 'Sam' })),
      field('Username for them', h('input', { name: 'username', placeholder: 'sam_backup', autocapitalize: 'off' }), 'Lower case letters, digits, - and _.')),
    field('Their key', h('textarea.bk-key', { name: 'public_key', rows: 3, placeholder: 'ssh-ed25519 AAAA… their-nas' }),
      'In their OpenHex: Backups, then Buddy backup, then Pair using a key. The key is one line and safe to share.'),
    h('label.check.bk-trust', h('input', { type: 'checkbox', name: 'trusted' }),
      h('span', h('strong', 'I trust them with everything on this NAS'), h('br'),
        h('span.muted', 'Their key can change or delete anything on this NAS’s pools.'))));
  const makeUser = h('button' + (ready ? '.primary' : ''), { type: 'button', disabled: !ready, onclick: action(async () => {
    const v = (n) => userForm.querySelector(`[name=${n}]`).value.trim();
    const trusted = userForm.querySelector('[name=trusted]').checked;
    if (!trusted) { toast('Tick that you trust your buddy with this NAS first.', 'error'); return; }
    const r = await post('/api/backup/host/user', { pool: data.receiving[0] ? data.receiving[0].id.split('/')[0] : poolSel.value, name: v('name'), username: v('username'), public_key: v('public_key'), trusted });
    userForm.reset();
    toast(`Made ${r.username}. Tell your buddy: address ${address}, username ${r.username}.`);
    refresh();
  }) }, 'Make sign-in');

  const step2 = step(2, 'Let your buddy in', false, {
    sub: 'The easiest way: your buddy picks Pair with a buddy in their OpenHex and types this NAS’s address. You type your admin password on their screen yourself; it is used once and not kept.',
    foot: [ready ? null : h('span.grow', 'Do step 1 first.'), makeUser],
  },
  h('div.bk-address', h('span.bk-address-label', 'This NAS’s address'), h('code', address)),
  h('h3.bk-subhead', 'Or make a sign-in for their key'),
  h('p.bk-text', 'It only works with their key and has no password. It cannot open this NAS’s web pages or reach other devices on your network.'),
  userForm);

  const ng = data.guests.length;
  const kept = card({ title: 'What you keep for others', sub: ng ? `${ng} ${ng === 1 ? 'backup' : 'backups'}` : null, cls: 'bk-kept-card',
    foot: h('span.grow', 'Backups that your buddy locked with a passphrase cannot be opened here. Others can be seen by admins of this NAS, so tell your buddy if they want to lock theirs.') },
  ng ? list(data.guests.map((g) => infoRow({ media: 'archive', title: g.id.split('/')[2], sub: h('span.bk-mono', g.id), side: bytes(g.used) })))
    : empty({ icon: 'archive', title: 'Nothing yet' }, 'Your buddy’s first backup shows up here after it runs.'));
  kept.querySelector('.card-foot').classList.add('start');
  const signins = data.buddies.length ? card({ title: 'Buddy sign-ins', cls: 'bk-signins-card' },
    list(data.buddies.map((b) => infoRow({ media: 'key-round', title: b.name, sub: b.username })))) : null;

  mount(el, top, h('div.bk-page', step1, step2, signins ? h('div.grid.bk-grid', kept, signins) : kept));
}
