// /system/ups: a battery backup (UPS) tells the NAS when the power is out,
// and the NAS shuts down cleanly before the battery runs flat.
import { h, mount, get, put, field, followJob, toast, action, pill, formData } from '../../ui.js';
import { head } from './common.js';

export async function renderUPS(el, ctx) {
  const u = await get('/api/system/ups');
  const refresh = () => renderUPS(el, ctx);

  const status = u.configured ? h('section.card.sys-section',
    h('div.row.spread', h('h2', 'Right now'), u.status ? pill(u.status.tone === 'ok' ? 'OK' : 'Check', u.status.tone) : pill(u.running ? 'Running' : 'Off', u.running ? 'ok' : 'muted')),
    h('p', u.status ? u.status.text : 'UPS monitoring is turned off, so the NAS will not shut down by itself in a power cut.'),
    u.driver_label ? h('p.hint', `Model: ${u.driver_label}. Connection: ${u.port === 'auto' ? 'found automatically (USB)' : u.port}.`) : null) : null;

  const intro = u.configured ? null : h('section.card.sys-section',
    h('h2', 'Set up a battery backup'),
    h('ol.sys-steps',
      h('li', 'Plug the UPS\'s USB data cable into the NAS (the cable that came with the UPS, not just the power cord).'),
      h('li', 'Pick your model below. Most USB models from APC, CyberPower and Eaton work with "Most USB battery backups".'),
      h('li', 'Choose when the NAS should shut down, then save.')),
    h('p.hint', 'No UPS? You can skip this. A UPS keeps the NAS running through short power cuts and protects your files from sudden power loss.'));

  // Model: the common USB choice, the current one, and search results.
  const model = h('select', { name: 'driver', required: true });
  const fill = (choices) => {
    const seen = new Set();
    const opts = [];
    const add = (id, label) => { if (id && !seen.has(id)) { seen.add(id); opts.push(h('option', { value: id, selected: id === (model.value || u.driver || u.usb_driver) }, label)); } };
    if (u.usb_driver) add(u.usb_driver, 'Most USB battery backups (APC, CyberPower, Eaton…)');
    if (u.driver) add(u.driver, u.driver_label || u.driver);
    for (const c of choices) add(c.id, c.label);
    model.replaceChildren(...opts);
  };
  fill([]);
  const search = h('input', { type: 'search', placeholder: 'Search, for example "Back-UPS" or "CP1500"', 'aria-label': 'Search UPS models', autocomplete: 'off' });
  let searchTimer = null;
  search.addEventListener('input', () => {
    clearTimeout(searchTimer);
    searchTimer = setTimeout(async () => {
      const q = search.value.trim();
      if (q.length < 2) return;
      try {
        const r = await get(`/api/system/ups/drivers?q=${encodeURIComponent(q)}`);
        fill(r.drivers);
        if (r.drivers.length) model.value = r.drivers[0].id;
        found.textContent = r.drivers.length ? `${r.drivers.length}${r.more ? '+' : ''} models found. Pick yours in the list above.` : 'No model matched. "Most USB battery backups" works for most.';
      } catch (err) { found.textContent = err.message; }
    }, 300);
  });
  const found = h('small.muted');

  const port = h('select', { name: 'port' }, u.ports.map((p) => h('option', { value: p, selected: p === (u.port || 'auto') },
    p === 'auto' ? 'Find it automatically (USB)' : `Serial port ${p}`)));
  const when = u.when || 'battery';
  const form = h('form.card.sys-form', { onsubmit: (e) => e.preventDefault() },
    h('h2', u.configured ? 'Settings' : 'Your UPS'),
    field('Model', model, 'If the UPS uses a USB cable, the first choice almost always works.'),
    h('div.field', search, found),
    field('Connection', port, 'USB models are found automatically. Pick a serial port only for an old serial-cable UPS.'),
    h('fieldset.sys-fieldset', h('legend', 'When the power goes out'),
      h('label.choice', h('input', { type: 'radio', name: 'when', value: 'battery', checked: when === 'battery' }),
        'Shut down after ', h('input.sys-minutes', { type: 'number', name: 'minutes', min: 1, max: 120, value: u.minutes || 5, 'aria-label': 'Minutes on battery' }), ' minutes on battery',
        h('br'), h('span.muted.sys-small', 'Recommended. Short power cuts do not shut the NAS down; long ones do, while there is battery left.')),
      h('label.choice', h('input', { type: 'radio', name: 'when', value: 'low', checked: when === 'low' }),
        'Shut down when the battery runs low', h('br'), h('span.muted.sys-small', 'Uses the most battery. Only if your UPS reports its battery level reliably.'))),
    h('label.check', h('input', { type: 'checkbox', name: 'on', checked: u.enabled || !u.configured }), 'Turn on UPS monitoring'),
    h('div.actions', h('button.primary', { type: 'submit', onclick: action(async (e) => {
      e.preventDefault();
      const f = formData(form);
      const reply = await put('/api/system/ups', { driver: model.value, port: f.port, when: f.when, minutes: Number(f.minutes) || 0, on: !!f.on });
      await followJob(reply, f.on ? 'Starting UPS monitoring' : 'Saving');
      toast(f.on ? 'Saved. The NAS now watches your UPS.' : 'Saved. UPS monitoring is off.');
      refresh();
    }) }, 'Save')));

  mount(el, head('ups', 'UPS (battery backup)', 'Shut down safely in a power cut.'), status, intro, form);
}
