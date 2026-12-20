// Home page: how the NAS is doing at a glance. Owned by the system feature.
// It reads everything from GET /api/home and, while the page is visible,
// refreshes the live numbers from GET /api/home/stats every few seconds.
import { h, mount, get, post, meter, pill, link, bytes, action, toast, icon, percent } from '../ui.js';
import { uptimeText, rate } from './system/common.js';

const POLL_MS = 4000;
const HISTORY = 40;
let timer = null;

const healthTone = { good: 'ok', attention: 'warn', failing: 'bad' };
const NS = 'http://www.w3.org/2000/svg';

function svg(tag, attrs, ...kids) {
  const el = document.createElementNS(NS, tag);
  for (const [k, v] of Object.entries(attrs || {})) el.setAttribute(k, v);
  el.append(...kids);
  return el;
}

function greeting() {
  const hr = new Date().getHours();
  return hr < 5 ? 'Good evening' : hr < 12 ? 'Good morning' : hr < 18 ? 'Good afternoon' : 'Good evening';
}

export default {
  path: '/',
  title: 'Home',
  icon: 'house',
  nav: true,
  async render(el, ctx) {
    if (timer) { clearTimeout(timer); timer = null; }
    const d = await get('/api/home');
    const refresh = () => this.render(el, ctx);
    const live = liveCards(d.stats);

    const tone = d.attention.length ? (d.attention.some((a) => a.tone === 'bad') ? 'bad' : 'warn') : 'ok';
    const facts = d.facts || {};
    const sub = [facts.hostname, facts.version ? `TrueNAS ${facts.version}` : null,
      facts.uptime_seconds ? `up ${uptimeText(facts.uptime_seconds)}` : null].filter(Boolean);
    const who = ctx.meta && ctx.meta.user ? `${greeting()}, ${ctx.meta.user}` : greeting();

    mount(el,
      h('section.home-hero.' + tone,
        h('div.home-hero-icon', icon(tone === 'ok' ? 'shield-check' : 'triangle-alert')),
        h('div.home-hero-text',
          h('p.home-hello', who),
          h('h1', d.headline),
          sub.length ? h('p.home-sub', sub.map((s, i) => [i ? h('span.home-sep', '•') : null, h('span', s)])) : null),
        h('div.home-hero-actions',
          link('/storage', h('span.button', icon('hard-drive'), 'Storage')),
          link('/apps/catalog', h('span.button.primary', icon('plus'), 'Add an app')))),
      d.problems.length ? h('div.notice.warn', `Some details could not be read just now: ${d.problems.join(', ')}. The rest is up to date.`) : null,
      d.setup_needed ? h('section.card.home-setup',
        h('div.home-setup-icon', icon('sparkles')),
        h('div',
          h('h2', 'Set up your storage'),
          h('p', 'Your NAS has no storage pool yet. A pool joins your disks together so you can keep files, apps and backups on them. It takes a couple of minutes.'),
          link('/setup', h('span.button.primary', 'Set up storage', icon('arrow-right'))))) : null,
      d.attention.length ? h('section.card.home-attention',
        h('div.card-head', h('h2', 'Needs your attention'), h('span.count-badge.' + tone, String(d.attention.length))),
        h('ul.list', d.attention.map((a) => h('li',
          h('span.tone-tile.' + a.tone, icon(a.tone === 'bad' ? 'circle-x' : 'triangle-alert')),
          h('span.grow', a.text),
          link(a.link, h('span.button.small', 'Look', icon('chevron-right'))))))) : null,
      live.el,
      h('div.home-grid',
        storageCard(d),
        servicesCard(d),
        factsCard(d)),
      d.ups ? h('section.card.home-ups',
        h('div.card-head', h('div.card-title', h('span.tone-tile.' + (d.ups.tone || 'muted'), icon('battery-charging')), h('h2', 'Battery backup (UPS)')), pill(d.ups.tone === 'ok' ? 'OK' : 'Check', d.ups.tone)),
        h('p', d.ups.text), link('/system/ups', 'UPS settings')) : null,
      alertsCard(d.alerts, refresh));

    // Live numbers while the page is visible: quickly at first so the charts
    // fill in, then every few seconds.
    let polls = 0;
    const tick = async () => {
      timer = null;
      if (!el.isConnected) return;
      if (!document.hidden) {
        try { live.update(await get('/api/home/stats')); } catch { /* keep the last numbers */ }
      }
      polls++;
      if (el.isConnected) timer = setTimeout(tick, polls < 8 ? 1000 : POLL_MS);
    };
    timer = setTimeout(tick, 1000);
  },
};

