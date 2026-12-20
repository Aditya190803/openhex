// /vms: every virtual machine with its state and one power button, plus Linux
// containers on TrueNAS versions that have them.
import { h, mount, get, post, link, empty, action, followJob, toast, pageHead, card, notice, icon } from '../../ui.js';
import { statePill, rowAction, memText, coresText, osLabel, osIcon } from './common.js';

export async function renderList(el, ctx) {
  const data = await get('/api/vms');
  const refresh = () => renderList(el, ctx);
  const run = (fn) => action(async () => { await fn(); refresh(); });
  const canCreate = data.supported_api && data.virtualization.supported;
  const newButton = () => link('/vms/new', h('span.button.primary', icon('plus'), 'New virtual machine'));

  const head = pageHead({
    title: 'Virtual machines', help: 'vms',
    text: data.vms.length ? summary(data)
      : 'Whole computers running inside your NAS, each with its own Windows or Linux.',
    actions: [canCreate ? newButton() : null],
  });

  const notices = [];
  if (!data.supported_api) notices.push(notice('warn', data.message));
  if (data.supported_api && !data.virtualization.supported) {
    notices.push(notice('warn', [h('strong', 'Virtual machines cannot run on this NAS yet. '), data.virtualization.message,
      data.virtualization.detail ? h('span.vm-detail', ` TrueNAS says: ${data.virtualization.detail}`) : null]));
  }

  let body = null;
  if (!data.vms.length) {
    if (data.supported_api) {
      body = card({},
        empty({ icon: 'monitor', title: 'No virtual machines yet' },
          'Make one to run Windows, Linux or Home Assistant OS right on your NAS, for software that does not come as an app.',
          canCreate ? newButton() : null));
    }
  } else {
    body = card({ cls: 'flush vm-table-card' }, table(data.vms.map((v) => vmRow(v, run))));
  }

  mount(el, head, notices, h('div.stack', body, data.containers ? containers(data.containers, run) : null));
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

// The kit table: name with its icon, processor, memory, state, one action.
function table(rows, { first = 'Name' } = {}) {
  return h('div.table-wrap', h('table.table.vm-table',
    h('thead', h('tr',
      h('th', first),
      h('th.num.vm-col-size', 'Processor'),
      h('th.num.vm-col-size', 'Memory'),
      h('th.vm-col-state', 'Status'),
      h('th.vm-col-act', h('span.sr-only', 'Action')))),
    h('tbody', rows)));
}

function nameCell(to, ic, name, sub, size, state) {
  return h('td', h('div.cell-media',
    h('span.vm-os', icon(ic)),
    h('div.vm-name',
      to ? link(to, h('span', { title: name }, name)) : h('span.vm-name-text', { title: name }, name),
      h('span.vm-sub', sub),
      h('span.vm-sub.vm-phone-size', h('span', size), state))));
}

function vmRow(v, run) {
  const runs = v.description || osLabel(v) || 'Virtual machine';
  const sub = v.iso ? `${runs}. Installer disc inserted.` : runs;
  return h('tr',
    nameCell(`/vms/${v.id}`, osIcon(v), v.name, sub, `${coresText(v.cpus)}, ${memText(v.memory_mib)}`, statePill(v)),
    h('td.num.vm-col-size', coresText(v.cpus)),
    h('td.num.vm-col-size', memText(v.memory_mib)),
    h('td.vm-col-state', statePill(v)),
    h('td.vm-col-act', rowAction(v, run)));
}

function containers(list, run) {
  const row = (c) => h('tr',
    nameCell(null, 'container', c.name, c.description || 'Linux container', c.memory_mib ? `${memText(c.memory_mib)} memory limit` : 'No memory limit', statePill(c)),
    h('td.num.vm-col-size', '–'),
    h('td.num.vm-col-size', c.memory_mib ? memText(c.memory_mib) : 'No limit'),
    h('td.vm-col-state', statePill(c)),
    h('td.vm-col-act', c.running
      ? h('button.sm', { type: 'button', onclick: run(async () => {
        await followJob(await post(`/api/vms/containers/${c.id}/power`, { action: 'stop' }), `Stopping ${c.name}…`);
        toast(`${c.name} stopped.`);
      }) }, 'Stop')
      : h('button.sm', { type: 'button', onclick: run(async () => {
        await post(`/api/vms/containers/${c.id}/power`, { action: 'start' });
        toast(`${c.name} started.`);
      }) }, 'Start')));
  return card({ title: 'Linux containers', sub: 'Lighter than virtual machines: they share the NAS\'s own Linux and start in a second. Making new ones from OpenHex comes later.', cls: 'vm-table-card' },
    list.length ? table(list.map(row), { first: 'Container' })
      : empty({ icon: 'container', title: 'No containers' }, 'There are no Linux containers on this NAS.'));
}
