// /system/power: restart or shut down. /system/about: versions and hardware.
import { h, mount, get, post, action, confirmDialog, bytes, card, kvList, notice } from '../../ui.js';
import { page, rows, settingRow, outside, uptimeText } from './common.js';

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
    result.replaceChildren(notice('warn', r.message));
  });
  const on = about && about.uptime_seconds
    ? `${about.hostname ? `Your NAS, ${about.hostname},` : 'Your NAS'} has been on for ${uptimeText(about.uptime_seconds)}. `
    : '';
  mount(el, page('power', { title: 'Restart or shut down', text: `${on}Use these instead of pulling the plug: they let TrueNAS finish writing and protect your files.` },
    result,
    card({ title: 'Restart' }, rows(settingRow('Restart the NAS',
      'Turns the NAS off and on again. Takes a few minutes. Needed after some updates.',
      h('button', { type: 'button', onclick: run('restart') }, 'Restart'), { tag: 'div' }))),
    card({ title: 'Shut down', cls: 'danger-zone' }, rows(settingRow('Shut down the NAS',
      'Turns the NAS off, for example before moving it or opening the case. Someone has to press its power button to turn it back on.',
      h('button.danger.sys-danger-btn', { type: 'button', onclick: run('shutdown') }, 'Shut down'), { tag: 'div' })))));
}

export async function renderAbout(el, ctx) {
  const a = await get('/api/system/about');
  const meta = (ctx && ctx.meta) || {};
  mount(el, page('about', { title: 'About', text: [
    'OpenHex is free, open-source software that runs entirely on your own network. It has no account and talks to no online service. The source code and help are on ',
    outside(a.source, 'GitHub'), '.'] },
    card({ title: 'Software' }, kvList([
      ['OpenHex', meta.version || 'Unknown'],
      ['TrueNAS', a.truenas_version],
      ['Running for', a.uptime_seconds ? uptimeText(a.uptime_seconds) : null],
    ])),
    card({ title: 'Hardware' }, kvList([
      ['Name', a.hostname],
      ['Model', [a.manufacturer, a.product].filter(Boolean).join(' ') || null],
      ['Processor', a.cpu ? `${a.cpu}${a.cores ? ` (${a.cores} threads)` : ''}` : null],
      ['Memory', a.memory ? `${bytes(a.memory)}${a.ecc ? ', error-correcting (ECC)' : ''}` : null],
      ['Serial number', a.serial ? h('span.mono', a.serial) : null],
    ]))));
}
