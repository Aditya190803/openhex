// /backup/buddy    pair with a friend's box and back up to it every night
// /backup/local    keep a second copy on another pool of this NAS
// /backup/restore  copy a backup back from a buddy into a new folder
import { h, mount, get, post, modal, toast, action, field, followJob, link, empty, bytes, icon, moreList } from '../../ui.js';
import { head, needPool, planCard, connectionList, pairDialog, keyDialog, hourSelect, folderChecks, checkedValues, baseName, cardHead, sectionHead, tile, buttonLink } from './common.js';

// A list of short points, each with an icon.
export function points(items) {
  return h('ul.bk-points', items.map(([ic, ...text]) => h('li', h('span.bk-point-ico', icon(ic)), h('span', text))));
}

export async function renderBuddy(el, ctx) {
  const data = await get('/api/backup/plans');
  const refresh = () => renderBuddy(el, ctx);
  const newPlan = h('button.primary', { type: 'button', onclick: action(() => planDialog(data, refresh)) }, icon('plus'), 'New buddy backup');
  const top = head({ title: 'Buddy backup', icon: 'users', tone: 'violet' },
    'Swap backups with a friend or family member who also has a NAS. Every night your folders are copied to their box, and theirs can come to yours. If this NAS breaks or is stolen, your files are safe there.',
    ...(data.pools.length ? [newPlan] : []));
  if (!data.pools.length) { mount(el, top, needPool('Buddy backups')); return; }
  const plans = data.plans.filter((p) => p.kind === 'buddy');
  mount(el, top,
    h('section.card.bk-paired',
      cardHead('server', 'violet', 'Paired boxes',
        h('button.small', { type: 'button', onclick: () => pairDialog(refresh,
          'Your buddy’s box must be a TrueNAS that you can reach from here. Over the internet, they forward a port to it, or you both use a VPN such as Tailscale.') }, icon('link'), 'Pair with a buddy'),
        h('button.small.ghost', { type: 'button', onclick: action(() => keyDialog(refresh)) }, icon('key-round'), 'Pair using a key')),
      connectionList(data.connections, refresh)),
    sectionHead('Your buddy backups', plans.length ? `${plans.length} plan${plans.length === 1 ? '' : 's'}, copied every night` : null),
    plans.length ? moreList('div.stack', plans, (p) => planCard(p, refresh), { shown: 8 })
      : empty({ icon: 'users', title: 'No buddy backup yet' }, data.connections.length ? 'Pick which folders to send to your buddy.' : 'Pair with your buddy’s box first, then pick which folders to send.',
        h('button.primary', { type: 'button', onclick: action(() => planDialog(data, refresh)) }, icon('plus'), 'New buddy backup')),
    h('section.card.bk-help',
      cardHead('info', 'accent', 'How it works'),
      points([
        ['history', 'Backups are made from undo points, so only what changed is sent after the first night.'],
        ['folder-input', `Your files arrive in a folder called openhex-backups/${data.hostname} on your buddy’s box. They can see the files unless you lock the backup with a passphrase.`],
        ['undo-2', 'Your buddy’s copy keeps the same undo points as here, so you can go back in time there too.'],
        ['bell', 'If no good copy is made for 3 days, OpenHex tells you here.'],
      ])));
}

