// /system/network: network ports, automatic (DHCP) or fixed address.
// Changes are tested first: TrueNAS applies them, and puts the old settings
// back by itself unless OpenHex confirms within a minute that it can still
// reach the NAS.
import { h, mount, get, put, post, field, formData, modal, toast, action, pill, confirmDialog, icon } from '../../ui.js';
import { page, cardHead } from './common.js';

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
  mount(el, page('network', { title: 'Network', text: 'How your NAS connects to your home network.' },
    n.pending ? pendingBanner(n.pending.seconds, refresh) : null,
    h('section.sys-section',
      h('div.sys-section-head', h('h2', 'Ports'), h('span.muted.sys-small', `${up} of ${n.ports.length} connected`)),
      h('div.sys-ports', n.ports.map((p) => portRow(p, n, refresh)))),
    h('div.sys-split',
      h('section.card.sys-section',
        cardHead('router', 'teal', 'Router and DNS', 'Where the NAS looks for the internet and for names.'),
        h('dl.kv.sys-facts',
          h('dt', 'Router (gateway)'), h('dd.sys-mono', n.gateway || 'none'),
          h('dt', 'DNS servers'), h('dd.sys-mono', n.dns.length ? n.dns.join(', ') : 'none')),
        h('p.hint.sys-end', 'With an automatic address, your router hands these out. With a fixed address, you set them when you change the port.')),
      h('section.card.sys-section',
        cardHead('shield-check', 'ok', 'How changes stay safe'),
        h('p.sys-text.muted', `When you change a port, TrueNAS tries the new settings first. OpenHex then checks that it can still reach your NAS and, if so, keeps them. If anything goes wrong and OpenHex cannot reach the NAS, TrueNAS puts the old settings back by itself after ${n.checkin_seconds} seconds.`)))));
}

const kinds = { PHYSICAL: 'Network port', BRIDGE: 'Bridge', VLAN: 'Virtual network (VLAN)', LINK_AGGREGATION: 'Combined ports' };

function portRow(p, n, refresh) {
  const mode = p.dhcp ? 'Automatic address (DHCP)' : p.fixed.length ? 'Fixed address' : 'Not set up';
  return h('article.card.sys-port' + (p.link ? '.up' : ''),
    h('div.card-head',
      h('div.card-title',
        h('span.tone-tile.' + (p.link ? 'ok' : 'plain'), icon('ethernet-port')),
        h('div.sys-ct', h('h2.sys-mono-title', p.name), h('p.sys-sub', p.description || kinds[p.type] || 'Network port'))),
      p.link ? pill(p.speed ? `Connected, ${p.speed}` : 'Connected', 'ok') : pill('Not connected', 'muted')),
    p.openhex ? h('div.sys-port-flag', icon('link'), 'OpenHex uses this one') : null,
    h('dl.kv.sys-facts',
      h('dt', 'Address'), h('dd', mode),
      p.addresses.length ? [h('dt', p.addresses.length > 1 ? 'IP addresses' : 'IP address'), h('dd.sys-mono', p.addresses.join(', '))] : null,
      p.mac ? [h('dt', 'Hardware address'), h('dd.sys-mono', p.mac)] : null),
    h('div.sys-foot',
      h('button.small', { type: 'button', onclick: () => changeDialog(p, n, refresh) }, icon('pencil'), 'Change')));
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
      h('label.choice.sys-choice', auto, h('span.sys-choice-text', h('strong', icon('refresh-cw'), 'Automatic (DHCP)'), h('span.muted', 'Your router gives the NAS an address. Simplest, but the address can change unless you reserve it in the router.'))),
      h('label.choice.sys-choice', fixed, h('span.sys-choice-text', h('strong', icon('map-pin'), 'Fixed address'), h('span.muted', 'The NAS always uses the same address. Handy for bookmarks and shared folders.')))),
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
  const left = h('p.muted.sys-small');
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
  return h('div.notice.warn.sys-pending',
    icon('timer'),
    h('span.grow', `A network change is being tested. Unless it is kept, TrueNAS puts the old settings back in about ${seconds} seconds.`),
    h('button.primary', { type: 'button', onclick: action(async () => {
      const r = await post('/api/system/network/keep');
      toast(r.message);
      refresh();
    }) }, icon('check'), 'Keep these settings'),
    h('button', { type: 'button', onclick: action(async () => {
      const r = await post('/api/system/network/undo');
      toast(r.message);
      refresh();
    }) }, icon('undo-2'), 'Undo now'));
}
