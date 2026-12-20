// Dialogs for shared folders: create, edit, stop sharing, delete, Linux (NFS).
import { h, get, post, put, del, modal, confirmDialog, toast, field, bytes } from '../../ui.js';
import { enc, accessEditor, limitField, optionCheck } from './common.js';

const nameRule = /^[A-Za-z0-9][A-Za-z0-9 _.-]*$/;

// Checks a name in the browser; the server checks again.
export function nameProblem(n) {
  if (!n) return 'Give the shared folder a name.';
  if (n.length > 60) return 'Keep the name to 60 characters or fewer.';
  if (n.trim() !== n) return 'The name cannot start or end with a space.';
  if (!nameRule.test(n)) return 'Start with a letter or number and use only letters, numbers, spaces and _ . -';
  if (n.endsWith('.')) return 'The name cannot end with a dot.';
  return '';
}

function nameInput(value, error) {
  const input = h('input', { name: 'name', value: value || '', autocomplete: 'off', maxlength: '60', required: true,
    oninput: () => { error.textContent = nameProblem(input.value); } });
  return input;
}

async function peopleList(data) {
  return (data && data.people) || (await get('/api/shares')).people;
}

// New shared folder. existing: {name, pool} to share a folder that is already on a pool.
export async function createDialog(data, refresh, existing) {
  const err = h('p.error', { role: 'alert' });
  const name = nameInput(existing ? existing.name : '', err);
  if (existing) name.disabled = true;
  const desc = h('input', { name: 'description', maxlength: '200', placeholder: 'For example: holiday photos and school work' });
  const pools = data.pools || [];
  const pool = pools.length > 1 && !existing
    ? h('select', { name: 'pool' }, pools.map((p) => h('option', { value: p.name }, `${p.name}`))) : null;
  const who = accessEditor(data.people, { mode: 'everyone', write: true, people: [] });
  const limit = existing ? null : limitField(0);
  const tm = h('input', { type: 'checkbox', name: 'time_machine' });
  const body = [
    h('p.muted.sh-dialog-intro', existing ? `${existing.name} is already on pool ${existing.pool}. Choose who can use it and computers can open it again.`
      : 'A shared folder is a place on the NAS that computers and phones can open, like a drive of their own.'),
    h('div.sh-two',
      h('div', field('Name', name, 'This is the name computers show. You can change it later.'), err),
      field('Description (optional)', desc)),
    pool ? field('Keep it on pool', pool) : null,
    who.el,
    limit ? limit.el : null,
    optionCheck(tm, 'history', 'Use for Mac Time Machine backups',
      'Macs on your network can pick this folder as their backup disk. A size limit stops backups from filling the pool.'),
  ];
  modal({ title: existing ? `Share ${existing.name} again` : 'New shared folder', body, wide: true, actions: [
    { label: existing ? 'Share it' : 'Create', primary: true, onclick: async () => {
      const problem = nameProblem(name.value);
      if (problem) { err.textContent = problem; return false; }
      const req = {
        name: name.value, description: desc.value.trim(), access: who.value(),
        limit: limit ? limit.value() : 0, time_machine: tm.checked,
        pool: existing ? existing.pool : (pool ? pool.value : ''), existing: !!existing,
      };
      if (req.access.mode === 'people' && !req.access.people.length) { err.textContent = 'Choose at least one person, or let everyone use it.'; return false; }
      const s = await post('/api/shares', req);
      toast(`${s.name || req.name} is ready to use.`);
      refresh && refresh();
      return true;
    } },
  ] });
}