async function planDialog(data, refresh, kind = 'buddy') {
  if (kind === 'buddy' && !data.connections.length) {
    pairDialog(() => { refresh(); toast('Now pick what to back up.'); }, 'First pair with your buddy’s box. You only do this once.');
    return;
  }
  const folders = data.folders;
  const form = h('form.stack.bk-form', { autocomplete: 'off' });
  const name = h('input', { name: 'name', placeholder: kind === 'buddy' ? 'Backup to Sam' : 'Copy to the USB pool' });
  const hour = hourSelect('hour', 1);
  const poolSel = h('select', { name: 'target_pool' });
  const poolNote = h('p.hint.bk-under');
  let connSel = null;
  const loadPools = async () => {
    if (kind === 'local') {
      const opts = data.pools.map((p) => h('option', { value: p }, p));
      poolSel.replaceChildren(...opts);
      poolNote.textContent = 'Pick a pool other than the one your folders are on. A copy on the same disks does not help if they break.';
      return;
    }
    poolSel.replaceChildren(h('option', { value: '' }, 'Looking…'));
    try {
      const r = await get(`/api/backup/connections/${connSel.value}/datasets`);
      poolSel.replaceChildren(...r.pools.map((p) => h('option', { value: p }, p)));
      poolNote.textContent = r.pools.length ? `Your files go to <pool>/openhex-backups/${data.hostname} on ${r.hostname || 'that box'}.` : 'That box has no pool.';
    } catch (err) {
      poolSel.replaceChildren(h('option', { value: '' }, 'Could not look'));
      poolNote.textContent = err.message;
    }
  };
  const lockBox = h('input', { type: 'checkbox', name: 'lock' });
  const pass1 = h('input', { type: 'password', autocomplete: 'new-password', 'aria-label': 'Passphrase' });
  const pass2 = h('input', { type: 'password', autocomplete: 'new-password', 'aria-label': 'Passphrase again' });
  const passFields = h('div.bk-pass.bk-hidden',
    h('div.bk-grid2',
      field('Passphrase', pass1, 'At least 8 characters. Write it down somewhere safe.'),
      field('Same passphrase again', pass2)),
    h('div.notice.warn', icon('triangle-alert'), h('p', 'If you lose this passphrase, nobody can open the backup, not even you. OpenHex does not show it again.')));
  lockBox.addEventListener('change', () => passFields.classList.toggle('bk-hidden', !lockBox.checked));

  if (kind === 'buddy') {
    connSel = h('select', { name: 'connection' }, data.connections.map((c) => h('option', { value: String(c.id) }, c.name)));
    connSel.addEventListener('change', loadPools);
  }
  form.append(
    h('fieldset.bk-fieldset', h('legend', 'Which folders?'), folderChecks(folders.filter((f) => !f.is_pool))),
    h('fieldset.bk-fieldset', h('legend', kind === 'buddy' ? 'Where and when' : 'Where to and when'),
      connSel ? field('Send to', connSel) : null,
      h('div.bk-grid2',
        h('div', field(kind === 'buddy' ? 'Pool on your buddy’s box' : 'Copy to pool', poolSel), poolNote),
        field('Every night at', hour))),
    kind === 'buddy' ? h('fieldset.bk-fieldset', h('legend', 'Privacy'),
      h('label.check', lockBox, h('span', h('strong', 'Lock my backup with a passphrase'), h('br'),
        h('span.hint', 'Your buddy then cannot look at your files. Folders that are already locked here stay locked there anyway.'))),
      h('div.bk-grid2-wrap', passFields)) : null,
    field('Name (optional)', name));
  await loadPools();
  modal({ title: kind === 'buddy' ? 'New buddy backup' : 'New copy to another pool', wide: true, body: form, actions: [{ label: 'Save and start tonight', primary: true, onclick: async () => {
    const picked = checkedValues(form);
    if (!picked.length) { toast('Pick at least one folder.', 'error'); return false; }
    let passphrase = '';
    if (kind === 'buddy' && lockBox.checked) {
      if (pass1.value !== pass2.value) { toast('The two passphrases are not the same.', 'error'); return false; }
      passphrase = pass1.value;
    }
    const body = { kind, folders: picked, target_pool: poolSel.value, hour: Number(hour.value), name: name.value.trim(), passphrase };
    if (connSel) body.connection = Number(connSel.value);
    const r = await post('/api/backup/plans', body);
    pass1.value = ''; pass2.value = '';
    toast(r.protected_now.length
      ? `Saved. Daily undo points were turned on for ${r.protected_now.join(', ')}, because backups are made from them.`
      : 'Saved. The first copy is made tonight, or press Back up now.');
    refresh();
  } }] });
}

export async function renderLocal(el, ctx) {
  const data = await get('/api/backup/plans');
  const refresh = () => renderLocal(el, ctx);
  const plans = data.plans.filter((p) => p.kind === 'local');
  const canPlan = data.pools.length >= 2 || plans.length;
  const newCopy = h('button.primary', { type: 'button', onclick: action(() => planDialog(data, refresh, 'local')) }, icon('plus'), 'New copy');
  const top = head({ title: 'Copy to another pool', icon: 'hard-drive', tone: 'teal' },
    'Keep a second copy of your folders on another pool, for example a disk you plug in for backups. It protects against a pool that breaks, but not against fire or theft: for that, use a buddy backup too.',
    ...(data.pools.length && canPlan ? [newCopy] : []));
  if (!data.pools.length) { mount(el, top, needPool('Copies')); return; }
  if (!canPlan) {
    mount(el, top, empty({ icon: 'hard-drive-upload', title: 'You need a second pool' }, 'Connect another disk and set it up as its own pool. Then come back here to copy folders onto it every night.',
      buttonLink('/setup', 'plus', 'Set up another pool', '.primary')));
    return;
  }
  mount(el, top,
    sectionHead('Your copies', plans.length ? `${plans.length} cop${plans.length === 1 ? 'y' : 'ies'}, made every night` : null),
    plans.length ? moreList('div.stack', plans, (p) => planCard(p, refresh), { shown: 8 })
      : empty({ icon: 'copy', title: 'No copies yet' }, 'Pick folders to copy to another pool every night.'),
    h('div.bk-footnote', icon('lock'), h('span', 'Copies go into a folder called openhex-copies on the other pool. They are read-only, so a mistake here does not spread there.')));
}

