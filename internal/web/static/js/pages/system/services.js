// /system/services: file sharing, remote access and UPS monitoring on or off.
import { h, mount, get, put, followJob, toast, pill, link, ApiError } from '../../ui.js';
import { page, panel, switchFor } from './common.js';

export async function renderServices(el, ctx) {
  const list = await get('/api/system/services');
  const refresh = () => renderServices(el, ctx);
  const on = list.filter((s) => s.enabled).length;
  mount(el, page('services', { title: 'Services', text: `Parts of TrueNAS that run in the background, each on only when you need it. ${on ? `${on} of ${list.length} are turned on.` : 'All are turned off.'}` },
    panel(h('ul.sys-list', list.map((s) => serviceRow(s, refresh)))),
    h('p.sys-note', 'Turning a service on also starts it every time the NAS starts. Shared folders themselves are set up under ', link('/shares', 'Shared folders'), '.')));
}

function serviceRow(s, refresh) {
  const toggle = h('input', { type: 'checkbox', checked: s.enabled, 'aria-label': `${s.title} on or off` });
  toggle.addEventListener('change', async () => {
    toggle.disabled = true;
    const on = toggle.checked;
    try {
      await followJob(await put(`/api/system/services/${encodeURIComponent(s.name)}`, { on }), on ? `Starting ${s.title}` : `Stopping ${s.title}`);
      toast(on ? `${s.title} turned on.` : `${s.title} turned off.`);
    } catch (err) {
      toggle.checked = !on;
      toast(err instanceof ApiError ? err.message : String(err), 'error');
    } finally {
      toggle.disabled = false;
      refresh();
    }
  });
  const state = s.running ? pill('Running', 'ok') : s.enabled ? pill('Not running', 'warn') : pill('Off', 'muted');
  return h('li.sys-item',
    h('div.sys-item-main',
      h('span.sys-item-title', s.title),
      h('span.sys-item-sub', s.about),
      s.name === 'ups' ? link('/system/ups', 'Set up the UPS') : null),
    h('span.sys-item-state', state),
    h('label.sys-item-act', switchFor(toggle)));
}
