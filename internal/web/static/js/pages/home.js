// Home page: how the NAS is doing at a glance. Owned by the system feature.
// It reads everything from GET /api/home and, while the page is visible,
// refreshes the live numbers from GET /api/home/stats every few seconds.
import { h, mount, get, post, meter, pill, link, bytes, action, toast } from '../ui.js';
import { uptimeText, rate } from './system/common.js';

const POLL_MS = 4000;
let timer = null;

const healthTone = { good: 'ok', attention: 'warn', failing: 'bad' };

export default {
  path: '/',
  title: 'Home',
  icon: '⌂',
  nav: true,
  async render(el, ctx) {
    if (timer) { clearInterval(timer); timer = null; }
    const d = await get('/api/home');
    const refresh = () => this.render(el, ctx);
    const live = liveCards(d.stats);

    const tone = d.attention.length ? (d.attention.some((a) => a.tone === 'bad') ? 'bad' : 'warn') : 'ok';
    const facts = d.facts || {};
    const sub = [facts.hostname, facts.version ? `TrueNAS ${facts.version}` : null,
      facts.uptime_seconds ? `up ${uptimeText(facts.uptime_seconds)}` : null].filter(Boolean).join(' · ');

    mount(el,
      h('div.home-head.' + tone,
        h('span.home-dot', { 'aria-hidden': 'true' }),
        h('div', h('h1', d.headline), sub ? h('p.muted', sub) : null)),
      d.problems.length ? h('div.notice.warn', `Some details could not be read just now: ${d.problems.join(', ')}. The rest is up to date.`) : null,
      d.attention.length ? h('section.card.home-attention',
        h('h2', 'Needs your attention'),
        h('ul.list', d.attention.map((a) => h('li',
          h('span.home-dot.' + a.tone, { 'aria-hidden': 'true' }),
          h('span.grow', a.text),
          link(a.link, h('span.button.small', 'Look'))))) ) : null,
      d.setup_needed ? h('section.card.home-setup',
        h('h2', 'Set up your storage'),
        h('p', 'Your NAS has no storage pool yet. A pool joins your disks together so you can keep files, apps and backups on them. It takes a couple of minutes.'),
        link('/setup', h('span.button.primary', 'Set up storage'))) : null,
      live.el,
      h('div.home-grid',
        storageCard(d),
        servicesCard(d),
        factsCard(d)),
      d.ups ? h('section.card.home-ups', h('div.row.spread', h('h2', 'Battery backup (UPS)'), pill(d.ups.tone === 'ok' ? 'OK' : 'Check', d.ups.tone)),
        h('p', d.ups.text), link('/system/ups', 'UPS settings')) : null,
      alertsCard(d.alerts, refresh));

    // Live numbers while the page is visible.
    timer = setInterval(async () => {
      if (!el.isConnected) { clearInterval(timer); timer = null; return; }
      if (document.hidden) return;
      try { live.update(await get('/api/home/stats')); } catch { /* keep the last numbers */ }
    }, POLL_MS);
  },
};

function liveCards(stats) {
  const cpuNum = h('div.big-number', '–');
  const cpuMeter = h('div.home-meter');
  const memNum = h('div.big-number', '–');
  const memNote = h('p.muted.sys-small', '');
  const memMeter = h('div.home-meter');
  const netIn = h('div.big-number', '–');
  const netOut = h('p.muted.sys-small', '');
  const note = h('p.hint.home-live-note', '');
  const el = h('section.home-live',
    h('div.cards',
      h('div.card.home-stat', h('h3', 'Processor'), cpuNum, cpuMeter),
      h('div.card.home-stat', h('h3', 'Memory in use'), memNum, memMeter, memNote),
      h('div.card.home-stat', h('h3', 'Network'), netIn, netOut)),
    note);
  const update = (s) => {
    if (!s) { note.textContent = 'Live numbers are not available right now.'; return; }
    cpuNum.textContent = s.cpu === null || s.cpu === undefined ? '–' : `${Math.round(s.cpu)}%`;
    cpuMeter.replaceChildren(meter(s.cpu || 0, 100));
    if (s.mem_used !== null && s.mem_used !== undefined && s.mem_total) {
      memNum.textContent = bytes(s.mem_used);
      memNote.textContent = `of ${bytes(s.mem_total)}. ZFS uses spare memory as a cache, so a high number is normal.`;
      memMeter.replaceChildren(meter(s.mem_used, s.mem_total));
    } else {
      memNum.textContent = s.mem_total ? bytes(s.mem_total) : '–';
      memNote.textContent = s.mem_total ? 'installed' : '';
      memMeter.replaceChildren();
    }
    if (s.net_in !== null && s.net_in !== undefined) {
      netIn.textContent = `↓ ${rate(s.net_in)}`;
      netOut.textContent = `↑ ${rate(s.net_out)} going out`;
    } else {
      netIn.textContent = '–';
      netOut.textContent = '';
    }
    note.textContent = s.source === 'estimate'
      ? 'TrueNAS reporting is not answering, so the processor number is an estimate.'
      : 'Updates every few seconds while this page is open.';
  };
  update(stats);
  return { el, update };
}

