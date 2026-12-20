// /system/power: restart or shut down. /system/about: versions and hardware.
import { h, mount, get, post, action, confirmDialog, bytes, icon } from '../../ui.js';
import { page, facts, outside, uptimeText, cardHead } from './common.js';

export async function renderPower(el) {
  // How long the NAS has been on, if TrueNAS says; the page works without it.
  const about = await get('/api/system/about').catch(() => null);
  const result = h('div');
  const run = (what) => action(async () => {
    const restart = what === 'restart';
    const ok = await confirmDialog(restart
      ? { title: 'Restart the NAS?', confirm: 'Restart',
        text: 'Shared folders, apps and virtual machines stop for a few minutes while the NAS restarts. Anyone copying files right now will be interrupted. OpenHex asks you to sign in again afterwards.' }
      : { title: 'Shut down the NAS?', confirm: 'Shut down', danger: true,
        text: 'The NAS turns off completely. Shared folders, apps and virtual machines stop until someone presses its power button. OpenHex cannot turn it back on.' });
    if (!ok) return;
    const r = await post('/api/system/power', { action: what });
    result.replaceChildren(h('div.notice.warn', icon('power'), h('p', r.message)));
  });
  const row = (ic, tone, title, text, button) => h('div.sys-power-row',
    h('span.tone-tile.' + tone, icon(ic)),
    h('div.sys-power-text', h('strong', title), h('p.muted.sys-small', text)),
    button);
  mount(el, page('power', { title: 'Restart or shut down', text: 'Always use these instead of pulling the plug: they let TrueNAS finish writing and protect your files.' },
    about && about.uptime_seconds ? h('section.card.sys-section.sys-uptime',
      h('div.sys-uptime-dot', h('span.dot.ok')),
      h('div', h('span.sys-eyebrow', 'Running for'), h('div.sys-uptime-num', uptimeText(about.uptime_seconds))),
      h('span.muted.sys-small.sys-uptime-note', about.hostname ? `${about.hostname} is on and working.` : 'The NAS is on and working.')) : null,
    result,
    h('section.card.danger-zone.sys-section.sys-power',
      cardHead('power', 'bad', 'Power', 'Everything on the NAS stops while it is off.'),
      row('rotate-cw', 'warn', 'Restart', 'Turns the NAS off and on again. Takes a few minutes. Needed after some updates.',
        h('button', { type: 'button', onclick: run('restart') }, icon('rotate-cw'), 'Restart')),
      row('power', 'bad', 'Shut down', 'Turns the NAS off, for example before moving it or opening the case.',
        h('button.danger', { type: 'button', onclick: run('shutdown') }, icon('power'), 'Shut down')))));
}

export async function renderAbout(el, ctx) {
  const a = await get('/api/system/about');
  const meta = (ctx && ctx.meta) || {};
  mount(el, page('about', { title: 'About', text: null },
    h('section.card.sys-section.sys-about-hero',
      h('img.sys-logo', { src: '/img/logo.svg', alt: '' }),
      h('div',
        h('h2', 'OpenHex', meta.version ? h('span.pill.info', meta.version) : null),
        h('p.muted', 'OpenHex is free, open-source software that runs entirely on your own network. It has no account and talks to no online service. ',
          outside(a.source, 'Source code and help on GitHub'), '.'))),
    h('div.sys-split',
      h('section.card.sys-section',
        cardHead('package', 'violet', 'Software'),
        facts([
          ['OpenHex', meta.version || 'unknown'],
          ['TrueNAS', a.truenas_version],
          ['Running for', a.uptime_seconds ? uptimeText(a.uptime_seconds) : null],
        ])),
      h('section.card.sys-section',
        cardHead('microchip', 'teal', 'Hardware'),
        facts([
          ['Name', a.hostname],
          ['Model', [a.manufacturer, a.product].filter(Boolean).join(' ') || null],
          ['Processor', a.cpu ? `${a.cpu}${a.cores ? ` (${a.cores} threads)` : ''}` : null],
          ['Memory', a.memory ? `${bytes(a.memory)}${a.ecc ? ', error-correcting (ECC)' : ''}` : null],
          ['Serial number', a.serial || null],
        ])))));
}
