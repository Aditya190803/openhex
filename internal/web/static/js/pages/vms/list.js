// /vms: every virtual machine with its state and power buttons, plus Linux
// containers on TrueNAS versions that have them.
import { h, mount, get, post, link, empty, action, confirmDialog, followJob, toast, icon, meter, pageHead } from '../../ui.js';
import { statePill, powerButtons, memText, osLook, chip, tile, cardHead } from './common.js';

export async function renderList(el, ctx) {
  const data = await get('/api/vms');
  const refresh = () => renderList(el, ctx);
  const run = (fn) => action(async () => { await fn(); refresh(); });
  const canCreate = data.supported_api && data.virtualization.supported;
  const newButton = () => link('/vms/new', h('span.button.primary', icon('plus'), 'New virtual machine'));

  const head = pageHead({
    title: 'Virtual machines', icon: 'monitor', help: 'vms',
    text: 'A virtual machine is a whole computer running inside your NAS, with its own Windows or Linux. Use it for software that does not come as an app.',
    actions: [canCreate ? newButton() : null],
  });

  const notices = [];
  if (!data.supported_api) notices.push(h('div.notice.warn', data.message));
  if (data.supported_api && !data.virtualization.supported) {
    notices.push(h('div.notice.warn.vm-novirt',
      h('div', h('strong', 'Virtual machines cannot run on this NAS yet. '), data.virtualization.message,
        data.virtualization.detail ? h('div.hint', `TrueNAS says: ${data.virtualization.detail}`) : null)));
  }

  let body;
  if (!data.vms.length) {
    body = data.supported_api ? empty({ icon: 'monitor', title: 'No virtual machines yet' },
      'Make one to run Windows, Linux or Home Assistant OS right on your NAS.',
      canCreate ? newButton() : null) : null;
  } else {
    body = [summary(data), h('div.vm-grid', data.vms.map((v) => vmCard(v, run)))];
  }

  let containers = null;
  if (data.containers) {
    containers = h('section.card.vm-section.vm-containers',
      cardHead('container', 'teal', 'Linux containers', h('span.count-badge', String(data.containers.length))),
      h('p.muted.vm-card-lead', 'Containers are lighter than virtual machines: they share the NAS\'s own Linux and start in a second. Making new ones from OpenHex is coming later; for now you can start and stop the ones you have.'),
      data.containers.length ? h('ul.list.vm-rows', data.containers.map((c) => h('li',
        tile('box', 'teal'),
        h('span.grow.vm-row-text', h('strong', c.name), c.description ? h('span.hint', c.description) : null),
        chip('memory-stick', c.memory_mib ? `${memText(c.memory_mib)} memory limit` : 'No memory limit'),
        statePill(c),
        c.running
          ? h('button.small', { type: 'button', onclick: run(async () => {
            await followJob(await post(`/api/vms/containers/${c.id}/power`, { action: 'stop' }), `Stopping ${c.name}…`);
            toast(`${c.name} stopped.`);
          }) }, icon('square'), 'Stop')
          : h('button.small.primary', { type: 'button', onclick: run(async () => {
            await post(`/api/vms/containers/${c.id}/power`, { action: 'start' });
            toast(`${c.name} started.`);
          }) }, icon('play'), 'Start'))))
        : h('div.vm-none', icon('container'), h('span', 'None yet')));
  }

  mount(el, head, notices, body, containers);
}

// Three numbers across the top: how many run, cores and memory handed out.
function summary(data) {
  const vms = data.vms;
  const host = data.host || {};
  const running = vms.filter((v) => v.running).length;
  const cores = vms.reduce((n, v) => n + (v.cpus || 0), 0);
  const mem = vms.reduce((n, v) => n + (v.memory_mib || 0), 0);
  const stat = (name, tone, label, value, note, extra) => h('div.card.vm-stat',
    h('div.vm-stat-head', tile(name, tone), h('span', label)),
    h('div.big-number', value), note ? h('p.vm-stat-note', note) : null, extra || null);
  return h('div.vm-stats',
    stat('activity', 'ok', 'Running now', [String(running), h('span.vm-of', ` of ${vms.length}`)],
      running ? `${running === 1 ? 'One is' : `${running} are`} switched on.` : 'All are switched off.'),
    stat('cpu', 'accent', 'Processor cores given', String(cores),
      host.cores ? `Your NAS has ${host.cores} in total.` : null),
    stat('memory-stick', 'violet', 'Memory given', memText(mem),
      host.memory_known && host.memory_mib ? `Of ${memText(host.memory_mib)} in your NAS.` : null,
      host.memory_known && host.memory_mib ? meter(mem, host.memory_mib) : null));
}

function vmCard(v, run) {
  const look = osLook(v);
  const to = `/vms/${v.id}`;
  return h('section.card.vm-card' + (v.running ? '.is-running' : v.paused ? '.is-paused' : ''),
    h('div.vm-card-top',
      h('span.vm-os.' + look.tone, icon(look.icon)),
      h('div.vm-card-name',
        h('h2.vm-name', { title: v.name }, link(to, v.name)),
        h('p.vm-desc', v.description || look.label || 'Virtual machine')),
      statePill(v)),
    h('div.vm-chips',
      chip('cpu', `${v.cpus} ${v.cpus === 1 ? 'core' : 'cores'}`, `${v.cpus} processor ${v.cpus === 1 ? 'core' : 'cores'}`),
      chip('memory-stick', memText(v.memory_mib), `${memText(v.memory_mib)} memory`),
      v.disks ? chip('hard-drive', `${v.disks} ${v.disks === 1 ? 'disk' : 'disks'}`) : null),
    h('ul.vm-notes',
      h('li', icon(v.autostart ? 'zap' : 'clock'), v.autostart ? 'Starts when the NAS starts.' : 'Starts only when you start it.'),
      v.iso ? h('li.warn', icon('disc-3'), 'Installer disc is still inserted.') : null),
    h('div.vm-card-foot',
      h('div.vm-buttons', powerButtons(v, run, confirmDialog, true)),
      link(to, h('span.button.small.ghost.vm-details', 'Details', icon('chevron-right')))));
}