export async function renderRestore(el, ctx) {
  const data = await get('/api/backup/plans');
  const refresh = () => renderRestore(el, ctx);
  const restores = data.plans.filter((p) => p.kind === 'restore');
  const start = h('button.primary', { type: 'button', onclick: action(() => restoreDialog(data, refresh)) }, icon('hard-drive-download'), 'Get files back');
  const top = head({ title: 'Get files back from a buddy', icon: 'hard-drive-download', tone: 'violet' },
    'Copy a backup from your buddy’s box into a new folder here. Your current folders are not touched.',
    ...(data.pools.length && data.connections.length ? [start] : []));
  if (!data.pools.length) { mount(el, top, needPool('Restoring')); return; }
  mount(el, top,
    h('div.notice', icon('lightbulb'), h('p', 'Only a few files or a recent mistake? ', link('/backup/undo', 'Undo points'), ' on this NAS are quicker.')),
    data.connections.length
      ? h('section.card.bk-help',
        cardHead('list-checks', 'violet', 'How getting files back works'),
        h('ol.bk-steps.bk-steps-row',
          h('li', h('strong', 'Pick the box'), h('span.hint', `One of your ${data.connections.length} paired box${data.connections.length === 1 ? '' : 'es'}.`)),
          h('li', h('strong', 'Pick the backup'), h('span.hint', 'OpenHex lists the backups it finds there.')),
          h('li', h('strong', 'Get a new folder'), h('span.hint', 'The files are copied into a new folder here. Nothing is overwritten.'))))
      : empty({ icon: 'unplug', title: 'No buddy paired' }, 'Pair with the box that holds your backup. After a new install, pair again the same way.',
        h('button.primary', { type: 'button', onclick: () => pairDialog(refresh) }, icon('link'), 'Pair with a buddy')),
    restores.length ? [sectionHead('Restores'), h('div.stack', restores.map((p) => planCard(p, refresh)))] : null);
}

async function restoreDialog(data, refresh) {
  const form = h('form.stack.bk-form', { autocomplete: 'off' });
  const connSel = h('select', data.connections.map((c) => h('option', { value: String(c.id) }, c.name)));
  const list = h('div.bk-pick', h('p.muted', 'Looking…'));
  const showAll = h('input', { type: 'checkbox' });
  const poolSel = h('select', data.pools.map((p) => h('option', { value: p }, p)));
  const name = h('input', { required: true, autocapitalize: 'off' });
  let remote = null;
  const fill = () => {
    if (!remote) return;
    const items = showAll.checked ? remote.all : remote.backups;
    if (!items.length) {
      list.replaceChildren(h('p.muted', showAll.checked ? 'That box has no folders.' : 'No OpenHex backups there. Tick “Show every folder” to pick another one.'));
      return;
    }
    list.replaceChildren(...items.map((d, i) => h('label.choice.bk-option',
      h('input', { type: 'radio', name: 'remote', value: d, checked: i === 0 }),
      tile('folder', 'violet'),
      h('span.bk-option-text', h('strong', baseName(d)), h('span.hint', d)))));
    if (!name.value) name.value = `${baseName(items[0])} restored`;
  };
  const load = async () => {
    list.replaceChildren(h('p.muted', 'Looking…'));
    try { remote = await get(`/api/backup/connections/${connSel.value}/datasets`); fill(); } catch (err) {
      remote = null; list.replaceChildren(h('div.notice.warn', h('p', err.message)));
    }
  };
  connSel.addEventListener('change', load);
  showAll.addEventListener('change', fill);
  list.addEventListener('change', (e) => { if (e.target.name === 'remote') name.value = `${baseName(e.target.value)} restored`; });
  form.append(field('From', connSel), h('fieldset.bk-fieldset', h('legend', 'Which backup?'), list,
    h('label.check.bk-under', showAll, h('span', 'Show every folder on that box'))),
    h('div.bk-grid2', field('Into pool', poolSel), field('Name of the new folder', name, 'A new folder is made. Nothing here is overwritten.')));
  await load();
  modal({ title: 'Get files back', wide: true, body: form, actions: [{ label: 'Copy back', primary: true, onclick: async () => {
    const picked = form.querySelector('input[name=remote]:checked');
    if (!picked) { toast('Pick a backup to copy back.', 'error'); return false; }
    const r = await post('/api/backup/plans', { kind: 'restore', connection: Number(connSel.value), remote_dataset: picked.value, pool: poolSel.value, folder_name: name.value.trim() });
    setTimeout(async () => {
      try {
        await followJob(r, 'Copying your files back…');
        const after = await get('/api/backup/plans').catch(() => null);
        const p = after && after.plans.find((x) => x.id === r.plan.id);
        summary('Your files are back', `They are in a new folder, ${r.folder}${p ? `, ${bytes(p.size)}` : ''}. Share it to open it from your computers.`);
      } catch (err) { toast(err.message, 'error'); }
      refresh();
    });
  } }] });
}

export function summary(title, text) {
  modal({ title, body: [
    h('div.bk-done', tile('circle-check', 'ok', true), h('p', text)),
    h('p', link('/shares', 'Go to shared folders', icon('arrow-right')))] });
}
