// /system/services: file sharing, remote access and UPS monitoring on or off.
import { h, mount, get, put, followJob, toast, badge, link, ApiError, card, list } from '../../ui.js';
import { page, switchFor, staticRow } from './common.js';

const icons = { cifs: 'folder-open', smb: 'folder-open', nfs: 'folder', ssh: 'terminal', ups: 'battery-charging' };

export async function renderServices(el, ctx) {
  const all = await get('/api/system/services');
  const refresh = () => renderServices(el, ctx);
  const on = all.filter((s) => s.enabled).length;
  const sharesLink = link('/shares', 'Shared folders');
  mount(el, page('services', { title: 'Services', text: 'Parts of TrueNAS that run in the background, each on only when you need it.' },
    card({ title: 'Background services', sub: on ? `${on} of ${all.length} turned on. A service that is on also starts every time the NAS starts.` : 'All turned off.',
      foot: h('span.grow', 'Shared folders themselves are set up under ', sharesLink, '.'), cls: 'sys-services' },
    list(all.map((s) => serviceRow(s, refresh))))));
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
  const state = s.running ? badge('ok', 'Running') : s.enabled ? badge('warn', 'Not running') : badge('neutral', 'Off');
  let setup = null;
  if (s.name === 'ups') { setup = link('/system/ups', 'Set up'); setup.className = 'button sm ghost'; }
  return staticRow({ media: icons[s.name] || 'cog', title: s.title, sub: s.about,
    side: [state, setup, h('label.sys-switch-wrap', switchFor(toggle))], cls: 'sys-wrap' });
}
