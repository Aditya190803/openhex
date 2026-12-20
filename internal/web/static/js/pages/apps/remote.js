// /apps/remote: reach your NAS and its apps when you are away from home.
// Self-hosted: OpenHex installs the Tailscale app (or WireGuard through
// wg-easy) from the TrueNAS catalog. Nothing is contacted until you press Install.
import { h, mount, get, post, followJob, toast, link, field, action, icon, pageHead } from '../../ui.js';
import { enc, statusPill, portalLink, outLink, pollWhile, isBusy, avatar } from './common.js';

export async function renderRemote(el, ctx) {
  const data = await get('/api/apps/remote');
  const refresh = () => renderRemote(el, ctx);
  const head = pageHead({
    title: 'Access from anywhere', icon: 'globe', back: { href: '/apps', label: 'Apps' }, help: 'remote',
    text: 'Open your files and apps from your phone or laptop when you are away from home, without opening your NAS to the whole internet.',
  });
  const ready = data.docker.pool;
  const body = [];
  if (!ready) body.push(h('div.notice.warn', h('p', 'Apps are not set up yet. ', link('/apps', 'Choose a pool for apps'), ' first: both options below run as an app.')));
  body.push(h('div.apps-remote', tailscaleCard(data, ready, refresh), wireguardCard(data, ready, refresh)));
  body.push(h('div.apps-privacy', h('span.tone-tile.ok', icon('shield-check')),
    h('p', 'OpenHex itself never contacts any online service. Only the app you install does, once you press Install.')));
  mount(el, head, body);
  pollWhile(el, isBusy(data.tailscale.state) || isBusy(data.wireguard.state), refresh);
}

// The top of an option card: the app's picture, the name, a tag and one line.
function optionHead(app, appTitle, title, tag, line) {
  return h('div.apps-opt-head',
    avatar(app, appTitle, 'lg'),
    h('div', h('h2', title, tag), h('p.apps-opt-line', line)));
}

// What an option needs, as a short list with icons.
function needs(...items) {
  return h('ul.apps-needs', items.map(([ic, text]) => h('li', icon(ic), h('span', text))));
}

function statusRow(st, name) {
  return h('div.apps-remote-status',
    h('span.muted', 'Status'), statusPill(st),
    link(`/apps/installed/${enc(name)}`, h('span.button.small.ghost', 'Details', icon('chevron-right'))));
}

