// Advanced settings for shared folders (collapsed by default): the file
// sharing server's name and workgroup, Linux (NFS) and folders for apps.
import { h, get, put, toast, field, action, loading } from '../../ui.js';
import { copyButton, optionCheck } from './common.js';

export function advancedSection(data, refresh) {
  const box = h('div.card.sh-adv-body', loading());
  let loaded = false;
  const details = h('details.sh-section.sh-advanced', {
    ontoggle: () => { if (details.open && !loaded) { loaded = true; fill(box, data, refresh); } },
  }, h('summary', h('span.sh-adv-title', 'Advanced settings'), h('span.sh-adv-sub', 'The file sharing server, Linux computers (NFS) and folders for apps')), box);
  return details;
}

function part(title, ...body) {
  return h('section.sh-adv-part', h('h3', title), body);
}

async function fill(box, data, refresh) {
  let cfg;
  try { cfg = await get('/api/shares/settings'); } catch (e) {
    box.replaceChildren(h('p.error', e.message));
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
    h('td', s.name),
    h('td', h('code', s.path)),
    h('td.sh-act', copyButton(s.path, 'Copy', 'Path copied.'))));
  box.replaceChildren(
    part('File sharing server',
      h('p.sh-part-text', `Windows sees this NAS as ${cfg.netbios || 'the NAS'}. File sharing is ${smbOn ? 'running' : 'stopped'}.`),
      h('div.sh-two',
        field('Workgroup', workgroup, 'Leave this as WORKGROUP unless your Windows computers use another one.'),
        field('Description', desc, 'Shown next to the NAS in some network lists.')),
      optionCheck(mac, null, 'Mac extras', 'Faster browsing from Macs; needed for Time Machine backups.'),
      h('div.actions', save)),
    part('Linux computers (NFS)',
      h('p.sh-part-text', 'Linux computers can open any shared folder with smb:// like other computers. For Linux servers and media players, a folder can also be mounted over NFS: turn it on from the folder\'s page. ',
        `The NFS service is ${nfsOn ? 'running' : 'stopped'}; OpenHex starts it when you turn NFS on for a folder.`)),
    part('Shared folders for apps',
      h('p.sh-part-text', 'Apps can use the same files as your computers. When you install or edit an app, choose to use a folder on the NAS and enter its path from this list, for example for a media server or photo app. Give the app read-only use when it only needs to look at the files.'),
      paths.length
        ? h('table.table.sh-paths', h('thead', h('tr', h('th', 'Folder'), h('th', 'Path on the NAS'), h('th.sh-act', h('span.sr-only', 'Copy')))), h('tbody', paths))
        : h('p.hint', 'Make a shared folder first.')));
  void refresh;
}
