// /vms: every virtual machine with its state and power buttons, plus Linux
// containers on TrueNAS versions that have them.
import { h, mount, get, post, link, empty, action, confirmDialog, followJob, toast, pill } from '../../ui.js';
import { statePill, resources, powerButtons, memText } from './common.js';

export async function renderList(el, ctx) {
  const data = await get('/api/vms');
  const refresh = () => renderList(el, ctx);
  const run = (fn) => action(async () => { await fn(); refresh(); });
  const canCreate = data.supported_api && data.virtualization.supported;

  const head = h('div.page-head',
    h('div', h('h1', 'Virtual machines'),
      h('p.muted.vm-lead', 'A virtual machine is a whole computer running inside your NAS, with its own Windows or Linux. Use it for software that does not come as an app.')),
    h('div.actions', canCreate
      ? link('/vms/new', h('span.button.primary', 'New virtual machine'))
      : null));

  const notices = [];
  if (!data.supported_api) notices.push(h('div.notice.warn', data.message));
  if (data.supported_api && !data.virtualization.supported) {
    notices.push(h('div.notice.warn.vm-novirt',
      h('div', h('strong', 'Virtual machines cannot run on this NAS yet. '), data.virtualization.message,
        data.virtualization.detail ? h('div.hint', `TrueNAS says: ${data.virtualization.detail}`) : null)));
  }

  let body;
  if (!data.vms.length) {
    body = data.supported_api ? empty('No virtual machines yet',
      'Make one to run Windows, Linux or Home Assistant OS right on your NAS.',
      canCreate ? link('/vms/new', h('span.button.primary', 'New virtual machine')) : null) : null;
  } else {
    body = h('div.vm-grid', data.vms.map((v) => h('section.card.vm-card',
      h('div.row.spread',
        h('h2.vm-name', link(`/vms/${v.id}`, v.name)),
        statePill(v)),
      v.description ? h('p.muted.vm-desc', v.description) : null,
      h('p.vm-res', resources(v)),
      h('p.hint', v.autostart ? 'Starts when the NAS starts.' : 'Starts only when you start it.'),
      v.iso ? h('p.hint', 'Installer disc is still inserted.') : null,
      h('div.row.vm-buttons', powerButtons(v, run, confirmDialog),
        link(`/vms/${v.id}`, h('span.button', 'Details'))))));
  }

  let containers = null;
  if (data.containers) {
    containers = h('section.card.vm-section',
      h('h2', 'Linux containers'),
      h('p.muted', 'Containers are lighter than virtual machines: they share the NAS\'s own Linux and start in a second. Making new ones from OpenHex is coming later; for now you can start and stop the ones you have.'),
      data.containers.length ? h('ul.list', data.containers.map((c) => h('li',
        h('span.grow', h('strong', c.name), c.description ? h('div.hint', c.description) : null),
        statePill(c),
        h('span.muted', c.memory_mib ? `${memText(c.memory_mib)} memory limit` : 'No memory limit'),
        c.running
          ? h('button.small', { type: 'button', onclick: run(async () => {
            await followJob(await post(`/api/vms/containers/${c.id}/power`, { action: 'stop' }), `Stopping ${c.name}…`);
            toast(`${c.name} stopped.`);
          }) }, 'Stop')
          : h('button.small.primary', { type: 'button', onclick: run(async () => {
            await post(`/api/vms/containers/${c.id}/power`, { action: 'start' });
            toast(`${c.name} started.`);
          }) }, 'Start'))))
        : h('p', pill('None yet', 'muted')));
  }

  mount(el, head, notices, body, containers);
}
