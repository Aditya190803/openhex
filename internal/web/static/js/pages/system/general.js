// /system/general: the NAS's name and time zone.
import { h, mount, get, put, field, toast, action } from '../../ui.js';
import { head } from './common.js';

export async function renderGeneral(el, ctx) {
  const g = await get('/api/system/general');
  const name = h('input', { name: 'hostname', value: g.hostname, required: true, maxlength: 63, autocomplete: 'off', spellcheck: 'false' });
  const zone = h('select', { name: 'timezone' }, g.timezones.map((z) => h('option', { value: z.id, selected: z.id === g.timezone }, z.label)));
  const form = h('form.card.sys-form', { onsubmit: (e) => e.preventDefault() },
    field('NAS name', name, 'How the NAS shows up on your network, for example in a Windows or Mac file browser. Letters, numbers and dashes, no spaces.'),
    field('Time zone', zone, 'Used for schedules (like integrity checks and backups) and the times in alerts.'),
    h('div.actions', h('button.primary', { type: 'submit', onclick: action(async (e) => {
      e.preventDefault();
      const body = {};
      if (name.value.trim() !== g.hostname) body.hostname = name.value.trim();
      if (zone.value !== g.timezone) body.timezone = zone.value;
      if (!Object.keys(body).length) { toast('Nothing changed.'); return; }
      await put('/api/system/general', body);
      toast(body.hostname ? 'Saved. Computers may take a minute to see the new name.' : 'Saved.');
      renderGeneral(el, ctx);
    }) }, 'Save')));
  mount(el, head('general', 'Name and time', 'The basics: what your NAS is called and which clock it follows.'), form);
}
