// /backup/host: be someone's buddy. Keep a friend's backups on this NAS.
import { h, mount, get, post, toast, action, field, bytes, pill, empty, icon } from '../../ui.js';
import { head, needPool, tile, cardHead } from './common.js';

// A numbered step card header.
function stepHead(n, title, done, ...right) {
  return h('div.bk-step-head', h('span.bk-step-num' + (done ? '.done' : ''), done ? icon('check') : String(n)), h('h2', title), done ? pill('Done', 'ok') : null, h('span.grow'), right);
}

export async function renderHost(el, ctx) {
  const data = await get('/api/backup/host');
  const refresh = () => renderHost(el, ctx);
  const top = head({ title: 'Be someone’s buddy', icon: 'hand-helping', tone: 'violet' },
    'Keep a backup for a friend or family member. Their files arrive in a folder on this NAS that only their backups fill. In return, you can back up to them.');
  if (!data.has_pools) { mount(el, top, needPool('Keeping a buddy’s backup')); return; }
  const address = location.hostname || 'this NAS';
  const ready = data.receiving.length > 0;

  const poolSel = h('select', data.pools.map((p) => h('option', { value: p }, p)));
  const step1 = h('section.card.bk-step' + (ready ? '.done' : '.current'),
    stepHead(1, 'Make room', ready, h('span.pill.' + (data.ssh.running ? 'ok' : 'muted'), `SSH: ${data.ssh.running ? 'on' : 'off'}${data.ssh.enabled ? ', starts with the NAS' : ''}`)),
    h('div.bk-step-body',
      ready
        ? h('p', `Backups from buddies go into ${data.receiving.map((r) => r.id).join(', ')}.`)
        : h('p.muted', 'Pick the pool for your buddy’s backups. OpenHex makes a folder called openhex-backups there and turns on SSH, which backups travel over.'),
      h('div.bk-inline-form', h('label.bk-select', h('span.bk-end-label', 'Pool'), poolSel),
        h('button' + (ready ? '.small' : '.primary'), { type: 'button', onclick: action(async () => {
          const r = await post('/api/backup/host/folder', { pool: poolSel.value });
          toast(`Ready. Backups from your buddy go into ${r.folder}.`);
          refresh();
        }) }, icon(ready ? 'plus' : 'folder-plus'), ready ? 'Add on this pool too' : 'Make room'))));

  const userForm = h('form.stack.bk-form', { autocomplete: 'off' },
    h('div.bk-grid2',
      field('Their name', h('input', { name: 'name', placeholder: 'Sam' })),
      field('Username for them', h('input', { name: 'username', placeholder: 'sam_backup', autocapitalize: 'off' }), 'Lower case letters, digits, - and _.')),
    field('Their key', h('textarea.bk-key', { name: 'public_key', rows: 3, placeholder: 'ssh-ed25519 AAAA… their-nas' }),
      'In their OpenHex: Backups → Buddy backup → Pair using a key. The key is one line; it is safe to share.'));
  const step2 = h('section.card.bk-step' + (ready ? '.current' : '.later'),
    stepHead(2, 'Let your buddy in', false),
    h('div.bk-step-body',
      h('div.bk-ways2',
        h('div.bk-way-panel',
          h('div.bk-way-panel-head', tile('link', 'accent'), h('div', h('strong', 'Easiest'), h('span.hint', 'Your buddy pairs with you'))),
          h('p', `Your buddy picks “Pair with a buddy” in their OpenHex and types this NAS’s address:`),
          h('p.bk-address', icon('globe'), h('code', address)),
          h('p.hint', 'You type your admin password on their screen yourself; it is used once and not kept.')),
        h('div.bk-way-panel',
          h('div.bk-way-panel-head', tile('key-round', 'violet'), h('div', h('strong', 'Or with a key'), h('span.hint', 'A sign-in just for your buddy'))),
          h('p.hint', 'It only works with their key, has no password, and can only receive backups.'),
          userForm,
          h('div.bk-form-foot', ready ? null : h('span.hint.bk-wait', icon('info'), 'Do step 1 first.'), h('span.grow'),
            h('button.primary', { type: 'button', disabled: !ready, onclick: action(async () => {
              const v = (n) => userForm.querySelector(`[name=${n}]`).value.trim();
              const r = await post('/api/backup/host/user', { pool: data.receiving[0] ? data.receiving[0].id.split('/')[0] : poolSel.value, name: v('name'), username: v('username'), public_key: v('public_key') });
              userForm.reset();
              toast(`Made ${r.username}. Tell your buddy: address ${address}, username ${r.username}.`);
              refresh();
            }) }, icon('user-plus'), 'Make sign-in'))))));

  const step3 = h('section.card.bk-kept',
    cardHead('archive', 'teal', 'What you keep for others', data.guests.length ? h('span.count-badge', String(data.guests.length)) : null),
    data.guests.length ? h('ul.list.bk-rows', data.guests.map((g) => h('li', tile('folder-lock', 'teal'),
      h('div.bk-row-main', h('strong', g.id.split('/')[2]), h('span.hint', g.id)), h('span.bk-size', bytes(g.used)))))
      : empty({ icon: 'archive', title: 'Nothing yet' }, 'Your buddy’s first backup shows up here after it runs.'),
    data.buddies.length ? [h('h3.bk-subhead', 'Buddy sign-ins'), h('ul.list.bk-rows', data.buddies.map((b) => h('li', tile('user', 'accent'),
      h('div.bk-row-main', h('strong', b.name), h('span.hint', b.username)))))] : null,
    h('div.bk-footnote', icon('lock'), h('span', 'Backups that your buddy locked with a passphrase cannot be opened here. Others can be seen by admins of this NAS, so tell your buddy if they want to lock theirs.')));

  mount(el, top, h('div.bk-step-list', step1, step2), step3);
}