// A small line chart of recent values, redrawn on every update.
function sparkline(cls) {
  const W = 220; const H = 48;
  const id = `g${Math.random().toString(36).slice(2, 8)}`;
  const area = svg('path', { fill: `url(#${id})` });
  const line = svg('path', { fill: 'none', 'stroke-width': '1.5', 'stroke-linecap': 'round', 'stroke-linejoin': 'round', class: 'spark-line' });
  const grad = svg('linearGradient', { id, x1: '0', y1: '0', x2: '0', y2: '1' },
    svg('stop', { offset: '0', class: 'spark-stop-a' }), svg('stop', { offset: '1', class: 'spark-stop-b' }));
  const el = svg('svg', { viewBox: `0 0 ${W} ${H}`, preserveAspectRatio: 'none', class: 'spark ' + (cls || ''), 'aria-hidden': 'true' },
    svg('defs', {}, grad), area, line);
  const draw = (vals, max) => {
    if (!vals.length) { line.setAttribute('d', ''); area.setAttribute('d', ''); return; }
    if (vals.length === 1) vals = [vals[0], vals[0]]; // one reading so far: show its level
    const top = Math.max(max || 0, ...vals, 1);
    // Spread the points we have across the width; they get denser as the
    // page stays open, up to HISTORY points.
    const step = W / (vals.length - 1);
    const start = 0;
    const pts = vals.map((v, i) => [start + i * step, H - 3 - (Math.max(0, v) / top) * (H - 8)]);
    const dl = pts.map((p, i) => `${i ? 'L' : 'M'}${p[0].toFixed(1)} ${p[1].toFixed(1)}`).join(' ');
    line.setAttribute('d', dl);
    area.setAttribute('d', `${dl} L${W} ${H} L${start.toFixed(1)} ${H} Z`);
  };
  return { el, draw };
}

function liveCards(stats) {
  const hist = { cpu: [], mem: [], netIn: [], netOut: [] };
  const push = (arr, v) => { if (v === null || v === undefined || isNaN(v)) return; arr.push(Number(v)); if (arr.length > HISTORY) arr.shift(); };

  const cpuNum = h('div.big-number', '–');
  const cpuNote = h('p.stat-note', '');
  const cpuSpark = sparkline('accent');
  const memNum = h('div.big-number', '–');
  const memNote = h('p.stat-note', '');
  const memMeter = h('div.home-meter');
  const memSpark = sparkline('violet');
  const netIn = h('div.big-number', '–');
  const netOut = h('p.stat-note', '');
  const netSpark = sparkline('teal');
  const note = h('p.hint.home-live-note', '');

  const stat = (ic, cls, title, ...kids) => h('div.card.home-stat',
    h('div.stat-head', h('span.stat-icon.' + cls, icon(ic)), h('h3', title), h('span.live-dot', { title: 'Live' })),
    ...kids);
  const el = h('section.home-live',
    h('div.home-stats',
      stat('cpu', 'accent', 'Processor', cpuNum, cpuNote, cpuSpark.el),
      stat('memory-stick', 'violet', 'Memory in use', memNum, memNote, memMeter, memSpark.el),
      stat('activity', 'teal', 'Network', netIn, netOut, netSpark.el)),
    note);

  const update = (s) => {
    if (!s) { note.textContent = 'Live numbers are not available right now.'; return; }
    if (s.cpu === null || s.cpu === undefined) {
      cpuNum.textContent = '–'; cpuNote.textContent = '';
    } else {
      cpuNum.textContent = `${Math.round(s.cpu)}%`;
      cpuNote.textContent = s.cpu < 50 ? 'Plenty of room' : s.cpu < 85 ? 'Busy' : 'Very busy';
      push(hist.cpu, s.cpu);
    }
    cpuSpark.draw(hist.cpu, 100);
    if (s.mem_used !== null && s.mem_used !== undefined && s.mem_total) {
      memNum.textContent = bytes(s.mem_used);
      memNote.textContent = `of ${bytes(s.mem_total)} · ZFS keeps spare memory as a cache, so a high number is normal.`;
      memMeter.replaceChildren(meter(s.mem_used, s.mem_total));
      push(hist.mem, percent(s.mem_used, s.mem_total));
    } else {
      memNum.textContent = s.mem_total ? bytes(s.mem_total) : '–';
      memNote.textContent = s.mem_total ? 'installed' : '';
      memMeter.replaceChildren();
    }
    memSpark.draw(hist.mem, 100);
    if (s.net_in !== null && s.net_in !== undefined) {
      netIn.replaceChildren(h('span.net-arrow', icon('arrow-down')), rate(s.net_in));
      netOut.replaceChildren(h('span.net-up', icon('arrow-up'), `${rate(s.net_out)} going out`));
      push(hist.netIn, s.net_in);
    } else {
      netIn.textContent = '–';
      netOut.textContent = '';
    }
    netSpark.draw(hist.netIn, 0);
    note.textContent = s.source === 'estimate'
      ? 'TrueNAS reporting is not answering, so the processor number is an estimate.'
      : 'Updates every few seconds while this page is open.';
  };
  update(stats);
  return { el, update };
}

