// /system/services: file sharing, remote access and UPS monitoring on or off.
import { h, mount, get, put, followJob, toast, pill, link, ApiError } from '../../ui.js';
import { head } from './common.js';

export async function renderServices(el, ctx) {
  const list = await get('/api/system/services');
  const refresh = () => renderServices(el, ctx);
  mount(el,
    head('services', 'Services', 'Parts of TrueNAS that run in the background. Each one is on only when you need it.'),
    h('section.card.sys-section',
      h('ul.list', list.map((s) => serviceRow(s, refresh)))),
    h('p.hint', 'Turning a service on also starts it every time the NAS starts. Shared folders are set up under ', link('/shares', 'Shares'), '.'));
}

function serviceRow(s, refresh) {
  const toggle = h('input.sys-switch', { type: 'checkbox', checked: s.enabled, 'aria-label': `${s.title} on or off` });
  toggle.addEventListener('change', async () => {
    toggle.disabled = true;
    const on = toggle.checked;
    try {
      await followJob(await put(`/api/system/services/${encodeURIComponent(s.name)}`, { on }), on ? `Starting ${s.title}` : `Stopping ${s.title}`);
      toast(on ? `${s.title} is on.` : `${s.title} is off.`);
    } catch (err) {
      toggle.checked = !on;
      toast(err instanceof ApiError ? err.message : String(err), 'error');
    } finally {
      toggle.disabled = false;
      refresh();
    }
  });
  const state = s.running ? pill('Running', 'ok') : s.enabled ? pill('Not running', 'warn') : pill('Off', 'muted');
  return h('li.sys-service',
    h('label.sys-toggle', toggle, h('span.sys-switch-track', { 'aria-hidden': 'true' })),
    h('div.grow', h('div.row', h('strong', s.title), state), h('p.muted.sys-small', s.about),
      s.name === 'ups' ? link('/system/ups', 'UPS setup') : null));
}
