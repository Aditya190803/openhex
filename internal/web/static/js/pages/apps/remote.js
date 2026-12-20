// /apps/remote: reach your NAS and its apps when you are away from home.
// Self-hosted: OpenHex installs the Tailscale app (or WireGuard through
// wg-easy) from the TrueNAS catalog. Nothing is contacted until you press Install.
import { h, mount, get, post, followJob, toast, link, field, action, pageHead, card, notice, badge, list, listRow, icon } from '../../ui.js';
import { enc, statusPill, portalLink, outLink, pollWhile, isBusy, avatar, linkButton } from './common.js';

export async function renderRemote(el, ctx) {
  const data = await get('/api/apps/remote');
  const refresh = () => renderRemote(el, ctx);
  const head = pageHead({
    title: 'Access from anywhere', back: { href: '/apps', label: 'Apps' }, help: 'remote',
    text: 'Open your files and apps from your phone or laptop when you are away from home, without opening your NAS to the whole internet.',
  });
  const ready = data.docker.pool;
  mount(el, h('div.apps-page', head,
    ready ? null : notice('warn', ['Apps are not set up yet. ', link('/apps', 'Choose a pool for apps'), ' first: both ways below run as an app.']),
    h('div.grid.stretch.apps-grid',
      tailscale(data, ready, refresh),
      wireguard(data, ready, refresh)),
    h('p.apps-page-foot', icon('lock'), 'OpenHex itself never contacts any online service. Only the app you install does, once you press Install.')));
  pollWhile(el, isBusy(data.tailscale.state) || isBusy(data.wireguard.state), refresh);
}

// The head of an option: the app's own logo and its name, one line, and a badge.
function optionCard(app, title, line, tag, opts, ...body) {
  const c = card({ title: [avatar(app, title, 'sm'), title], sub: line, actions: tag, ...opts }, ...body);
  c.classList.add('apps-option');
  return c;
}

// "What you need": short rows with a check.
function needs(items) {
  return h('div.apps-needs', h('h3', 'What you need'),
    h('ul.apps-checks', items.map((t) => h('li', icon('check'), h('span', t)))));
}

function steps(...items) {
  return h('ol.apps-steps', items.map((t) => h('li', t)));
}

