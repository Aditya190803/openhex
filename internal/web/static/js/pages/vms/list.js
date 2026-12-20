// /vms: every virtual machine with its state and one power button, plus Linux
// containers on TrueNAS versions that have them.
import { h, mount, get, post, link, empty, action, followJob, toast, pageHead } from '../../ui.js';
import { statePill, rowAction, memText, coresText, osLabel } from './common.js';

export async function renderList(el, ctx) {
  const data = await get('/api/vms');
  const refresh = () => renderList(el, ctx);
  const run = (fn) => action(async () => { await fn(); refresh(); });
  const canCreate = data.supported_api && data.virtualization.supported;
  const newButton = () => link('/vms/new', h('span.button.primary', 'New virtual machine'));

  const head = pageHead({
    title: 'Virtual machines', help: 'vms',
    text: data.vms.length ? summary(data)
      : 'A virtual machine is a whole computer running inside your NAS, with its own Windows or Linux. Use it for software that does not come as an app.',
    actions: [canCreate ? newButton() : null],
  });

  const notices = [];
  if (!data.supported_api) notices.push(h('div.notice.warn', h('p', data.message)));
  if (data.supported_api && !data.virtualization.supported) {
    notices.push(h('div.notice.warn',
      h('p', h('strong', 'Virtual machines cannot run on this NAS yet. '), data.virtualization.message,
        data.virtualization.detail ? h('span.vm-detail', ` TrueNAS says: ${data.virtualization.detail}`) : null)));
  }

  let body = null;
  if (!data.vms.length) {
    if (data.supported_api) {
      body = empty({ title: 'No virtual machines yet' },
        'Make one to run Windows, Linux or Home Assistant OS right on your NAS.',
        canCreate ? newButton() : null);
    }
  } else {
    body = h('div.card.vm-panel', h('ul.list.vm-list.vm-cols', data.vms.map((v) => vmRow(v, run))));
  }

  mount(el, head, notices, body, data.containers ? containers(data.containers, run) : null);
}

// The page head's sentence: how many there are, how many run, and what they are given.
function summary(data) {
  const vms = data.vms;
  const host = data.host || {};
  const running = vms.filter((v) => v.running).length;
  const cores = vms.reduce((n, v) => n + (v.cpus || 0), 0);
  const mem = vms.reduce((n, v) => n + (v.memory_mib || 0), 0);
  const count = vms.length === 1 ? 'One virtual machine' : `${vms.length} virtual machines`;
  const runs = !running ? (vms.length === 1 ? 'turned off' : 'all turned off') : running === vms.length ? (vms.length === 1 ? 'running' : 'all running') : `${running} running`;
  const who = vms.length === 1 ? 'It has' : 'Together they have';
  const coresPart = host.cores ? `${cores} of the NAS's ${host.cores} processor cores` : coresText(cores).replace('core', 'processor core');
  const memPart = host.memory_known && host.memory_mib ? `${memText(mem)} of its ${memText(host.memory_mib)} memory` : `${memText(mem)} of memory`;
  return `${count}, ${runs}. ${who} ${coresPart} and ${memPart}.`;
}

function vmRow(v, run) {
  const to = `/vms/${v.id}`;
  const runs = v.description || osLabel(v) || 'Virtual machine';
  return h('li.vm-item',
    h('div.vm-item-main',
      link(to, h('span.vm-item-name', v.name)),
      h('span.vm-item-sub', runs, v.iso ? '. The installer disc is still inserted.' : '')),
    h('span.vm-item-size', `${coresText(v.cpus)}, ${memText(v.memory_mib)}`),
    h('span.vm-item-state', statePill(v)),
    h('span.vm-item-act', rowAction(v, run)));
}

function containers(list, run) {
  const row = (c) => h('li.vm-item',
    h('div.vm-item-main',
      h('span.vm-item-name', c.name),
      c.description ? h('span.vm-item-sub', c.description) : null),
    h('span.vm-item-size', c.memory_mib ? `${memText(c.memory_mib)} memory limit` : 'No memory limit'),
    h('span.vm-item-state', statePill(c)),
    h('span.vm-item-act', c.running
      ? h('button.small', { type: 'button', onclick: run(async () => {
        await followJob(await post(`/api/vms/containers/${c.id}/power`, { action: 'stop' }), `Stopping ${c.name}…`);
        toast(`${c.name} stopped.`);
      }) }, 'Stop')
      : h('button.small', { type: 'button', onclick: run(async () => {
        await post(`/api/vms/containers/${c.id}/power`, { action: 'start' });
        toast(`${c.name} started.`);
      }) }, 'Start')));
  return h('section.vm-section',
    h('h2', 'Linux containers'),
    h('p.vm-lead', 'Containers are lighter than virtual machines: they share the NAS\'s own Linux and start in a second. You can start and stop the ones you have here; making new ones from OpenHex comes later.'),
    list.length ? h('div.card.vm-panel', h('ul.list.vm-list.vm-cols', list.map(row)))
      : h('p.muted', 'There are no containers on this NAS.'));
}
