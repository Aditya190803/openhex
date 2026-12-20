// /system/network: network ports, automatic (DHCP) or fixed address.
// Changes are tested first: TrueNAS applies them, and puts the old settings
// back by itself unless OpenHex confirms within a minute that it can still
// reach the NAS.
import { h, mount, get, put, post, field, formData, modal, toast, action, badge, confirmDialog, card, kvList, list, notice, icon } from '../../ui.js';
import { page, staticRow } from './common.js';

const masks = [
  [24, '255.255.255.0 (/24, most home networks)'],
  [16, '255.255.0.0 (/16)'],
  [23, '255.255.254.0 (/23)'],
  [22, '255.255.252.0 (/22)'],
  [20, '255.255.240.0 (/20)'],
  [8, '255.0.0.0 (/8)'],
  [25, '255.255.255.128 (/25)'],
  [26, '255.255.255.192 (/26)'],
  [27, '255.255.255.224 (/27)'],
  [28, '255.255.255.240 (/28)'],
];

export async function renderNetwork(el, ctx) {
  const n = await get('/api/system/network');
  const refresh = () => renderNetwork(el, ctx);
  const up = n.ports.filter((p) => p.link).length;
  mount(el, page('network', { title: 'Network', text: `How your NAS connects to your home network. ${up} of ${n.ports.length} ${n.ports.length === 1 ? 'port is' : 'ports are'} connected.` },
    n.pending ? pendingBanner(n.pending.seconds, refresh) : null,
    card({ title: 'Ports', sub: `TrueNAS tries a change first and puts the old settings back by itself after ${n.checkin_seconds} seconds if OpenHex cannot reach the NAS.` },
      list(n.ports.map((p) => portRow(p, n, refresh)))),
    card({ title: 'Router and DNS', sub: 'With an automatic address your router hands these out. With a fixed address you set them when you change a port.' },
      kvList([
        ['Router (gateway)', h('span.mono', n.gateway || 'None')],
        ['DNS servers', h('span.mono', n.dns.length ? n.dns.join(', ') : 'None')],
      ])),
    n.vm_bridge ? vmCard(n, refresh) : null));
}

// Virtual machines plugged straight into a port reach the home network but
// not the NAS itself. A bridge over the main port lets them reach both.
function vmCard(n, refresh) {
  const b = n.vm_bridge;
  let row;
  if (b.name) {
    row = staticRow({ media: 'network', title: 'Virtual machines can reach the NAS',
      sub: `Through bridge ${b.name}. Pick it when you create one.`, side: badge('ok', 'Set up') });
  } else {
    row = staticRow({ media: 'network', title: 'Let virtual machines reach the NAS',
      sub: b.problem || `Adds a bridge over port ${b.port}. Takes about a minute.`,
      side: b.problem || n.pending ? null : h('button.sm', { type: 'button', onclick: () => bridgeDialog(n, refresh) }, 'Set up') });
  }
  return card({ title: 'Virtual machines', id: 'vm-bridge',
    sub: b.name ? null : 'A virtual machine plugged into a port reaches your home network, but not the NAS\'s own shared folders and apps.' }, list([row]));
}

function bridgeDialog(n, refresh) {
  const b = n.vm_bridge;
  const body = [
    notice('warn', [h('strong', 'The NAS\'s network restarts for a moment.'),
      h('p', 'Copies to shared folders, apps and virtual machines can lose their connection for a few seconds. Do this when nobody is busy on the NAS.')]),
    h('ol.sys-steps',
      h('li', h('strong', `The NAS's address moves from port ${b.port} to a new bridge.`), ' The cable and port stay the same.'),
      h('li', h('strong', 'TrueNAS tries it first.'), ` OpenHex then checks it can still reach the NAS and keeps the change.`),
      h('li', h('strong', 'If it cannot, nothing is lost.'), ` TrueNAS puts the old settings back by itself within ${n.checkin_seconds} seconds.`)),
    b.dhcp ? notice('info', `Port ${b.port} gets its address from your router. The router may hand the bridge a different address. If it does, OpenHex loses contact and the change is undone. To avoid that, reserve the NAS's address in your router first, or give ${b.port} a fixed address.`) : null,
    h('p.hint', 'Virtual machines already plugged straight into this port must be switched to the bridge first; TrueNAS says so if one is.'),
  ];
  modal({ title: 'Let virtual machines reach the NAS?', body, actions: [{ label: 'Set up the bridge', primary: true, onclick: async () => {
    const r = await post('/api/system/network/bridge', { port: b.port });
    testing(r.seconds, refresh);
    return true;
  } }] });
}

