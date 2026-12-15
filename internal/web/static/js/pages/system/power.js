// /system/power: restart or shut down. /system/about: versions and hardware.
import { h, mount, get, post, action, confirmDialog, bytes } from '../../ui.js';
import { head, facts, outside, uptimeText } from './common.js';

export async function renderPower(el) {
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
    result.replaceChildren(h('div.notice.warn', r.message));
  });
  mount(el,
    head('power', 'Restart or shut down', 'Always use these instead of pulling the plug: they let TrueNAS finish writing and protect your files.'),
    h('section.card.sys-section',
      h('div.sys-power-row',
        h('div', h('strong', 'Restart'), h('p.muted.sys-small', 'Turns the NAS off and on again. Takes a few minutes. Needed after some updates.')),
        h('button', { type: 'button', onclick: run('restart') }, 'Restart')),
      h('div.sys-power-row',
        h('div', h('strong', 'Shut down'), h('p.muted.sys-small', 'Turns the NAS off, for example before moving it or opening the case.')),
        h('button.danger', { type: 'button', onclick: run('shutdown') }, 'Shut down'))),
    result);
}

export async function renderAbout(el, ctx) {
  const a = await get('/api/system/about');
  const meta = (ctx && ctx.meta) || {};
  mount(el,
    head('about', 'About', null),
    h('section.card.sys-section',
      h('h2', 'Software'),
      facts([
        ['OpenHex', meta.version || 'unknown'],
        ['TrueNAS', a.truenas_version],
        ['Running for', a.uptime_seconds ? uptimeText(a.uptime_seconds) : null],
      ]),
      h('p', 'OpenHex is free, open-source software that runs entirely on your own network. It has no account and talks to no online service. ',
        outside(a.source, 'Source code and help on GitHub'), '.')),
    h('section.card.sys-section',
      h('h2', 'Hardware'),
      facts([
        ['Name', a.hostname],
        ['Model', [a.manufacturer, a.product].filter(Boolean).join(' ') || null],
        ['Processor', a.cpu ? `${a.cpu}${a.cores ? ` (${a.cores} threads)` : ''}` : null],
        ['Memory', a.memory ? `${bytes(a.memory)}${a.ecc ? ', error-correcting (ECC)' : ''}` : null],
        ['Serial number', a.serial || null],
      ])));
}
