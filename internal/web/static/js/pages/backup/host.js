// /backup/host: be someone's buddy. Keep a friend's backups on this NAS.
import { h, mount, get, post, toast, action, field, bytes, pill, empty } from '../../ui.js';
import { head, needPool, section } from './common.js';

// A numbered step (a real sequence): number, heading, an optional status word.
function step(n, title, done, ...content) {
  return h('section.bk-section.bk-step' + (done ? '.bk-done' : ''),
    h('div.bk-step-head', h('span.bk-step-num', { 'aria-hidden': 'true' }, String(n)), h('h2', h('span.sr-only', `Step ${n}: `), title),
      done ? pill('Done', 'ok') : null),
    content);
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
  const step1 = step(1, 'Make room', ready,
    h('div.card.bk-form-card',
      ready
        ? h('p.bk-card-text', `Backups from buddies go into ${data.receiving.map((r) => r.id).join(', ')}. ${ssh}`)
        : h('p.bk-card-text', `Pick the pool for your buddy’s backups. OpenHex makes a folder called openhex-backups there and turns on SSH, which backups travel over. ${ssh}`),
      h('div.bk-inline-form', field('Pool', poolSel),
        h('button' + (ready ? '.small' : '.primary'), { type: 'button', onclick: action(async () => {
          const r = await post('/api/backup/host/folder', { pool: poolSel.value });
          toast(`Ready. Backups from your buddy go into ${r.folder}.`);
          refresh();
        }) }, ready ? 'Add on this pool too' : 'Make room'))));

  const userForm = h('form.bk-form', { autocomplete: 'off' },
    h('div.bk-grid2',
      field('Their name', h('input', { name: 'name', placeholder: 'Sam' })),
      field('Username for them', h('input', { name: 'username', placeholder: 'sam_backup', autocapitalize: 'off' }), 'Lower case letters, digits, - and _.')),
    field('Their key', h('textarea.bk-key', { name: 'public_key', rows: 3, placeholder: 'ssh-ed25519 AAAA… their-nas' }),
      'In their OpenHex: Backups, then Buddy backup, then Pair using a key. The key is one line and safe to share.'),
    h('div.bk-form-foot', ready ? null : h('span.bk-sub', 'Do step 1 first.'),
      h('button' + (ready ? '.primary' : ''), { type: 'button', disabled: !ready, onclick: action(async () => {
        const v = (n) => userForm.querySelector(`[name=${n}]`).value.trim();
        const r = await post('/api/backup/host/user', { pool: data.receiving[0] ? data.receiving[0].id.split('/')[0] : poolSel.value, name: v('name'), username: v('username'), public_key: v('public_key') });
        userForm.reset();
        toast(`Made ${r.username}. Tell your buddy: address ${address}, username ${r.username}.`);
        refresh();
      }) }, 'Make sign-in')));

  const step2 = step(2, 'Let your buddy in', false,
    h('div.card.bk-form-card',
      h('p.bk-card-text', 'The easiest way: your buddy picks “Pair with a buddy” in their OpenHex and types this NAS’s address, ',
        h('code', address), '. You type your admin password on their screen yourself; it is used once and not kept.'),
      h('h3.bk-subhead', 'Or make a sign-in for their key'),
      h('p.bk-sub', 'It only works with their key, has no password, and can only receive backups.'),
      userForm));

  const kept = section('What you keep for others', null,
    data.guests.length
      ? h('div.card.bk-list-card', h('ul.list.bk-rows', data.guests.map((g) => h('li',
        h('div.bk-row-text', h('strong', g.id.split('/')[2]), h('span.bk-sub', g.id)), h('span.bk-size', bytes(g.used))))))
      : empty('Nothing yet', 'Your buddy’s first backup shows up here after it runs.'),
    data.buddies.length ? [h('h3.bk-subhead', 'Buddy sign-ins'), h('div.card.bk-list-card', h('ul.list.bk-rows', data.buddies.map((b) => h('li',
      h('div.bk-row-text', h('strong', b.name), h('span.bk-sub', b.username))))))] : null,
    h('p.bk-after', 'Backups that your buddy locked with a passphrase cannot be opened here. Others can be seen by admins of this NAS, so tell your buddy if they want to lock theirs.'));

  mount(el, top, h('div.bk-page', step1, step2, kept));
}