function storageCard(d) {
  const body = [];
  if (!d.pools.length) {
    body.push(h('p.muted', d.setup_needed ? 'No storage pool yet.' : 'Storage details could not be read.'));
  }
  for (const p of d.pools) {
    body.push(h('div.home-pool',
      h('div.row.spread', link(`/storage/pools/${encodeURIComponent(p.name)}`, h('strong', p.name)), pill(p.health.title, healthTone[p.health.level] || 'muted')),
      meter(p.used, p.size),
      h('span.muted.sys-small', `${bytes(p.used)} used of ${bytes(p.size)}, ${bytes(p.free)} free`)));
  }
  if (d.disks) {
    body.push(h('p.home-temps',
      h('span.home-dot.' + (healthTone[d.disks.level] || 'muted'), { 'aria-hidden': 'true' }),
      d.disks.text));
  }
  return h('section.card', h('div.row.spread', h('h2', 'Storage'), link('/storage', 'Details')), body);
}

function countText(c, one, many) {
  if (!c) return 'Could not be read';
  if (!c.total) return `No ${many} yet`;
  return `${c.running} of ${c.total} ${c.total === 1 ? one : many} running`;
}

function servicesCard(d) {
  return h('section.card',
    h('h2', 'Apps and virtual machines'),
    h('ul.list.home-counts',
      h('li', h('span.grow', countText(d.apps, 'app', 'apps')), link('/apps', 'Apps')),
      h('li', h('span.grow', countText(d.vms, 'virtual machine', 'virtual machines')), link('/vms', 'Virtual machines'))),
    d.network.length ? h('div',
      h('h3.home-sub', 'Network'),
      h('ul.list.home-counts', d.network.map((n) => h('li',
        h('span.home-dot.' + (n.link ? 'ok' : 'muted'), { 'aria-hidden': 'true' }),
        h('span.grow', h('strong', n.name), ' ', n.link ? `${n.speed || 'connected'}${n.addresses.length ? ', ' + n.addresses.join(', ') : ''}` : 'not connected')))),
      link('/system/network', 'Network settings')) : null);
}

function factsCard(d) {
  const f = d.facts || {};
  const rows = [
    ['Name', f.hostname],
    ['Address', f.address],
    ['TrueNAS', f.version],
    ['Running for', f.uptime_seconds ? uptimeText(f.uptime_seconds) : null],
    ['Processor', f.cpu ? `${f.cpu}${f.cores ? ` (${f.cores} threads)` : ''}` : null],
    ['Memory', f.memory ? `${bytes(f.memory)}${f.ecc ? ', error-correcting (ECC)' : ''}` : null],
    ['Time zone', f.timezone],
  ].filter((r) => r[1]);
  return h('section.card',
    h('div.row.spread', h('h2', 'About this NAS'), link('/system', 'Settings')),
    h('dl.sys-facts', rows.map(([k, v]) => [h('dt', k), h('dd', v)])));
}

function alertsCard(alerts, refresh) {
  const open = alerts.filter((a) => !a.dismissed);
  return h('section.card.home-alerts',
    h('div.row.spread', h('h2', 'Alerts'), link('/system/alerts', 'All alerts')),
    open.length ? h('ul.list', open.slice(0, 6).map((a) => h('li',
      pill(a.label, a.tone),
      h('span.grow', a.text),
      h('button.small', { type: 'button', onclick: action(async () => {
        await post(`/api/system/alerts/${encodeURIComponent(a.id)}/dismiss`);
        toast('Alert dismissed. You can bring it back under Settings, Alerts.');
        refresh();
      }) }, 'Dismiss'))))
      : h('p.muted', 'No alerts. TrueNAS will list problems here as soon as it notices them.'),
    open.length > 6 ? link('/system/alerts', `And ${open.length - 6} more`) : null);
}
