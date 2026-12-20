// /vms/new: a step-by-step wizard that makes a virtual machine.
import { h, mount, get, post, link, empty, toast, go, field, pageHead, card, notice, kvList, icon, list } from '../../ui.js';
import { pickISO, isoHelp, memText, coresText, osIcon, staticRow } from './common.js';
import { sizeControls, sizeLine, bestPool, leftForNAS, diskText } from './size.js';

const STEPS = ['System', 'Installer', 'Size', 'Network and screen', 'Review'];
const QUESTIONS = ['What will this virtual machine run?', 'Pick the installer', 'Name and size', 'Network and screen', 'Check and create'];
const LEADS = [
  'This picks sensible settings. You can change them on the next steps.',
  'The installer is the system you are putting on the virtual machine.',
  'The size below suits what you picked. Most people can go straight on.',
  'How the virtual machine reaches your network, and how you see its screen.',
  'Nothing is made until you press Create.',
];
const PRESET_OS = { windows: 'Windows', linux: 'Linux' };
const NAME_RE = /^[A-Za-z0-9_]+$/;

export async function renderWizard(el) {
  const opt = await get('/api/vms/options');
  const headOf = (text) => pageHead({ title: 'New virtual machine', back: { href: '/vms', label: 'Virtual machines' }, text, help: 'vms' });
  if (!opt.virtualization.supported) {
    mount(el, headOf('Run Windows, Linux or Home Assistant OS right on your NAS.'),
      notice('warn', [h('strong', 'Virtual machines cannot run on this NAS yet. '), opt.virtualization.message]));
    return;
  }
  if (!opt.pools.length) {
    mount(el, headOf('Run Windows, Linux or Home Assistant OS right on your NAS.'),
      card({}, empty({ icon: 'hard-drive', title: 'Set up storage first' }, 'A virtual machine keeps its disk in a storage pool. Make a pool, then come back here.',
        link('/setup', h('span.button.primary', 'Set up storage')))));
    return;
  }
  const host = opt.host;
  const taken = new Set(opt.taken_names || []);
  const use = opt.memory_use || { known: false };
  const memCap = use.known ? use.hard_max_mib : Infinity;
  // memory is in MiB, disk in GiB.
  const st = { step: 0, kind: '', iso: '', name: '', cores: 2, memory: 4096, disk: 32, pool: bestPool(opt.pools, 32).name, sizeOpen: false,
    network: '', display: 'web', password: '', autostart: false, legacy: false };

  const freeName = (base) => {
    let n = base; let i = 2;
    while (taken.has(n.toLowerCase())) n = `${base}${i++}`;
    return n;
  };
  const setKind = (p) => {
    st.kind = p.kind;
    st.cores = Math.min(p.cores, host.max_cpus);
    st.memory = Math.min(p.memory_mib, memCap);
    st.disk = p.disk_gib;
    st.pool = bestPool(opt.pools, p.disk_gib).name;
    st.sizeOpen = false;
    if (!st.name || st.autoName) { st.name = freeName(p.name); st.autoName = true; }
  };
  const preset = () => opt.presets.find((p) => p.kind === st.kind);
  const displayText = { web: 'In the web browser', vnc: 'VNC app', none: 'None' };

  const frame = h('div.vm-wizard');

  const render = () => {
    const steps = h('ol.steps.vm-steps', { 'aria-label': 'Steps' }, STEPS.map((x, i) => h('li' + (i === st.step ? '.current' : i < st.step ? '.done' : ''), { 'aria-current': i === st.step ? 'step' : null }, x)));
    const msg = h('p.error.vm-msg', { role: 'alert' });
    const next = (check) => h('button.primary', { type: 'button', onclick: () => {
      const problem = check ? check() : '';
      if (problem) { msg.textContent = problem; return; }
      st.step++; render();
    } }, 'Next');
    const prev = st.step > 0 ? h('button', { type: 'button', onclick: () => { st.step--; render(); } }, 'Back') : null;
    // The foot of every step: Cancel on the left as a quiet button, then Back
    // and the step's main button on the right. On phones it sticks to the bottom.
    let foot = null;
    const nav = (...right) => { foot = [link('/vms', h('span.button.ghost', 'Cancel')), h('span.vm-msg-slot', msg), prev, ...right]; return null; };
    const body = stepBody(next, nav, msg);
    mount(frame, steps, card({ title: QUESTIONS[st.step], sub: `Step ${st.step + 1} of ${STEPS.length}. ${LEADS[st.step]}`, foot, cls: 'vm-step' }, body));
  };

  const stepBody = (next, nav, msg) => {
    switch (st.step) {
      case 0: return [
        h('div.vm-presets', opt.presets.map((p) => h('label.choice.vm-preset',
          h('input', { type: 'radio', name: 'kind', value: p.kind, checked: st.kind === p.kind, onchange: () => setKind(p) }),
          h('span.vm-preset-ico', icon(osIcon(PRESET_OS[p.kind] || ''))),
          h('strong.vm-preset-name', p.label),
          h('span.vm-preset-help', p.help),
          h('span.vm-preset-spec', `${coresText(Math.min(p.cores, host.max_cpus))}, ${memText(p.memory_mib)} memory, ${p.disk_gib} GB disk`)))),
        nav(next(() => (st.kind ? '' : 'Pick one of the options.'))),
      ];
      case 1: {
        const current = st.iso
          ? staticRow({ media: 'disc-3', title: h('code.vm-path', st.iso), sub: 'Picked',
            side: [h('button.sm.ghost', { type: 'button', onclick: () => { st.iso = ''; render(); } }, 'Remove'),
              h('button.sm', { type: 'button', onclick: pick }, 'Pick another file')] })
          : staticRow({ media: 'disc-3', title: 'No installer picked yet',
            sub: 'You can also go on without one and insert it later from the virtual machine\'s page.',
            side: h('button.sm', { type: 'button', onclick: pick }, 'Pick installer file') });
        return [isoHelp(), list([current], { cls: 'vm-iso-pick' }), nav(next())];
      }
      case 2: {
        const p = preset();
        const name = h('input', { name: 'name', value: st.name, autocomplete: 'off', required: true, maxlength: 100,
          oninput: (e) => { st.name = e.target.value.trim(); st.autoName = false; } });
        const ctl = sizeControls({ host, use, preset: p, pools: opt.pools, st, disk: true });
        const left = leftForNAS(use, st.memory);
        const tight = left !== null && left < use.floor_mib;
        // The preset already chose good values, so most people only read them and press Next.
        if (ctl.problem() || tight) st.sizeOpen = true;
        const recommended = p && st.cores === Math.min(p.cores, host.max_cpus) && st.memory === p.memory_mib && st.disk === p.disk_gib;
        const summary = h('div.vm-size-summary',
          h('div.vm-size-summary-text',
            h('strong', sizeLine(st)),
            h('span', [recommended ? `Recommended for ${p.label}.` : null,
              left !== null ? `Leaves ${memText(left)} of memory for the NAS.` : null].filter(Boolean).join(' '))),
          h('button.sm', { type: 'button', 'aria-expanded': 'false', onclick: () => { st.sizeOpen = true; render(); } }, 'Change'));
        return [
          field('Name', name, 'Letters, numbers and _ only, no spaces. For example Windows11 or HomeAssistant.'),
          h('fieldset.vm-group.vm-size-group', h('legend', 'Size'), st.sizeOpen ? ctl.el : summary),
          nav(next(() => {
            if (!st.name) return 'Give the virtual machine a name.';
            if (!NAME_RE.test(st.name)) return 'Use only letters, numbers and _ in the name, with no spaces or dashes.';
            if (taken.has(st.name.toLowerCase())) return `A virtual machine called ${st.name} already exists.`;
            return ctl.problem();
          })),
        ];
      }
      case 3: {
        const nets = [
          { value: '', label: 'Your home network', help: 'The virtual machine gets its own address on your network, through the NAS\'s main connection. It may not be able to reach the NAS itself; pick a bridge for that.' },
          ...opt.bridges.map((b) => ({ value: b, label: `Bridge ${b} (recommended)`, help: 'Joins your home network and can also reach the NAS\'s own shared folders.' })),
          ...opt.interfaces.map((i) => ({ value: i, label: `Network port ${i}`, help: 'Joins your home network directly through this port. It cannot talk to the NAS itself.' })),
        ];
        if (st.network === '' && opt.bridges.length && !st.netPicked) st.network = opt.bridges[0];
        const pw = h('input', { type: 'password', autocomplete: 'new-password', value: st.password, maxlength: st.display === 'vnc' ? 8 : 64,
          oninput: (e) => { st.password = e.target.value; } });
        const opt2 = (name, o, checked, onchange) => h('label.choice.vm-opt',
          h('input', { type: 'radio', name, value: o.value, checked, onchange }),
          h('span.vm-opt-text', h('strong', o.label), h('span.hint', o.help)));
        return [
          h('fieldset.vm-group', h('legend', 'Network'),
            h('div.vm-choices', nets.map((n) => opt2('network', n, st.network === n.value, () => { st.network = n.value; st.netPicked = true; }))),
            opt.bridges.length ? null : h('p.hint', 'To let it reach the NAS\'s shared folders and apps too, ',
              link('/system/network', 'set up a bridge in Settings, Network'), ' first. You can switch it over later.')),
          h('fieldset.vm-group', h('legend', 'Screen'),
            h('div.vm-choices', [
              { value: 'web', label: 'Show the screen in my web browser (recommended)', help: 'You need it to click through the installer. It opens from the virtual machine\'s page.' },
              { value: 'vnc', label: 'Use a VNC app', help: 'For people who already use a VNC viewer. Any computer on your network can connect, so it needs a password of 6 to 8 characters.' },
              { value: 'none', label: 'No screen', help: 'Only for systems you reach over the network once they are installed.' },
            ].map((d) => opt2('display', d, st.display === d.value, () => { st.display = d.value; render(); }))),
            st.display !== 'none' ? h('div.vm-fields', field(st.display === 'vnc' ? 'Screen password' : 'Screen password (optional)', pw,
              st.display === 'vnc' ? '6 to 8 characters.' : 'Asked for when the screen opens.')) : null),
          h('fieldset.vm-group', h('legend', 'Start-up'),
            h('label.check', h('input', { type: 'checkbox', checked: st.autostart, onchange: (e) => { st.autostart = e.target.checked; } }),
              h('span', 'Start this virtual machine whenever the NAS starts')),
            h('details.vm-advanced', h('summary', 'Advanced'),
              h('label.check', h('input', { type: 'checkbox', checked: st.legacy, onchange: (e) => { st.legacy = e.target.checked; } }),
                h('span', 'Use legacy BIOS instead of UEFI', h('div.hint', 'Only for old systems that will not start otherwise. Turns off Secure Boot.'))))),
          nav(next(() => (st.display === 'vnc' && (st.password.length < 6 || st.password.length > 8) ? 'Give the VNC screen a password of 6 to 8 characters.' : ''))),
        ];
      }
      default: {
        const p = preset();
        const netLabel = !st.network ? 'Your home network' : opt.bridges.includes(st.network) ? `Bridge ${st.network}` : `Network port ${st.network}`;
        const rows = [
          ['Name', st.name],
          ['Runs', p ? p.label : st.kind],
          ['Installer', st.iso || 'None yet'],
          ['Processor cores', String(st.cores)],
          ['Memory', memText(st.memory)],
          ['Disk', `${diskText(st.disk)} on ${st.pool}`],
          ['Network', netLabel],
          ['Screen', displayText[st.display]],
          ['Starts with the NAS', st.autostart ? 'Yes' : 'No'],
          ['Firmware', st.legacy ? 'Legacy BIOS' : (p && p.secure_boot ? 'UEFI with Secure Boot' : 'UEFI')],
        ];
        if (p && p.tpm) rows.push(['Security chip (TPM)', 'Yes, as Windows 11 needs']);
        const create = h('button.primary', { type: 'button', onclick: async (e) => {
          const btn = e.currentTarget;
          btn.disabled = true;
          msg.textContent = '';
          try {
            const r = await post('/api/vms', {
              kind: st.kind, name: st.name, cores: st.cores, memory_mib: Math.round(st.memory), disk_gib: Math.round(st.disk),
              pool: st.pool, iso: st.iso, network: st.network, display: st.display, password: st.display === 'none' ? '' : st.password,
              autostart: st.autostart, legacy_bios: st.legacy,
            });
            toast(`${r.name} is ready. Start it and open its screen to install.`);
            for (const n of r.notes || []) toast(n, 'error');
            go(`/vms/${r.id}`);
          } catch (err) { msg.textContent = err.message; btn.disabled = false; }
        } }, 'Create virtual machine');
        return [
          kvList(rows.map(([k, v]) => [k, k === 'Installer' && st.iso ? h('code.vm-path', v) : v])),
          notice('info', `Creating it sets aside ${diskText(st.disk)} on ${st.pool}. Nothing starts until you press Start.`),
          nav(create),
        ];
      }
    }
  };

  async function pick() {
    const p = await pickISO();
    if (p) { st.iso = p; render(); }
  }

  mount(el, headOf('Five short steps. Nothing is made until you check everything on the last one.'), frame);
  render();
}
