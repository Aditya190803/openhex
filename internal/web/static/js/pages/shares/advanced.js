// Advanced settings for shared folders: a card that opens on demand with the
// file sharing server's name and workgroup, Linux (NFS) and folders for apps.
import { h, get, put, toast, field, action, loading, icon, badge } from '../../ui.js';
import { copyButton, optionCheck } from './common.js';

export function advancedSection(data, refresh) {
  const box = h('div.sh-adv-body', h('div.card-body', loading()));
  let loaded = false;
  const details = h('details.card.sh-advanced', {
    ontoggle: () => { if (details.open && !loaded) { loaded = true; fill(box, data, refresh); } },
  },
  h('summary.card-head',
    h('div.card-head-text', h('h2', 'Advanced settings'), h('p', 'The file sharing server, Linux computers (NFS) and folders for apps')),
    h('span.sh-adv-chev', { 'aria-hidden': 'true' }, icon('chevron-down'))),
  box);
  return details;
}

function part(title, state, ...body) {
  return h('section.card-body.sh-adv-part', h('div.sh-adv-part-head', h('h3', title), state), body);
}

async function fill(box, data, refresh) {
  let cfg;
  try { cfg = await get('/api/shares/settings'); } catch (e) {
    box.replaceChildren(h('div.card-body', h('p.error', e.message)));
    return;
  }
  const workgroup = h('input', { value: cfg.workgroup || '', maxlength: '15', autocomplete: 'off' });
  const desc = h('input', { value: cfg.description || '', maxlength: '100' });
  const mac = h('input', { type: 'checkbox', checked: !!cfg.mac_support });
  const save = h('button', { type: 'button', onclick: action(async () => {
    await put('/api/shares/settings', { workgroup: workgroup.value.trim(), description: desc.value.trim(), mac_support: mac.checked });
    toast('File sharing settings saved.');
  }) }, 'Save settings');
  const smbOn = cfg.smb && cfg.smb.running;
  const nfsOn = cfg.nfs && cfg.nfs.running;
  const paths = (data.shares || []).map((s) => h('tr',
    h('td.sh-path-name', s.name),
    h('td', h('code.sh-path', s.path)),
    h('td.sh-act', copyButton(s.path, null, 'Path copied.'))));
  box.replaceChildren(
    part('File sharing server', badge(smbOn ? 'ok' : 'neutral', smbOn ? 'Running' : 'Stopped'),
      h('p.sh-part-text', `Windows sees this NAS as ${cfg.netbios || 'the NAS'}.`),
      h('div.sh-two',
        field('Workgroup', workgroup, 'Leave this as WORKGROUP unless your Windows computers use another one.'),
        field('Description', desc, 'Shown next to the NAS in some network lists.')),
      optionCheck(mac, null, 'Mac extras', 'Faster browsing from Macs; needed for Time Machine backups.'),
      h('div.sh-part-actions', save)),
    part('Linux computers (NFS)', badge(nfsOn ? 'ok' : 'neutral', nfsOn ? 'Running' : 'Stopped'),
      h('p.sh-part-text', 'Linux computers can open any shared folder with smb:// like other computers. For Linux servers and media players, a folder can also be mounted over NFS: turn it on from the folder\'s page. OpenHex starts the NFS service when you turn NFS on for a folder.')),
    part('Shared folders for apps', null,
      h('p.sh-part-text', 'Apps can use the same files as your computers. When you install or edit an app, choose to use a folder on the NAS and enter its path from this list, for example for a media server or photo app. Give the app read-only use when it only needs to look at the files.')),
    paths.length
      ? h('div.table-wrap.sh-paths-wrap', h('table.table.sh-paths', h('thead', h('tr', h('th', 'Folder'), h('th', 'Path on the NAS'), h('th.sh-act', h('span.sr-only', 'Copy')))), h('tbody', paths)))
      : h('div.card-body', h('p.hint', 'Make a shared folder first.')));
  void refresh;
}