const kinds = { PHYSICAL: 'Network port', BRIDGE: 'Bridge', VLAN: 'Virtual network (VLAN)', LINK_AGGREGATION: 'Combined ports' };
const kindIcons = { PHYSICAL: 'ethernet-port', BRIDGE: 'network', VLAN: 'layers', LINK_AGGREGATION: 'cable' };

// One port as a kit list row, with up to two secondary lines.
function portRow(p, n, refresh) {
  let mode = p.dhcp ? 'Automatic address (DHCP)' : p.fixed.length ? 'Fixed address' : 'Not set up';
  if (p.bridge) mode = `Carries bridge ${p.bridge}, which holds the address`;
  const kind = p.description || kinds[p.type] || 'Network port';
  return h('li.list-row.sys-port',
    h('span.list-media', icon(kindIcons[p.type] || 'ethernet-port')),
    h('span.list-text',
      h('span.list-title', h('span.mono', p.name), h('span.sys-port-kind', kind)),
      h('span.list-sub', mode, p.addresses.length ? [': ', h('span.mono', p.addresses.join(', '))] : null),
      p.mac || p.openhex ? h('span.list-sub', p.mac ? ['Hardware address ', h('span.mono', p.mac)] : null,
        p.openhex ? (p.mac ? '. OpenHex reaches the NAS through this port.' : 'OpenHex reaches the NAS through this port.') : null) : null),
    h('span.list-side',
      p.link ? badge('ok', p.speed ? `Connected, ${p.speed}` : 'Connected') : badge('neutral', 'Not connected'),
      p.bridge ? null : h('button.sm', { type: 'button', onclick: () => changeDialog(p, n, refresh) }, 'Change')));
}

