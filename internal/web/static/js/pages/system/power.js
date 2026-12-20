// /system/power: restart or shut down. /system/about: versions and hardware.
import { h, mount, get, post, action, confirmDialog, bytes } from '../../ui.js';
import { page, block, panel, facts, outside, uptimeText } from './common.js';

export async function renderPower(el) {
  // How long the NAS has been on, if TrueNAS says; the page works without it.
  const about = await get('/api/system/about').catch(() => null);
  const result = h('div.sys-done');
  const run = (what) => action(async () => {
    const restart = what === 'restart';
    const ok = await confirmDialog(restart
      ? { title: 'Restart the NAS?', confirm: 'Restart',
        text: 'Shared folders, apps and virtual machines stop for a few minutes while the NAS restarts. Anyone copying files right now will be interrupted. OpenHex asks you to sign in again afterwards.' }
      : { title: 'Shut down the NAS?', confirm: 'Shut down', danger: true,
        text: 'The NAS turns off completely. Shared folders, apps and virtual machines stop until someone presses its power button. OpenHex cannot turn it back on.' });
    if (!ok) return;
    const r = await post('/api/system/power', { action: what });
    result.replaceChildren(h('div.notice.warn', h('p', r.message)));
  });
  const row = (title, text, button) => h('li.sys-item',
    h('div.sys-item-main', h('span.sys-item-title', title), h('span.sys-item-sub', text)),
    h('span.sys-item-act', button));
  const on = about && about.uptime_seconds
    ? `${about.hostname ? `Your NAS, ${about.hostname},` : 'Your NAS'} has been on for ${uptimeText(about.uptime_seconds)}. `
    : '';
  mount(el, page('power', { title: 'Restart or shut down', text: `${on}Use these instead of pulling the plug: they let TrueNAS finish writing and protect your files.` },
    result,
    panel(h('ul.sys-list',
      row('Restart', 'Turns the NAS off and on again. Takes a few minutes. Needed after some updates.',
        h('button', { type: 'button', onclick: run('restart') }, 'Restart')),
      row('Shut down', 'Turns the NAS off, for example before moving it or opening the case. Someone has to press its power button to turn it back on.',
        h('button.sys-danger-btn', { type: 'button', onclick: run('shutdown') }, 'Shut down'))))));
}

export async function renderAbout(el, ctx) {
  const a = await get('/api/system/about');
  const meta = (ctx && ctx.meta) || {};
  mount(el, page('about', { title: 'About', text: [
    'OpenHex is free, open-source software that runs entirely on your own network. It has no account and talks to no online service. The source code and help are on ',
    outside(a.source, 'GitHub'), '.'] },
    block('Software', null, panel(facts([
      ['OpenHex', meta.version || 'Unknown'],
      ['TrueNAS', a.truenas_version],
      ['Running for', a.uptime_seconds ? uptimeText(a.uptime_seconds) : null],
    ]))),
    block('Hardware', null, panel(facts([
      ['Name', a.hostname],
      ['Model', [a.manufacturer, a.product].filter(Boolean).join(' ') || null],
      ['Processor', a.cpu ? `${a.cpu}${a.cores ? ` (${a.cores} threads)` : ''}` : null],
      ['Memory', a.memory ? `${bytes(a.memory)}${a.ecc ? ', error-correcting (ECC)' : ''}` : null],
      ['Serial number', a.serial ? h('span.sys-mono', a.serial) : null],
    ])))));
}
