// Advanced settings for shared folders (collapsed by default): the file
// sharing server's name and workgroup, Linux (NFS) and apps.
import { h, get, put, toast, field, action } from '../../ui.js';

export function advancedSection(data, refresh) {
  const box = h('div.sh-adv-body', h('p.muted', 'Loading…'));
  let loaded = false;
  const details = h('details.card.sh-section.sh-advanced', {
    ontoggle: () => { if (details.open && !loaded) { loaded = true; fill(box, data, refresh); } },
  }, h('summary', h('strong', 'Advanced')), box);
  return details;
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
  const save = h('button.primary', { type: 'button', onclick: action(async () => {
    await put('/api/shares/settings', { workgroup: workgroup.value.trim(), description: desc.value.trim(), mac_support: mac.checked });
    toast('File sharing settings saved.');
  }) }, 'Save');
  const paths = (data.shares || []).map((s) => h('li', h('strong', s.name), ': ', h('code', s.path)));
  box.replaceChildren(
    h('section.sh-adv-part',
      h('h3', 'File sharing server'),
      h('p.muted', `Windows sees this NAS as ${cfg.netbios || 'the NAS'}. File sharing is ${cfg.smb && cfg.smb.running ? 'running' : 'stopped'}.`),
      field('Workgroup', workgroup, 'Leave this as WORKGROUP unless your Windows computers use another one.'),
      field('Description', desc, 'Shown next to the NAS in some network lists.'),
      h('label.check', mac, h('span', h('strong', 'Mac extras'), h('br'), h('span.hint', 'Faster browsing from Macs; needed for Time Machine backups.'))),
      h('div.actions', save)),
    h('section.sh-adv-part',
      h('h3', 'Linux computers (NFS)'),
      h('p.muted', 'Linux computers can open any shared folder with smb:// like other computers. For Linux servers and media players, each folder can also be mounted over NFS: use the "Linux (NFS)" button on the folder. ',
        `The NFS service is ${cfg.nfs && cfg.nfs.running ? 'running' : 'stopped'}; OpenHex starts it when you turn NFS on for a folder.`)),
    h('section.sh-adv-part',
      h('h3', 'Shared folders for apps'),
      h('p.muted', 'Apps can use the same files as your computers. When you install or edit an app, choose to use a folder on the NAS and enter the folder\'s path below, for example for a media server or photo app. Give the app read-only use when it only needs to look at the files.'),
      paths.length ? h('ul.sh-paths', paths) : h('p.hint', 'Make a shared folder first.')));
  void refresh;
}