function changeDialog(p, n, refresh) {
  const current = (p.fixed[0] || p.addresses[0] || '').split('/');
  const auto = h('input', { type: 'radio', name: 'mode', value: 'dhcp', checked: p.dhcp || (!p.fixed.length && !p.addresses.length) });
  const fixed = h('input', { type: 'radio', name: 'mode', value: 'fixed', checked: !auto.checked });
  const prefix = Number(current[1]) || 24;
  const fixedFields = h('div.sys-fixed', h('div.sys-two.even',
    field('Address', h('input', { name: 'address', value: current[0] || '', placeholder: '192.168.1.20', inputmode: 'decimal', autocomplete: 'off' }),
      p.openhex ? `OpenHex reaches the NAS at ${n.openhex_ip}. Keep that address here.` : 'Pick a free address on your network, outside the range your router hands out.'),
    field('Network size', h('select', { name: 'prefix' }, masks.map(([v, label]) => h('option', { value: v, selected: v === prefix }, label))),
      'Leave this unless you know your network is different.')),
    h('div.sys-two.even', field('Router (gateway)', h('input', { name: 'gateway', value: n.gateway || '', placeholder: '192.168.1.1', inputmode: 'decimal', autocomplete: 'off' }),
      'Your router\'s address. The NAS reaches the internet through it.'),
    field('DNS servers', h('input', { name: 'dns', value: n.dns.join(', '), placeholder: '192.168.1.1, 1.1.1.1', autocomplete: 'off' }),
      'Up to three, separated by commas. Your router\'s address usually works.')));
  const showFixed = () => { fixedFields.hidden = !fixed.checked; };
  auto.addEventListener('change', showFixed);
  fixed.addEventListener('change', showFixed);
  showFixed();
  const form = h('form', { onsubmit: (e) => e.preventDefault() },
    h('div.sys-choices',
      h('label.choice.sys-choice', auto, h('span.sys-choice-text', h('strong', 'Automatic (DHCP)'), h('span.hint', 'Your router gives the NAS an address. Simplest, but the address can change unless you reserve it in the router.'))),
      h('label.choice.sys-choice', fixed, h('span.sys-choice-text', h('strong', 'Fixed address'), h('span.hint', 'The NAS always uses the same address. Handy for bookmarks and shared folders.')))),
    fixedFields);
  modal({ title: `Change ${p.name}`, body: form, actions: [{ label: 'Try it', primary: true, onclick: async () => {
    const f = formData(form);
    const body = { mode: f.mode };
    if (f.mode === 'fixed') {
      Object.assign(body, { address: f.address.trim(), prefix: Number(f.prefix), gateway: f.gateway.trim(),
        dns: f.dns.split(/[\s,]+/).filter(Boolean) });
    }
    const ok = await confirmDialog({
      title: 'Try the new settings?',
      text: `TrueNAS will apply the new settings to ${p.name} now. OpenHex then checks that it can still reach your NAS and keeps them. If it cannot, TrueNAS puts the old settings back by itself within ${n.checkin_seconds} seconds. ${p.openhex ? 'OpenHex may lose contact for a moment while the port restarts.' : ''}`,
      confirm: 'Try it',
    });
    if (!ok) return false;
    const r = await put(`/api/system/network/interfaces/${encodeURIComponent(p.name)}`, body);
    testing(r.seconds, refresh);
    return true;
  } }] });
}

// After a change: confirm automatically as soon as OpenHex can still reach the NAS.
function testing(seconds, refresh) {
  const deadline = Date.now() + seconds * 1000;
  const note = h('p.sys-testing-note', 'Checking that OpenHex can still reach your NAS…');
  const left = h('p.hint');
  const dlg = modal({ title: 'Testing the new network settings', body: h('div.sys-testing', h('span.spinner'), h('div', note, left)), closable: false });
  let done = false;
  const tick = setInterval(() => {
    const s = Math.max(0, Math.round((deadline - Date.now()) / 1000));
    left.textContent = s ? `If OpenHex cannot confirm, TrueNAS puts the old settings back in ${s} seconds.` : '';
    if (!s && !done) {
      finish();
      toast('OpenHex could not reach your NAS, so TrueNAS put the old network settings back.', 'error');
    }
  }, 1000);
  const finish = () => { done = true; clearInterval(tick); dlg.close(); refresh(); };
  const attempt = async () => {
    if (done) return;
    try {
      await post('/api/system/network/keep');
      finish();
      toast('Saved. OpenHex can still reach your NAS, so the new settings stay.');
    } catch (err) {
      if (err.status === 409) { finish(); toast(err.message, 'error'); return; }
      note.textContent = 'OpenHex cannot reach your NAS right now. Still trying…';
      setTimeout(attempt, 3000);
    }
  };
  setTimeout(attempt, 4000);
}

function pendingBanner(seconds, refresh) {
  return notice('warn', `A network change is being tested. Unless it is kept, TrueNAS puts the old settings back in about ${seconds} seconds.`,
    h('button.sm', { type: 'button', onclick: action(async () => {
      const r = await post('/api/system/network/undo');
      toast(r.message);
      refresh();
    }) }, 'Undo now'),
    h('button.sm.primary', { type: 'button', onclick: action(async () => {
      const r = await post('/api/system/network/keep');
      toast(r.message);
      refresh();
    }) }, 'Keep these settings'));
}
