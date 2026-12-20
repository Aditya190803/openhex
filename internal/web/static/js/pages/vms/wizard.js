// /vms/new: a step-by-step wizard that makes a virtual machine.
import { h, mount, get, post, link, empty, toast, go, bytes, field, icon } from '../../ui.js';
import { pickISO, isoHelp, memText, presetLook, chip, tile, cardHead } from './common.js';

const STEPS = ['What for', 'Installer', 'Size', 'Network and screen', 'Check and create'];
const STEP_ICONS = ['sparkles', 'disc-3', 'sliders-horizontal', 'network', 'list-checks'];
const NAME_RE = /^[A-Za-z0-9_]+$/;

function backLink() {
  const a = link('/vms', icon('arrow-left'), 'Virtual machines');
  a.className = 'back-link';
  return a;
}


export async function renderWizard(el) {
  const opt = await get('/api/vms/options');
  const back = backLink();
  const headOf = (text) => h('div.page-head', h('div', h('h1', 'New virtual machine'), h('p', text)));
  if (!opt.virtualization.supported) {
    mount(el, back, headOf('Run Windows, Linux or Home Assistant OS right on your NAS.'),
      h('div.notice.warn', h('strong', 'Virtual machines cannot run on this NAS yet. '), opt.virtualization.message));
    return;
  }
  if (!opt.pools.length) {
    mount(el, back, headOf('Run Windows, Linux or Home Assistant OS right on your NAS.'),
      empty({ icon: 'hard-drive', title: 'Set up storage first' }, 'A virtual machine keeps its disk in a storage pool. Make a pool, then come back here.',
        link('/setup', h('span.button.primary', icon('hard-drive'), 'Set up storage'))));
    return;
  }
  const host = opt.host;
  const taken = new Set(opt.taken_names || []);
  const firstPool = [...opt.pools].sort((a, b) => b.free - a.free)[0];
  const st = { step: 0, kind: '', iso: '', name: '', cores: 2, memory: 4, disk: 32, pool: firstPool.name,
    network: '', display: 'web', password: '', autostart: false, legacy: false };

  const freeName = (base) => {
    let n = base; let i = 2;
    while (taken.has(n.toLowerCase())) n = `${base}${i++}`;
    return n;
  };
  const setKind = (p) => {
    st.kind = p.kind;
    st.cores = Math.min(p.cores, host.max_cpus);
    st.memory = p.memory_mib / 1024;
    st.disk = p.disk_gib;
    if (!st.name || st.autoName) { st.name = freeName(p.name); st.autoName = true; }
  };
  const preset = () => opt.presets.find((p) => p.kind === st.kind);
  const displayText = { web: 'In the web browser', vnc: 'VNC app', none: 'None' };

  const frame = h('div.vm-wizard');
  let asideBody = null;

  // The running summary beside the steps.
  const aside = () => {
    const p = preset();
    const look = presetLook(st.kind);
    const row = (ico, k, v) => h('li', icon(ico), h('span.vm-aside-k', k), h('span.vm-aside-v', v));
    return h('aside.card.vm-aside',
      h('div.vm-aside-top',
        p ? tile(look.icon, look.tone, true) : h('span.tone-tile.big', icon('monitor')),
        h('div', h('strong', st.name || 'Your virtual machine'), h('span.hint', p ? p.label : 'Pick what it runs first'))),
      p ? h('ul.vm-aside-list',
        row('disc-3', 'Installer', st.iso ? st.iso.split('/').pop() : 'None yet'),
        row('cpu', 'Cores', String(st.cores)),
        row('memory-stick', 'Memory', memText(Math.round(st.memory * 1024))),
        row('hard-drive', 'Disk', `${st.disk} GB in ${st.pool}`),
        st.step >= 3 ? row('network', 'Network', st.network || 'Home network') : null,
        st.step >= 3 ? row('monitor', 'Display', displayText[st.display]) : null) : null,
      h('p.hint.vm-aside-note', icon('info'), 'Nothing is made until the last step.'));
  };
  const refreshAside = () => { if (asideBody) { const n = aside(); asideBody.replaceWith(n); asideBody = n; } };

  const render = () => {
    const steps = h('ol.steps.vm-steps', STEPS.map((s, i) => h('li' + (i === st.step ? '.current' : i < st.step ? '.done' : ''), { 'aria-current': i === st.step ? 'step' : null }, s)));
    const msg = h('p.error', { role: 'alert' });
    const next = (check) => h('button.primary', { type: 'button', onclick: () => {
      const problem = check ? check() : '';
      if (problem) { msg.textContent = problem; return; }
      st.step++; render();
    } }, 'Next', icon('arrow-right'));
    const prev = st.step > 0 ? h('button', { type: 'button', onclick: () => { st.step--; render(); } }, icon('arrow-left'), 'Back') : null;
    // The footer of every step: Cancel on the left as a quiet button, then Back
    // and the step's main button on the right. On phones it sticks to the bottom.
    const nav = (...right) => h('div.actions.vm-wizard-nav',
      link('/vms', h('span.button.vm-cancel', 'Cancel')),
      h('div.vm-wizard-nav-end', prev, ...right));
    const last = st.step === STEPS.length - 1;
    const card = h('section.card.vm-step',
      cardHead(STEP_ICONS[st.step], 'accent', STEPS[st.step], h('span.vm-step-count', `Step ${st.step + 1} of ${STEPS.length}`)),
      stepBody(next, nav, msg));
    asideBody = last ? null : aside();
    mount(frame, steps, h('div.vm-wizard-grid' + (last ? '.last' : ''), card, asideBody));
  };

  const stepBody = (next, nav, msg) => {
    switch (st.step) {
      case 0: return [
        h('h2.vm-step-q', 'What will this virtual machine run?'),
        h('p.muted', 'This picks sensible settings. You can change them on the next steps.'),
        h('div.vm-presets', opt.presets.map((p) => {
          const look = presetLook(p.kind);
          return h('label.choice.vm-preset',
            h('input', { type: 'radio', name: 'kind', value: p.kind, checked: st.kind === p.kind, onchange: () => { setKind(p); refreshAside(); } }),
            tile(look.icon, look.tone, true),
            h('strong.vm-preset-name', p.label), h('span.hint', p.help),
            h('span.vm-chips',
              chip('cpu', `${Math.min(p.cores, host.max_cpus)} cores`),
              chip('memory-stick', memText(p.memory_mib)),
              chip('hard-drive', `${p.disk_gib} GB`)));
        })),
        msg, nav(next(() => (st.kind ? '' : 'Pick one of the options.'))),
      ];
      case 1: {
        const current = st.iso
          ? h('div.vm-iso-pick.picked',
            h('span.vm-disc-ico', icon('disc-3')),
            h('div.vm-row-text.grow', h('span.hint', 'Installer'), h('code', st.iso)),
            h('div.vm-row-actions',
              h('button.small', { type: 'button', onclick: pick }, icon('refresh-cw'), 'Pick another file'),
              h('button.small.ghost', { type: 'button', onclick: () => { st.iso = ''; render(); } }, icon('x'), 'Remove')))
          : h('div.vm-iso-pick',
            h('span.vm-disc-ico', icon('disc-3')),
            h('div.vm-row-text.grow', h('strong', 'No installer picked yet.'),
              h('span.hint', 'You can also go on without one and insert the installer later from the virtual machine\'s page.')),
            h('button.primary', { type: 'button', onclick: pick }, icon('folder-open'), 'Pick installer file'));
        return [isoHelp(), current, msg, nav(next())];
      }
      case 2: {
        const p = preset();
        const name = h('input', { name: 'name', value: st.name, autocomplete: 'off', required: true, maxlength: 100,
          oninput: (e) => { st.name = e.target.value.trim(); st.autoName = false; refreshAside(); } });
        const cores = h('input', { type: 'number', min: 1, max: host.max_cpus, value: st.cores, oninput: (e) => { st.cores = Number(e.target.value); refreshAside(); } });
        const memory = h('input', { type: 'number', min: 0.5, step: 0.5, max: Math.max(1, Math.floor(host.memory_mib / 1024) - 1), value: st.memory, oninput: (e) => { st.memory = Number(e.target.value); refreshAside(); } });
        const disk = h('input', { type: 'number', min: 1, step: 1, value: st.disk, oninput: (e) => { st.disk = Number(e.target.value); refreshAside(); } });
        const pool = h('select', { onchange: (e) => { st.pool = e.target.value; refreshAside(); } },
          opt.pools.map((x) => h('option', { value: x.name, selected: x.name === st.pool }, `${x.name} (${bytes(x.free)} free)`)));
        const memHelp = [
          host.memory_mib ? `Your NAS has ${memText(host.memory_mib)} of memory.` : '',
          host.available_known ? ` About ${memText(host.available_mib)} is free for virtual machines right now.` : '',
          p && p.min_memory_mib ? ` ${p.label} needs at least ${memText(p.min_memory_mib)}.` : '',
        ].join('');
        const group = (ico, title, ...kids) => h('div.vm-group', h('h3.vm-sub', icon(ico), title), kids);
        return [
          group('square-pen', 'Name',
            field('Name', name, 'Letters, numbers and _ only, no spaces. For example Windows11 or HomeAssistant.')),
          group('cpu', 'Processor and memory',
            h('div.vm-fields',
              field('Processor cores', cores, `Up to ${host.max_cpus}. More cores make it faster but leave less for the NAS.`),
              field('Memory (GB)', memory, memHelp))),
          group('hard-drive', 'Disk',
            h('div.vm-fields',
              field('Disk size (GB)', disk, p && p.kind === 'windows' ? 'Windows needs at least 64 GB.' : 'Room for the system and its programs.'),
              field('Pool for the disk', pool, 'The disk space is set aside in this pool straight away.'))),
          msg,
          nav(next(() => {
            if (!st.name) return 'Give the virtual machine a name.';
            if (!NAME_RE.test(st.name)) return 'Use only letters, numbers and _ in the name, with no spaces or dashes.';
            if (taken.has(st.name.toLowerCase())) return `A virtual machine called ${st.name} already exists.`;
            if (!(st.cores >= 1 && st.cores <= host.max_cpus)) return `Pick between 1 and ${host.max_cpus} processor cores.`;
            if (!(st.memory >= 0.25)) return 'Give it at least 0.25 GB of memory.';
            if (!(st.disk >= 1)) return 'Give it a disk of at least 1 GB.';
            const pl = opt.pools.find((x) => x.name === st.pool);
            if (pl && st.disk * 2 ** 30 > pl.free) return `Pool ${pl.name} has only ${bytes(pl.free)} free.`;
            return '';
          })),
        ];
      }
      case 3: {
        const nets = [
          { value: '', ico: 'router', label: 'Your home network', help: 'The virtual machine gets its own address on your network, through the NAS\'s main connection. It may not be able to reach the NAS itself; pick a bridge for that.' },
          ...opt.bridges.map((b) => ({ value: b, ico: 'git-branch', label: `Bridge ${b} (recommended)`, help: 'Joins your home network and can also reach the NAS\'s own shared folders.' })),
          ...opt.interfaces.map((i) => ({ value: i, ico: 'ethernet-port', label: `Network port ${i}`, help: 'Joins your home network directly through this port. It cannot talk to the NAS itself.' })),
        ];
        if (st.network === '' && opt.bridges.length && !st.netPicked) st.network = opt.bridges[0];
        const pw = h('input', { type: 'password', autocomplete: 'new-password', value: st.password, maxlength: st.display === 'vnc' ? 8 : 64,
          oninput: (e) => { st.password = e.target.value; } });
        const opt2 = (name, o, checked, onchange) => h('label.choice.vm-opt',
          h('input', { type: 'radio', name, value: o.value, checked, onchange }),
          tile(o.ico, 'accent'), h('span.vm-opt-text', h('strong', o.label), h('span.hint', o.help)));
        return [
          h('div.vm-group', h('h3.vm-sub', icon('network'), 'Network'),
            nets.map((n) => opt2('network', n, st.network === n.value, () => { st.network = n.value; st.netPicked = true; refreshAside(); }))),
          h('div.vm-group', h('h3.vm-sub', icon('monitor'), 'Screen'),
            h('div.vm-screens', [
              { value: 'web', ico: 'monitor-play', label: 'Show the screen in my web browser (recommended)', help: 'You need it to click through the installer. It opens from the virtual machine\'s page.' },
              { value: 'vnc', ico: 'monitor-smartphone', label: 'Use a VNC app', help: 'For people who already use a VNC viewer. Any computer on your network can connect, so it needs a password of 6 to 8 characters.' },
              { value: 'none', ico: 'eye-off', label: 'No screen', help: 'Only for systems you reach over the network once they are installed.' },
            ].map((d) => opt2('display', d, st.display === d.value, () => { st.display = d.value; render(); }))),
            st.display !== 'none' ? h('div.vm-fields', field(st.display === 'vnc' ? 'Screen password' : 'Screen password (optional)', pw,
              st.display === 'vnc' ? '6 to 8 characters.' : 'Asked for when the screen opens.')) : null),
          h('div.vm-group', h('h3.vm-sub', icon('power'), 'Start-up'),
            h('label.check', h('input', { type: 'checkbox', checked: st.autostart, onchange: (e) => { st.autostart = e.target.checked; } }),
              h('span', 'Start this virtual machine whenever the NAS starts')),
            h('details.vm-advanced', h('summary', 'Advanced'),
              h('label.check', h('input', { type: 'checkbox', checked: st.legacy, onchange: (e) => { st.legacy = e.target.checked; } }),
                h('span', 'Use legacy BIOS instead of UEFI', h('div.hint', 'Only for old systems that will not start otherwise. Turns off Secure Boot.'))))),
          msg,
          nav(next(() => (st.display === 'vnc' && (st.password.length < 6 || st.password.length > 8) ? 'Give the VNC screen a password of 6 to 8 characters.' : ''))),
        ];
      }
      default: {
        const p = preset();
        const look = presetLook(st.kind);
        const netLabel = st.network ? st.network : 'Your home network';
        const rows = [
          ['square-pen', 'Name', st.name],
          ['layers', 'Runs', p ? p.label : st.kind],
          ['disc-3', 'Installer', st.iso || 'None yet'],
          ['cpu', 'Processor cores', String(st.cores)],
          ['memory-stick', 'Memory', memText(Math.round(st.memory * 1024))],
          ['hard-drive', 'Disk', `${st.disk} GB in pool ${st.pool}`],
          ['network', 'Network', netLabel],
          ['monitor', 'Screen', displayText[st.display]],
          ['zap', 'Starts with the NAS', st.autostart ? 'Yes' : 'No'],
          ['shield-check', 'Firmware', st.legacy ? 'Legacy BIOS' : (p && p.secure_boot ? 'UEFI with Secure Boot' : 'UEFI')],
        ];
        if (p && p.tpm) rows.push(['key-round', 'Security chip (TPM)', 'Yes, as Windows 11 needs']);
        const create = h('button.primary', { type: 'button', onclick: async (e) => {
          const btn = e.currentTarget;
          btn.disabled = true;
          msg.textContent = '';
          try {
            const r = await post('/api/vms', {
              kind: st.kind, name: st.name, cores: st.cores, memory_mib: Math.round(st.memory * 1024), disk_gib: Math.round(st.disk),
              pool: st.pool, iso: st.iso, network: st.network, display: st.display, password: st.display === 'none' ? '' : st.password,
              autostart: st.autostart, legacy_bios: st.legacy,
            });
            toast(`${r.name} is ready. Start it and open its screen to install.`);
            for (const n of r.notes || []) toast(n, 'error');
            go(`/vms/${r.id}`);
          } catch (err) { msg.textContent = err.message; btn.disabled = false; }
        } }, icon('check'), 'Create virtual machine');
        return [
          h('div.vm-review-top',
            tile(look.icon, look.tone, true),
            h('div', h('strong.vm-review-name', st.name), h('span.hint', p ? p.label : st.kind)),
            h('span.vm-chips',
              chip('cpu', `${st.cores} ${st.cores === 1 ? 'core' : 'cores'}`),
              chip('memory-stick', memText(Math.round(st.memory * 1024))),
              chip('hard-drive', `${st.disk} GB`))),
          h('dl.vm-summary', rows.map(([ico, k, v]) => h('div.vm-summary-row' + (k === 'Installer' ? '.wide' : ''), h('dt', icon(ico), k), h('dd', v)))),
          h('div.notice.vm-review-note', icon('info'), h('span.grow', `Creating it sets aside ${st.disk} GB in pool ${st.pool}. Nothing starts until you press Start.`)),
          msg, nav(create),
        ];
      }
    }
  };

  async function pick() {
    const p = await pickISO();
    if (p) { st.iso = p; render(); }
  }

  mount(el, back, headOf('A few short steps. Nothing is made until you check everything on the last step.'), frame);
  render();
}
