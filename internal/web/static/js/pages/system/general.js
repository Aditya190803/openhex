// /system/general: the NAS's name and time zone.
import { h, mount, get, put, toast, action, icon } from '../../ui.js';
import { page, cardHead, settingRow, cardFoot } from './common.js';

// The time on the NAS's clock in a time zone, as "14:05 on Tuesday".
function clockIn(zone) {
  try {
    return new Intl.DateTimeFormat(undefined, { timeZone: zone, hour: '2-digit', minute: '2-digit', weekday: 'long' }).format(new Date());
  } catch { return null; }
}

export async function renderGeneral(el, ctx) {
  const g = await get('/api/system/general');
  const name = h('input', { name: 'hostname', value: g.hostname, required: true, maxlength: 63, autocomplete: 'off', spellcheck: 'false' });
  const zone = h('select', { name: 'timezone' }, g.timezones.map((z) => h('option', { value: z.id, selected: z.id === g.timezone }, z.label)));
  const preview = h('span.sys-preview');
  const showName = () => { preview.textContent = name.value.trim() || g.hostname; };
  const clock = h('span.sys-row-help.sys-clock');
  const showClock = () => {
    const t = clockIn(zone.value);
    clock.replaceChildren(...(t ? [icon('clock-3'), `It is ${t} there now.`] : []));
  };
  name.addEventListener('input', showName);
  zone.addEventListener('change', showClock);
  showName();
  showClock();

  const zoneRow = settingRow('Time zone', 'Used for schedules (like integrity checks and backups) and the times in alerts.', zone);
  zoneRow.querySelector('.sys-row-text').append(clock);

  const form = h('form.card.sys-form', { onsubmit: (e) => e.preventDefault() },
    cardHead('server', 'accent', 'Identity and clock', 'Changes apply as soon as you save.'),
    h('div.sys-rows',
      settingRow('NAS name', h('span', 'How the NAS shows up on your network, for example in a Windows or Mac file browser. Letters, numbers and dashes, no spaces.',
        h('span.sys-row-note', icon('monitor'), 'Shows up as ', preview)), name),
      zoneRow),
    cardFoot(h('button.primary', { type: 'submit', onclick: action(async (e) => {
      e.preventDefault();
      const body = {};
      if (name.value.trim() !== g.hostname) body.hostname = name.value.trim();
      if (zone.value !== g.timezone) body.timezone = zone.value;
      if (!Object.keys(body).length) { toast('Nothing changed.'); return; }
      await put('/api/system/general', body);
      toast(body.hostname ? 'Saved. Computers may take a minute to see the new name.' : 'Saved.');
      renderGeneral(el, ctx);
    }) }, icon('check'), 'Save')));
  mount(el, page('general', { title: 'Name and time', text: 'The basics: what your NAS is called and which clock it follows.' }, form));
}
