// /system/services: file sharing, remote access and UPS monitoring on or off.
import { h, mount, get, put, followJob, toast, pill, link, ApiError, icon } from '../../ui.js';
import { page, cardHead, switchFor } from './common.js';

const looks = {
  cifs: ['folder-open', 'accent'],
  nfs: ['folder-sync', 'teal'],
  ssh: ['square-terminal', 'violet'],
  ups: ['battery-charging', 'ok'],
};

export async function renderServices(el, ctx) {
  const list = await get('/api/system/services');
  const refresh = () => renderServices(el, ctx);
  const on = list.filter((s) => s.enabled).length;
  mount(el, page('services', { title: 'Services', text: 'Parts of TrueNAS that run in the background. Each one is on only when you need it.' },
    h('section.card.sys-section',
      cardHead('layers', 'accent', 'Background services', `${on} of ${list.length} turned on`),
      h('ul.sys-services', list.map((s) => serviceRow(s, refresh)))),
    h('p.hint.sys-footnote', icon('info'), h('span', 'Turning a service on also starts it every time the NAS starts. Shared folders are set up under ', link('/shares', 'Shares'), '.'))));
}

function serviceRow(s, refresh) {
  const toggle = h('input', { type: 'checkbox', checked: s.enabled, 'aria-label': `${s.title} on or off` });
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
  const [ic, tone] = looks[s.name] || ['cog', ''];
  return h('li.sys-service' + (s.enabled ? '.on' : ''),
    h('span.tone-tile' + (s.enabled && tone ? '.' + tone : ''), icon(ic)),
    h('div.sys-service-text',
      h('div.sys-service-title', h('strong', s.title), state),
      h('p.sys-row-help', s.about),
      s.name === 'ups' ? link('/system/ups', 'UPS setup', icon('chevron-right')) : null),
    h('label.sys-service-switch', switchFor(toggle)));
}