// Change a shared folder. people may be missing (fetched then).
export async function editDialog(s, data, refresh) {
  const people = await peopleList(data);
  const err = h('p.error', { role: 'alert' });
  const name = nameInput(s.name, err);
  const desc = h('input', { name: 'description', maxlength: '200', value: s.description || '' });
  const who = accessEditor(people, s.access);
  const limit = s.own_folder ? limitField(s.limit) : null;
  const ro = h('input', { type: 'checkbox', checked: s.readonly });
  const on = h('input', { type: 'checkbox', checked: s.enabled });
  modal({ title: `Edit ${s.name}`, wide: true, body: [
    h('div.sh-two',
      h('div', field('Name', name, s.own_folder ? 'The folder on the pool is renamed too, when nothing is using it.' : null), err),
      field('Description', desc)),
    who.el,
    limit ? limit.el : h('p.hint.sh-note', 'This shared folder is part of a bigger folder, so it has no size limit of its own.'),
    h('div.sh-checks',
      optionCheck(ro, 'lock', 'Read-only', 'Nobody can change files through the network, whatever they are allowed above.'),
      optionCheck(on, 'share-2', 'Shared', 'Untick to hide the folder from the network for a while without changing anything else.')),
  ], actions: [
    { label: 'Save', primary: true, onclick: async () => {
      const problem = nameProblem(name.value);
      if (problem) { err.textContent = problem; return false; }
      const req = { description: desc.value.trim(), readonly: ro.checked, enabled: on.checked };
      if (name.value !== s.name) req.name = name.value;
      if (limit) req.limit = limit.value();
      if (who.touched()) {
        req.access = who.value();
        if (req.access.mode === 'people' && !req.access.people.length) { err.textContent = 'Choose at least one person, or let everyone use it.'; return false; }
      }
      const v = await put(`/api/shares/${enc(s.name)}`, req);
      toast(`${v.name} was saved.`);
      refresh && refresh(v);
      return true;
    } },
  ] });
}

// Stop sharing: the files stay.
export async function stopDialog(s, refresh) {
  const ok = await confirmDialog({ title: `Stop sharing ${s.name}?`,
    text: `Computers and phones will no longer see ${s.name}. Its files stay on pool ${s.pool}, and you can share it again later.`,
    confirm: 'Stop sharing' });
  if (!ok) return;
  const r = await del(`/api/shares/${enc(s.name)}`, { delete_files: false });
  toast(r.message || `${s.name} is no longer shared.`);
  refresh && refresh();
}

// Delete the folder and every file in it.
export async function deleteDialog(s, refresh) {
  const ok = await confirmDialog({ title: `Delete ${s.name} and its files?`,
    text: `Every file in ${s.name} (${bytes(s.used)}) will be deleted for good. Snapshots of it go too. This cannot be undone.`,
    confirm: 'Delete folder and files', danger: true, typeToConfirm: s.name });
  if (!ok) return;
  const r = await del(`/api/shares/${enc(s.name)}`, { delete_files: true, confirm: s.name });
  toast(r.message || `${s.name} was deleted.`);
  refresh && refresh();
}

// Linux computers (NFS) for one shared folder.
export async function nfsDialog(s, refresh) {
  const [settings, list] = await Promise.all([get('/api/shares/settings'), get('/api/shares')]);
  const cur = s.nfs;
  const on = h('input', { type: 'checkbox', checked: !!cur });
  const nets = h('textarea', { rows: '3', 'aria-label': 'Allowed networks' },
    ((cur && cur.networks) || settings.suggested_networks || []).join('\n'));
  const ro = h('input', { type: 'checkbox', checked: !!(cur && cur.readonly) });
  const asUser = h('select', { 'aria-label': 'Treat Linux computers as' },
    h('option', { value: '' }, 'Their own user numbers (advanced)'),
    list.people.map((p) => h('option', { value: p.name, selected: !!(cur && cur.as_user === p.name) }, p.name)));
  const box = h('div.sh-nfs-box',
    field('Computers allowed in', nets, 'One network or address per line, such as 192.168.1.0/24 for a home network or 192.168.1.20 for one computer.'),
    field('Treat every Linux computer as', asUser, 'Pick a person so Linux computers can change files like that person. Otherwise Linux user numbers must match the NAS accounts.'),
    optionCheck(ro, 'lock', 'Read-only for Linux computers'));
  const sync = () => { box.hidden = !on.checked; };
  on.addEventListener('change', sync);
  sync();
  modal({ title: `Linux computers (NFS): ${s.name}`, wide: true, body: [
    h('p.muted.sh-dialog-intro', 'Linux computers can also open the folder the normal way (smb://). NFS is faster for Linux servers and media players, but it trusts the computers you list here instead of asking for a password.'),
    optionCheck(on, 'square-terminal', 'Let Linux computers mount this folder over NFS'),
    box,
  ], actions: [
    { label: 'Save', primary: true, onclick: async () => {
      const r = await put(`/api/shares/${enc(s.name)}/nfs`, {
        enabled: on.checked, readonly: ro.checked, as_user: asUser.value,
        networks: nets.value.split(/[\s,]+/).map((x) => x.trim()).filter(Boolean),
      });
      toast(r.message || 'Saved.');
      refresh && refresh();
      return true;
    } },
  ] });
}
