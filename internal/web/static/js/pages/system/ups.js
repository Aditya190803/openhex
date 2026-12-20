// /system/ups: a battery backup (UPS) tells the NAS when the power is out,
// and the NAS shuts down cleanly before the battery runs flat.
import { h, mount, get, put, followJob, toast, action, badge, formData, card, kvList } from '../../ui.js';
import { page, rows, settingRow, switchFor, formCard } from './common.js';

export async function renderUPS(el, ctx) {
  const u = await get('/api/system/ups');
  const refresh = () => renderUPS(el, ctx);

  const statusPill = u.status ? badge(u.status.tone === 'ok' ? 'ok' : u.status.tone, u.status.tone === 'ok' ? 'OK' : 'Check')
    : badge(u.running ? 'ok' : 'neutral', u.running ? 'Running' : 'Off');
  const status = u.configured ? card({ title: 'Right now' }, kvList([
    ['Status', h('span.sys-status', statusPill,
      h('span.sys-status-text', u.status ? u.status.text : 'UPS monitoring is turned off, so the NAS will not shut down by itself in a power cut.'))],
    ['Model', u.driver_label || null],
    ['Connection', u.driver_label ? (u.port === 'auto' ? 'Found automatically (USB)' : u.port) : null],
    ['Shuts down', u.driver_label ? (u.when === 'low' ? 'When the battery runs low' : `After ${u.minutes} minute${u.minutes === 1 ? '' : 's'} on battery`) : null],
  ])) : null;

  const intro = u.configured ? null : card({ title: 'Set up a battery backup', sub: 'Three steps, about two minutes. A UPS keeps the NAS running through short power cuts and protects your files from sudden power loss. No UPS? You can skip this.' },
    h('ol.sys-steps',
      h('li', h('strong', 'Plug in the data cable. '), 'Connect the UPS\'s USB cable to the NAS: the cable that came with the UPS, not just the power cord.'),
      h('li', h('strong', 'Pick your model. '), 'Most USB models from APC, CyberPower and Eaton work with "Most USB battery backups".'),
      h('li', h('strong', 'Choose when to shut down. '), 'Then save.')));

  // Model: the common USB choice, the current one, and search results.
  const model = h('select', { name: 'driver', required: true });
  const fill = (choices) => {
    const seen = new Set();
    const opts = [];
    const add = (id, label) => { if (id && !seen.has(id)) { seen.add(id); opts.push(h('option', { value: id, selected: id === (model.value || u.driver || u.usb_driver) }, label)); } };
    if (u.usb_driver) add(u.usb_driver, 'Most USB battery backups (APC, CyberPower, Eaton and others)');
    if (u.driver) add(u.driver, u.driver_label || u.driver);
    for (const c of choices) add(c.id, c.label);
    model.replaceChildren(...opts);
  };
  fill([]);
  const found = h('span.sys-row-help.sys-found');
  const search = h('input', { type: 'search', placeholder: 'For example Back-UPS or CP1500', 'aria-label': 'Search UPS models', autocomplete: 'off' });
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
        found.textContent = r.drivers.length ? `${r.drivers.length}${r.more ? '+' : ''} models found. Pick yours in the Model list.` : 'No model matched. "Most USB battery backups" works for most.';
      } catch (err) { found.textContent = err.message; }
    }, 300);
  });

  const port = h('select', { name: 'port' }, u.ports.map((p) => h('option', { value: p, selected: p === (u.port || 'auto') },
    p === 'auto' ? 'Find it automatically (USB)' : `Serial port ${p}`)));
  const when = u.when || 'battery';
  const onBox = h('input', { type: 'checkbox', name: 'on', checked: u.enabled || !u.configured, 'aria-label': 'Turn on UPS monitoring' });
  const searchRow = settingRow('Find your model', 'Type part of its name, for example Back-UPS or CP1500.', search);
  searchRow.querySelector('.sys-row-text').append(found);
  const choices = h('div.sys-choices', { role: 'radiogroup', 'aria-label': 'When the power goes out' },
    h('label.choice.sys-choice', h('input', { type: 'radio', name: 'when', value: 'battery', checked: when === 'battery' }),
      h('span.sys-choice-text',
        h('span.sys-choice-line', 'Shut down after ', h('input.sys-minutes', { type: 'number', name: 'minutes', min: 1, max: 120, value: u.minutes || 5, 'aria-label': 'Minutes on battery' }), ' minutes on battery'),
        h('span.hint', 'Recommended. Short power cuts do not shut the NAS down; long ones do, while there is battery left.'))),
    h('label.choice.sys-choice', h('input', { type: 'radio', name: 'when', value: 'low', checked: when === 'low' }),
      h('span.sys-choice-text',
        h('span.sys-choice-line', 'Shut down when the battery runs low'),
        h('span.hint', 'Uses the most battery. Only if your UPS reports its battery level reliably.'))));
  const save = h('button.primary', { type: 'submit', onclick: action(async (e) => {
    e.preventDefault();
    const f = formData(form);
    const reply = await put('/api/system/ups', { driver: model.value, port: f.port, when: f.when, minutes: Number(f.minutes) || 0, on: !!f.on });
    await followJob(reply, f.on ? 'Starting UPS monitoring' : 'Saving');
    toast(f.on ? 'Changes saved. The NAS now watches your UPS.' : 'Changes saved. UPS monitoring is off.');
    refresh();
  }) }, 'Save changes');
  const form = formCard({ title: u.configured ? 'Settings' : 'Your UPS', foot: save, cls: 'sys-form' }, rows(
    settingRow('Model', 'If the UPS uses a USB cable, the first choice almost always works.', model),
    searchRow,
    settingRow('Connection', 'USB models are found automatically. Pick a serial port only for an old serial-cable UPS.', port),
    settingRow('When the power goes out', null, choices, { wide: true, tag: 'div' }),
    settingRow('UPS monitoring', 'The NAS watches the UPS and shuts down by itself as chosen above.', switchFor(onBox))));

  mount(el, page('ups', { title: 'UPS (battery backup)', text: 'A battery backup tells the NAS when the power is out, so it can shut down safely before the battery runs flat.' },
    status, intro, form));
}
