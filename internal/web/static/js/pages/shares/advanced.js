// Advanced settings for shared folders (collapsed by default): the file
// sharing server's name and workgroup, Linux (NFS) and apps.
import { h, get, put, toast, field, action, icon, pill, loading } from '../../ui.js';
import { copyButton, optionCheck } from './common.js';

export function advancedSection(data, refresh) {
  const box = h('div.sh-adv-body', loading());
  let loaded = false;
  const details = h('details.card.sh-section.sh-advanced', {
    ontoggle: () => { if (details.open && !loaded) { loaded = true; fill(box, data, refresh); } },
  }, h('summary',
    h('span.tone-tile', icon('sliders-horizontal')),
    h('span.sh-adv-title', h('strong', 'Advanced'), h('span.sh-sub', 'File sharing server, Linux computers (NFS) and folders for apps'))), box);
  return details;
}

function part(ico, tone, title, status, ...body) {
  return h('section.sh-adv-part',
    h('div.sh-adv-head', h('span.tone-tile.' + tone, icon(ico)), h('h3', title), status || null),
    h('div.sh-adv-content', body));
}

const running = (svc) => (svc && svc.running ? pill('Running', 'ok') : pill('Stopped', 'muted'));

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
  }) }, icon('save'), 'Save');
  const paths = (data.shares || []).map((s) => h('li',
    h('span.sh-row-ico', icon('folder')),
    h('span.sh-row-text', h('strong', s.name), h('code', s.path)),
    copyButton(s.path)));
  box.replaceChildren(
    part('server', 'accent', 'File sharing server', running(cfg.smb),
      h('p.sh-sub', `Windows sees this NAS as ${cfg.netbios || 'the NAS'}. File sharing is ${cfg.smb && cfg.smb.running ? 'running' : 'stopped'}.`),
      h('div.sh-two',
        field('Workgroup', workgroup, 'Leave this as WORKGROUP unless your Windows computers use another one.'),
        field('Description', desc, 'Shown next to the NAS in some network lists.')),
      optionCheck(mac, 'laptop', 'Mac extras', 'Faster browsing from Macs; needed for Time Machine backups.'),
      h('div.actions', save)),
    part('square-terminal', 'teal', 'Linux computers (NFS)', running(cfg.nfs),
      h('p.sh-sub', 'Linux computers can open any shared folder with smb:// like other computers. For Linux servers and media players, each folder can also be mounted over NFS: use the "Linux (NFS)" button on the folder. ',
        `The NFS service is ${cfg.nfs && cfg.nfs.running ? 'running' : 'stopped'}; OpenHex starts it when you turn NFS on for a folder.`)),
    part('layout-grid', 'violet', 'Shared folders for apps', null,
      h('p.sh-sub', 'Apps can use the same files as your computers. When you install or edit an app, choose to use a folder on the NAS and enter the folder\'s path below, for example for a media server or photo app. Give the app read-only use when it only needs to look at the files.'),
      paths.length ? h('ul.list.sh-rows.sh-paths', paths) : h('p.hint', 'Make a shared folder first.')));
  void refresh;
}
