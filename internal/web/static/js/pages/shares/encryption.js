// Locked (encrypted) shared folders: the notice with Unlock on a locked
// folder, the folder page's Encryption row, and "New encrypted folder"
// (POST /api/shares/encrypted). The lock itself is the storage feature's:
// see ../storage/encryption.js.
import { h, post, modal, toast, action, field, icon, badge } from '../../ui.js';
import { accessEditor, limitField, plainRow } from './common.js';
import { nameProblem } from './dialogs.js';
import {
  unlockDialog, lockDialog, encryptionRoots, passphraseProblem, saveSecretDialog, MIN_PASSPHRASE,
} from '../storage/encryption.js';

// The encryption root a share's files sit under, or null.
export function rootOf(s, roots) {
  const ds = s.dataset || '';
  let best = null;
  for (const r of roots || []) {
    if ((ds === r.name || ds.startsWith(r.name + '/')) && (!best || r.name.length > best.name.length)) best = r;
  }
  return best;
}

// folderLockNotice(s, reload): what a locked folder shows at the top, with Unlock.
export function folderLockNotice(s, reload) {
  const target = s.dataset || s.pool;
  return h('div.notice.bad.sh-locked',
    icon('folder-lock'),
    h('div.notice-text', h('strong', `${s.name} is locked. `),
      'Its files cannot be read or changed, and computers cannot open it, until it is unlocked.'),
    target ? h('div.notice-actions',
      h('button.sm.primary', { type: 'button', onclick: action(() => unlockDialog(target, reload)) }, icon('lock-open'), 'Unlock')) : null);
}

// The Sharing card's row about the folder's lock, or null when it has none.
export function lockRow(s, roots, reload) {
  const r = rootOf(s, roots);
  if (!r) return null;
  const own = r.name === s.dataset;
  const what = own ? 'its own' : `pool ${r.name}'s`;
  const sub = r.locked
    ? `Locked with ${what} ${r.kind === 'key' ? 'key file' : 'passphrase'}.`
    : r.kind === 'key'
      ? `Encrypted with ${what} key file. TrueNAS unlocks it by itself when it starts.`
      : `Encrypted with ${what} passphrase.${own ? ' Lock it to keep the files unreadable until the passphrase is typed again.' : ''}`;
  let side = null;
  if (r.locked) side = h('button.sm.primary', { type: 'button', onclick: action(() => unlockDialog(r.name, reload)) }, 'Unlock');
  else if (r.kind === 'passphrase') side = h('button.sm', { type: 'button', onclick: action(() => lockDialog(r.name, reload)) }, own ? 'Lock' : 'Lock the pool');
  return plainRow({ media: r.locked ? 'lock' : 'lock-open', title: 'Encryption', sub, side: [r.locked ? badge('warn', 'Locked') : null, side] });
}

export { encryptionRoots };

// New encrypted folder: either the pool's own lock (the pool is encrypted)
// or a passphrase of its own.
export async function encryptedFolderDialog(data, refresh) {
  const roots = await encryptionRoots();
  const pools = (data.pools || []).map((p) => ({ ...p, root: roots.find((r) => r.name === p.name) || null }));
  const err = h('p.error', { role: 'alert' });
  const name = h('input', { name: 'name', autocomplete: 'off', maxlength: '60', required: true,
    oninput: () => { err.textContent = nameProblem(name.value); } });
  const desc = h('input', { name: 'description', maxlength: '200', placeholder: 'For example: tax papers and passports' });
  const pool = pools.length > 1 ? h('select', { name: 'pool' }, pools.map((p) => h('option', { value: p.name }, p.name))) : null;
  const poolOf = () => pools.find((p) => p.name === (pool ? pool.value : pools[0].name)) || pools[0];

  const usePool = h('input', { type: 'radio', name: 'sh_lock', value: 'pool' });
  const useOwn = h('input', { type: 'radio', name: 'sh_lock', value: 'own' });
  const poolLabel = h('span.sh-check-text', h('strong', 'Use the pool\'s lock'), h('span.hint'));
  const pass = h('input', { type: 'password', name: 'passphrase', autocomplete: 'new-password', 'aria-label': 'Passphrase' });
  const again = h('input', { type: 'password', name: 'again', autocomplete: 'new-password', 'aria-label': 'Type it again' });
  const passBox = h('div.sh-two.sh-enc-pass',
    field('Passphrase', pass, `At least ${MIN_PASSPHRASE} characters. You type it to open the folder after every restart.`),
    field('Type it again', again));
  const lockBox = h('fieldset.sh-enc-lock',
    h('legend', 'How it is locked'),
    h('label.check.sh-choice-row', usePool, poolLabel),
    h('label.check.sh-choice-row', useOwn,
      h('span.sh-check-text', h('strong', 'A passphrase of its own'),
        h('span.hint', 'Only people who know it can open the folder, even while the pool is unlocked. Lock it again at any time.'))),
    passBox);
  const sync = () => {
    const p = poolOf();
    const can = !!(p.root && !p.root.locked);
    usePool.disabled = !can;
    poolLabel.querySelector('.hint').textContent = p.root
      ? (p.root.locked ? `Pool ${p.name} is locked. Unlock it first.` : `Pool ${p.name} is encrypted with a ${p.root.kind === 'key' ? 'key file' : 'passphrase'}; the folder opens and locks with it.`)
      : `Pool ${p.name} is not encrypted.`;
    if (!can && usePool.checked) useOwn.checked = true;
    if (!usePool.checked && !useOwn.checked) (can ? usePool : useOwn).checked = true;
    passBox.hidden = !useOwn.checked;
  };
  usePool.addEventListener('change', sync);
  useOwn.addEventListener('change', sync);
  if (pool) pool.addEventListener('change', sync);
  sync();

  const who = accessEditor(data.people || [], { mode: 'everyone', write: true, people: [] });
  const limit = limitField(0);
  modal({ title: 'New encrypted folder', wide: true, body: [
    h('p.muted.sh-dialog-intro', 'A shared folder whose files are encrypted on the disks. While it is locked, nobody can read them.'),
    h('div.sh-two',
      h('div', field('Name', name, 'This is the name computers show.'), err),
      field('Description (optional)', desc)),
    pool ? field('Keep it on pool', pool) : null,
    lockBox,
    who.el,
    limit.el,
  ], actions: [
    { label: 'Create', primary: true, onclick: async () => {
      const problem = nameProblem(name.value);
      if (problem) { err.textContent = problem; name.focus(); return false; }
      const req = {
        name: name.value, description: desc.value.trim(), access: who.value(), limit: limit.value(),
        time_machine: false, pool: poolOf().name, lock: useOwn.checked ? 'own' : 'pool',
      };
      if (req.access.mode === 'people' && !req.access.people.length) { err.textContent = 'Choose at least one person, or let everyone use it.'; return false; }
      if (req.lock === 'own') {
        const p = passphraseProblem(pass.value, again.value);
        if (p) { err.textContent = p; pass.focus(); return false; }
        const ok = await saveSecretDialog({ name: `${req.pool}/${req.name}`, mode: 'passphrase', passphrase: pass.value, what: 'folder' });
        if (!ok) return false;
        req.passphrase = pass.value;
        req.saved = true;
      }
      try {
        const s = await post('/api/shares/encrypted', req);
        toast(`${s.name || req.name} is ready to use. Its files are encrypted.`);
      } catch (e) { err.textContent = e.message; return false; }
      if (refresh) refresh();
      return true;
    } },
  ] });
}