function tailscale(data, ready, refresh) {
  const ts = data.tailscale;
  const line = 'Your devices join a private network that only you can see. No router changes, and it works behind any connection.';
  if (!ts.available) {
    return optionCard('tailscale', 'Tailscale', line, null, {}, h('p.apps-quiet', 'The TrueNAS catalog has no Tailscale app right now.'));
  }
  if (ts.installed) {
    const where = (ts.addresses && ts.addresses[0]) || ts.hostname || ts.name;
    const links = data.links.length ? list(data.links.map((l) => listRow({
      media: avatar(l.catalog_app || l.app, l.title || l.app, 'sm'),
      title: l.title || l.app,
      sub: h('a.apps-addr', { href: l.url, target: '_blank', rel: 'noopener noreferrer' }, l.url),
    }))) : null;
    return optionCard('tailscale', 'Tailscale', line, statusPill(ts.status), {
      foot: [h('span.grow', ts.exit_node ? 'This NAS offers itself as an exit node. Approve it in your Tailscale admin page.' : ''),
        linkButton(`/apps/installed/${enc(ts.name)}`, 'See the app')],
    },
    h('div.apps-option-body',
      ts.status && ts.status.help ? notice('info', ts.status.help) : null,
      h('p', 'This NAS is called ', h('code', ts.hostname || ts.name), ' on your Tailscale network',
        ts.addresses && ts.addresses.length ? [' (address ', h('code', ts.addresses.join(', ')), ')'] : '', '.'),
      steps('Install the Tailscale app on your phone or laptop and sign in with the same account.',
        'Turn Tailscale on. Then open your apps with these addresses, from anywhere.'),
      links ? null : h('p.apps-quiet', `Your apps will show up here. Their address is ${where} with the app's port.`),
      ts.addresses && ts.addresses.length ? null
        : h('p.hint', 'If a name does not open, turn on MagicDNS in your Tailscale admin page, or use the 100.x address the Tailscale app shows for this NAS.')),
    links);
  }
  const key = h('input', { type: 'password', name: 'auth_key', required: true, autocomplete: 'off', spellcheck: 'false', placeholder: 'tskey-auth-…' });
  const host = h('input', { name: 'hostname', required: true, value: 'home-nas', pattern: '[a-z0-9]([a-z0-9\\-]*[a-z0-9])?', spellcheck: 'false' });
  const exit = h('input', { type: 'checkbox', name: 'exit_node' });
  const btn = h('button.primary', { type: 'submit', disabled: !ready }, 'Install Tailscale');
  const form = optionCard('tailscale', 'Tailscale', line, badge('accent', 'Easiest'), {
    tag: 'form', foot: [h('span.grow', 'Free for personal use.'), btn] },
  needs(['A free Tailscale account.', 'The Tailscale app on each phone or laptop you want to use.']),
  h('div.card-body.apps-option-form',
    h('label.field', h('span.label', 'Auth key'), key,
      h('small.muted', 'Get one at ', outLink('https://login.tailscale.com/admin/settings/keys', 'login.tailscale.com'),
        ' under Settings, then Keys: choose "Generate auth key". It is used once, to add this NAS to your network.')),
    field('Name for this NAS', host, 'How it shows up on your Tailscale network. Lowercase letters, numbers and hyphens.'),
    h('label.check.apps-toggle', exit, h('span', h('strong', 'Use this NAS as an exit node'),
      h('small', 'Off is right for most people. On lets your phone send all its traffic through your home connection, for example on public Wi-Fi. It also needs IP forwarding turned on in TrueNAS.')))));
  form.addEventListener('submit', async (e) => {
    e.preventDefault();
    btn.disabled = true;
    try {
      const r = await post('/api/apps/remote/tailscale', { auth_key: key.value.trim(), hostname: host.value.trim(), exit_node: exit.checked });
      key.value = '';
      await followJob(r, 'Installing Tailscale…');
      toast('Tailscale is installed. This NAS joins your Tailscale network in a moment.');
      refresh();
    } catch (err) { toast(err.message, 'error'); } finally { btn.disabled = !ready; }
  });
  return form;
}

function wireguard(data, ready, refresh) {
  const wg = data.wireguard;
  const line = 'A private tunnel straight to your home, with no outside service involved at all. It takes more setup.';
  if (!wg.available) {
    return optionCard('wg-easy', 'WireGuard', line, null, {}, h('p.apps-quiet', 'The TrueNAS catalog has no WireGuard (wg-easy) app right now.'));
  }
  if (wg.installed) {
    const open = wg.state === 'RUNNING' && wg.portals && wg.portals.length ? portalLink(wg.portals[0], 'Open WG Easy', '.button') : null;
    return optionCard('wg-easy', 'WireGuard', line, statusPill(wg.status), {
      foot: [h('span.grow'), linkButton(`/apps/installed/${enc(wg.name)}`, 'See the app'), open] },
    h('div.apps-option-body',
      steps('Open WG Easy and create its admin account. Enter your home\'s internet address or dynamic DNS name when it asks for the host.',
        ['On your router, forward UDP port ', h('code', String(wg.udp_port || 51820)), ' to this NAS.'],
        'In WG Easy, add a client for each device, then scan its QR code with the WireGuard app.')));
  }
  return optionCard('wg-easy', 'WireGuard', line, null, {
    foot: [h('span.grow', 'You finish the setup in WG Easy.'),
      h('button', { type: 'button', disabled: !ready, onclick: action(async () => {
        await followJob(await post('/api/apps/remote/wireguard', {}), 'Installing WG Easy…');
        toast('WG Easy is installed. Open it to finish the setup.');
        refresh();
      }) }, 'Install WireGuard (WG Easy)')] },
  needs(['Your router must forward a port to this NAS.',
    'Your home\'s internet address, or a dynamic DNS name if it changes.',
    'An internet provider that allows this. Some do not.']),
  h('div.card-body.apps-option-form',
    h('p.apps-quiet', 'OpenHex installs WG Easy, a small web page for WireGuard. You add each phone or laptop there and scan its QR code.')));
}