// A ring showing how full a pool is.
function ring(used, total, tone) {
  const p = percent(used, total);
  const R = 30; const C = 2 * Math.PI * R;
  return h('div.ring.' + tone,
    svg('svg', { viewBox: '0 0 72 72', 'aria-hidden': 'true' },
      svg('circle', { cx: '36', cy: '36', r: String(R), class: 'ring-track', fill: 'none', 'stroke-width': '7' }),
      svg('circle', { cx: '36', cy: '36', r: String(R), class: 'ring-fill', fill: 'none', 'stroke-width': '7', 'stroke-linecap': 'round',
        'stroke-dasharray': `${(C * Math.min(p, 100)) / 100} ${C}`, transform: 'rotate(-90 36 36)' })),
    h('span.ring-label', `${p}%`));
}

function storageCard(d) {
  const body = [];
  if (!d.pools.length) {
    body.push(h('p.muted', d.setup_needed ? 'No storage pool yet.' : 'Storage details could not be read.'));
  }
  for (const p of d.pools) {
    const pct = percent(p.used, p.size);
    body.push(h('div.home-pool',
      ring(p.used, p.size, pct >= 90 ? 'bad' : pct >= 80 ? 'warn' : 'ok'),
      h('div.home-pool-text',
        h('div.row.spread', link(`/storage/pools/${encodeURIComponent(p.name)}`, h('strong', p.name)), pill(p.health.title, healthTone[p.health.level] || 'muted')),
        h('div.home-pool-nums', h('strong', bytes(p.free)), h('span.muted', ' free')),
        h('span.muted.sys-small', `${bytes(p.used)} used of ${bytes(p.size)}`))));
  }
  if (d.disks) {
    body.push(h('div.home-temps.' + (healthTone[d.disks.level] || 'muted'),
      icon('thermometer'),
      h('span', d.disks.text)));
  }
  return h('section.card.home-card',
    h('div.card-head', h('div.card-title', h('span.tone-tile.accent', icon('database')), h('h2', 'Storage')), link('/storage', 'Details', icon('chevron-right'))),
    body);
}

function countTile(c, one, many, ic, path) {
  let big = '–'; let text = 'Could not be read';
  if (c) {
    if (!c.total) { big = '0'; text = `No ${many} yet`; } else { big = `${c.running}/${c.total}`; text = `${c.total === 1 ? one : many} running`; }
  }
  return link(path, h('div.count-tile', icon(ic), h('div', h('div.count-big', big), h('div.count-text', text))));
}

function servicesCard(d) {
  return h('section.card.home-card',
    h('div.card-head', h('div.card-title', h('span.tone-tile.violet', icon('layers')), h('h2', 'Apps and virtual machines'))),
    h('div.count-tiles',
      countTile(d.apps, 'app', 'apps', 'layout-grid', '/apps'),
      countTile(d.vms, 'virtual machine', 'virtual machines', 'monitor', '/vms')),
    d.network.length ? h('div.home-net',
      h('div.row.spread', h('h3', 'Network'), link('/system/network', 'Settings')),
      h('ul.list.home-counts', d.network.map((n) => h('li',
        h('span.dot.' + (n.link ? 'ok' : 'muted'), { 'aria-hidden': 'true' }),
        h('span.grow', h('strong', n.name), ' ',
          h('span.muted', n.link ? `${n.speed || 'connected'}${n.addresses.length ? ' · ' + n.addresses.join(', ') : ''}` : 'not connected')))))) : null);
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
  return h('section.card.home-card',
    h('div.card-head', h('div.card-title', h('span.tone-tile.teal', icon('server')), h('h2', 'About this NAS')), link('/system', 'Settings', icon('chevron-right'))),
    h('dl.kv.home-facts', rows.map(([k, v]) => [h('dt', k), h('dd', v)])));
}

function alertsCard(alerts, refresh) {
  const open = alerts.filter((a) => !a.dismissed);
  return h('section.card.home-alerts',
    h('div.card-head', h('div.card-title', h('span.tone-tile.' + (open.length ? 'warn' : 'ok'), icon('bell')), h('h2', 'Alerts')), link('/system/alerts', 'All alerts', icon('chevron-right'))),
    open.length ? h('ul.list', open.slice(0, 6).map((a) => h('li',
      pill(a.label, a.tone),
      h('span.grow', a.text),
      h('button.small.ghost', { type: 'button', onclick: action(async () => {
        await post(`/api/system/alerts/${encodeURIComponent(a.id)}/dismiss`);
        toast('Alert dismissed. You can bring it back under Settings, Alerts.');
        refresh();
      }) }, 'Dismiss'))))
      : h('div.home-clear', icon('circle-check'), h('span', 'No alerts. TrueNAS will list problems here as soon as it notices them.')),
    open.length > 6 ? link('/system/alerts', `And ${open.length - 6} more`) : null);
}
