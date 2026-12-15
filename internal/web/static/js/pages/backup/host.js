// /backup/host: be someone's buddy. Keep a friend's backups on this NAS.
import { h, mount, get, post, toast, action, field, bytes, pill, empty } from '../../ui.js';
import { head, needPool } from './common.js';

export async function renderHost(el, ctx) {
  const data = await get('/api/backup/host');
  const refresh = () => renderHost(el, ctx);
  const top = head('Be someone’s buddy',
    'Keep a backup for a friend or family member. Their files arrive in a folder on this NAS that only their backups fill. In return, you can back up to them.');
  if (!data.has_pools) { mount(el, top, needPool('Keeping a buddy’s backup')); return; }
  const address = location.hostname || 'this NAS';
  const ready = data.receiving.length > 0;

  const poolSel = h('select', data.pools.map((p) => h('option', { value: p }, p)));
  const step1 = h('section.card',
    h('div.row.spread', h('h2', '1. Make room'), ready ? pill('Done', 'ok') : null),
    ready
      ? h('p', `Backups from buddies go into ${data.receiving.map((r) => r.id).join(', ')}.`)
      : h('p.muted', 'Pick the pool for your buddy’s backups. OpenHex makes a folder called openhex-backups there and turns on SSH, which backups travel over.'),
    h('div.row.bk-buttons', h('label.bk-inline', h('span', 'Pool: '), poolSel),
      h('button' + (ready ? '.small' : '.primary'), { type: 'button', onclick: action(async () => {
        const r = await post('/api/backup/host/folder', { pool: poolSel.value });
        toast(`Ready: ${r.folder}`);
        refresh();
      }) }, ready ? 'Add on this pool too' : 'Make room')),
    h('p.hint', `SSH: ${data.ssh.running ? 'on' : 'off'}${data.ssh.enabled ? ', starts with the NAS' : ''}.`));

  const userForm = h('form.stack', { autocomplete: 'off' },
    field('Their name', h('input', { name: 'name', placeholder: 'Sam' })),
    field('Username for them', h('input', { name: 'username', placeholder: 'sam_backup', autocapitalize: 'off' }), 'Lower case letters, digits, - and _.'),
    field('Their key', h('textarea.bk-key', { name: 'public_key', rows: 3, placeholder: 'ssh-ed25519 AAAA… their-nas' }),
      'In their OpenHex: Backups → Buddy backup → Pair using a key. The key is one line; it is safe to share.'));
  const step2 = h('section.card',
    h('h2', '2. Let your buddy in'),
    h('p', h('strong', 'Easiest: '), `your buddy picks “Pair with a buddy” in their OpenHex and types this NAS’s address (${address}). You type your admin password on their screen yourself; it is used once and not kept.`),
    h('p', h('strong', 'Or with a key: '), 'make a sign-in just for your buddy. It only works with their key, has no password, and can only receive backups.'),
    userForm,
    h('div.row', h('button.primary', { type: 'button', disabled: !ready, onclick: action(async () => {
      const v = (n) => userForm.querySelector(`[name=${n}]`).value.trim();
      const r = await post('/api/backup/host/user', { pool: data.receiving[0] ? data.receiving[0].id.split('/')[0] : poolSel.value, name: v('name'), username: v('username'), public_key: v('public_key') });
      userForm.reset();
      toast(`Made ${r.username}. Tell your buddy: address ${address}, username ${r.username}.`);
      refresh();
    }) }, 'Make sign-in')),
    ready ? null : h('p.hint', 'Do step 1 first.'));

  const step3 = h('section.card',
    h('h2', 'What you keep for others'),
    data.guests.length ? h('ul.list', data.guests.map((g) => h('li', h('strong.grow', g.id.split('/')[2]), h('span.hint', g.id), h('span', bytes(g.used)))))
      : empty('Nothing yet', 'Your buddy’s first backup shows up here after it runs.'),
    data.buddies.length ? [h('h3', 'Buddy sign-ins'), h('ul.list', data.buddies.map((b) => h('li', h('strong', b.name), h('span.hint', b.username))))] : null,
    h('p.hint', 'Backups that your buddy locked with a passphrase cannot be opened here. Others can be seen by admins of this NAS, so tell your buddy if they want to lock theirs.'));

  mount(el, top, step1, step2, step3);
}