function tailscaleCard(data, ready, refresh) {
  const ts = data.tailscale;
  const intro = [
    optionHead('tailscale', 'Tailscale', 'Tailscale ', h('span.pill.ok', 'Easiest'),
      'Your devices join a private network that only you can see. No router changes needed, and it works behind any internet connection.'),
    needs(
      ['user-round', 'A free Tailscale account.'],
      ['smartphone', 'The Tailscale app on each phone or laptop you want to use.'],
      ['lock', 'Tailscale\'s servers help your devices find each other; your files travel directly between them, encrypted.']),
  ];
  if (!ts.available) return h('section.card.apps-option', intro, h('p.muted', 'The TrueNAS catalog has no Tailscale app right now.'));
  if (ts.installed) {
    const where = ts.addresses && ts.addresses.length ? ts.addresses[0] : ts.hostname;
    return h('section.card.apps-option', intro,
      statusRow(ts.status, ts.name),
      ts.status && ts.status.help ? h('p.hint', ts.status.help) : null,
      h('p', 'This NAS is called ', h('code', ts.hostname || ts.name), ' on your Tailscale network',
        ts.addresses && ts.addresses.length ? [' (address ', h('code', ts.addresses.join(', ')), ')'] : '', '.'),
      h('ol.apps-steps',
        h('li', 'Install the Tailscale app on your phone or laptop and sign in with the same account.'),
        h('li', 'Turn Tailscale on. Then open your apps with these addresses, from anywhere:')),
      data.links.length ? h('ul.list.apps-rows.apps-links', data.links.map((l) => h('li',
        avatar(l.catalog_app || l.app, l.title || l.app, 'sm'), h('strong.grow', l.title || l.app),
        h('a.apps-addr', { href: l.url, target: '_blank', rel: 'noopener noreferrer' }, icon('external-link'), h('span', l.url)))))
        : h('p.muted', `Your apps will show up here. Their address is ${where} with the app's port.`),
      ts.addresses && ts.addresses.length ? null
        : h('p.hint', 'If a name does not open, turn on MagicDNS in your Tailscale admin page, or use the 100.x address the Tailscale app shows for this NAS.'),
      ts.exit_node ? h('p.hint', 'This NAS offers itself as an exit node: approve it in your Tailscale admin page to send all your traffic through home.') : null);
  }
  const key = h('input', { type: 'password', name: 'auth_key', required: true, autocomplete: 'off', spellcheck: 'false', placeholder: 'tskey-auth-…' });
  const host = h('input', { name: 'hostname', required: true, value: 'home-nas', pattern: '[a-z0-9]([a-z0-9\\-]*[a-z0-9])?', spellcheck: 'false' });
  const exit = h('input', { type: 'checkbox', name: 'exit_node' });
  const btn = h('button.primary', { type: 'submit', disabled: !ready }, icon('download'), 'Install Tailscale');
  return h('section.card.apps-option', intro,
    h('form.apps-option-form', { onsubmit: async (e) => {
      e.preventDefault();
      btn.disabled = true;
      try {
        const r = await post('/api/apps/remote/tailscale', { auth_key: key.value.trim(), hostname: host.value.trim(), exit_node: exit.checked });
        key.value = '';
        await followJob(r, 'Installing Tailscale…');
        toast('Tailscale is installed. This NAS joins your Tailscale network in a moment.');
        refresh();
      } catch (err) { toast(err.message, 'error'); } finally { btn.disabled = !ready; }
    } },
    h('label.field', h('span.label', 'Auth key'), key,
      h('small.muted', 'Get one at ', outLink('https://login.tailscale.com/admin/settings/keys', 'login.tailscale.com, under Settings → Keys'),
        ': choose "Generate auth key". The key is only used once, to add this NAS to your network.')),
    field('Name for this NAS', host, 'How it shows up on your Tailscale network. Lowercase letters, numbers and hyphens.'),
    h('label.check.apps-toggle', exit, h('span', h('strong', 'Use this NAS as an exit node'),
      h('small.muted.apps-help', 'Off is right for most people. On lets your phone send all its internet traffic through your home connection, for example on public Wi-Fi. It also needs IP forwarding turned on in TrueNAS.'))),
    h('div.actions', btn)));
}

function wireguardCard(data, ready, refresh) {
  const wg = data.wireguard;
  const intro = [
    optionHead('wg-easy', 'WireGuard', 'WireGuard ', h('span.pill', 'More setup'),
      'A private tunnel straight to your home, with no outside service involved at all.'),
    needs(
      ['router', 'Your router must forward a port to this NAS.'],
      ['globe', 'Your home\'s internet address, or a dynamic DNS name if it changes.'],
      ['triangle-alert', 'Some internet providers do not allow this.']),
  ];
  if (!wg.available) return h('section.card.apps-option', intro, h('p.muted', 'The TrueNAS catalog has no WireGuard (wg-easy) app right now.'));
  if (wg.installed) {
    return h('section.card.apps-option', intro,
      statusRow(wg.status, wg.name),
      h('ol.apps-steps',
        h('li', 'Open WG Easy and create its admin account. Enter your home\'s internet address or dynamic DNS name when it asks for the host.'),
        h('li', 'On your router, forward UDP port ', h('code', String(wg.udp_port || 51820)), ' to this NAS.'),
        h('li', 'In WG Easy, add a client for each device, then scan its QR code with the WireGuard app.')),
      wg.state === 'RUNNING' && wg.portals && wg.portals.length ? h('div.actions', portalLink(wg.portals[0], 'Open WG Easy', '.button.primary')) : null);
  }
  return h('section.card.apps-option', intro,
    h('p.hint.apps-option-note', 'OpenHex installs WG Easy, a small web page for WireGuard. You finish the setup there.'),
    h('div.actions', h('button', { type: 'button', disabled: !ready, onclick: action(async () => {
      await followJob(await post('/api/apps/remote/wireguard', {}), 'Installing WG Easy…');
      toast('WG Easy is installed. Open it to finish the setup.');
      refresh();
    }) }, icon('download'), 'Install WireGuard (WG Easy)')));
}
