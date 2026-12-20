// Size controls for a virtual machine: processor cores, memory and (when
// making one) the disk and the pool it goes in. Used by the create wizard's
// size step and by the Change size dialog on a VM's page.
//
// Values are picked from a few sensible steps (segmented buttons) with the
// value written out, and a plain sentence says what the choice leaves for the
// NAS. Choices that are risky warn; only what TrueNAS would refuse is blocked.
import { h, segmented, bytes, badge, notice } from '../../ui.js';
import { memText, coresText } from './common.js';

const GIB = 2 ** 30;
const isPow2 = (n) => Number.isInteger(n) && n > 0 && (n & (n - 1)) === 0;

// Pick at most `limit` steps from `cands` up to `max`, always keeping `keep`
// (the current and recommended values). Thins to powers of two first, then
// drops from the small end (or the large end with dropLarge).
export function steps(cands, max, keep = [], { limit = 7, min = 0, addMax = false, dropLarge = false } = {}) {
  const keepSet = new Set(keep.filter((x) => x >= min && x <= max));
  let s = cands.filter((x) => x >= min && x <= max);
  if (addMax && max > 0 && !s.includes(max)) s.push(max);
  if (s.length > limit) {
    const top = s[s.length - 1];
    s = s.filter((x) => isPow2(x) || x === top || keepSet.has(x));
  }
  s = [...new Set([...s, ...keepSet])].sort((a, b) => a - b);
  while (s.length > limit) {
    const i = dropLarge ? s.findLastIndex((x) => !keepSet.has(x)) : s.findIndex((x) => !keepSet.has(x));
    if (i < 0) break;
    s.splice(i, 1);
  }
  return s;
}

const CORE_STEPS = [1, 2, 4, 6, 8, 12, 16, 24, 32, 48, 64, 96, 128];
const MEM_STEPS_GB = [1, 2, 4, 6, 8, 12, 16, 24, 32, 48, 64, 96, 128, 192, 256, 384, 512];
const DISK_STEPS_GB = [8, 16, 32, 64, 128, 256, 512, 1024, 2048, 4096, 8192];

export const diskText = (gib) => (gib >= 1024 && gib % 1024 === 0 ? `${gib / 1024} TB` : `${gib} GB`);

// The most memory a VM may get (MiB): what OpenHex accepts, or 64 GB when the NAS does not say.
const hardMax = (use) => (use && use.known ? use.hard_max_mib : 64 * 1024);
const othersMiB = (use) => (use ? (use.vms_mib || 0) + (use.apps_mib || 0) : 0);
// Memory left for TrueNAS and its file cache once this VM and the others run (MiB).
export const leftForNAS = (use, mib) => (use && use.known ? use.total_mib - othersMiB(use) - mib : null);

// The pool to suggest: healthy, room for the disk, SSD first, then most free.
export function bestPool(pools, needGiB) {
  const fits = (p) => p.free >= needGiB * GIB;
  const score = (p) => (p.healthy !== false ? 4 : 0) + (fits(p) ? 2 : 0) + (p.kind === 'SSD' ? 1 : 0);
  return [...pools].sort((a, b) => score(b) - score(a) || b.free - a.free)[0];
}

// "4 cores, 8 GB memory, 64 GB disk on tank"
export function sizeLine(st, { disk = true } = {}) {
  const parts = [coresText(st.cores), `${memText(st.memory)} memory`];
  if (disk) parts.push(`${diskText(st.disk)} disk on ${st.pool}`);
  return parts.join(', ');
}

// "Your NAS has 12 cores and 32 GB of memory. Other virtual machines and apps
// are set to use 4 GB. This leaves 20 GB for the NAS."
export function contextLine(host, use, mib) {
  const parts = [];
  const nas = [host.cores ? coresText(host.cores) : null, use && use.known ? `${memText(use.total_mib)} of memory` : null].filter(Boolean);
  if (nas.length) parts.push(`Your NAS has ${nas.join(' and ')}.`);
  if (use && use.known) {
    const others = othersMiB(use);
    const vms = use.vms_mib ? use.vms || 1 : 0;
    const apps = use.apps_mib ? Math.max(1, (use.apps || 0) - (use.apps_no_limit || 0)) : 0;
    const who = [vms ? (vms === 1 ? 'another virtual machine' : `${vms} other virtual machines`) : null,
      apps ? (apps === 1 ? 'an app' : `${apps} apps`) : null].filter(Boolean);
    if (others > 0 && who.length) {
      const w = who.join(' and ');
      parts.push(`${w[0].toUpperCase()}${w.slice(1)} ${vms + apps > 1 ? 'are' : 'is'} set to use ${memText(others)}.`);
    } else {
      parts.push('No other virtual machines or apps have memory set aside.');
    }
    const left = leftForNAS(use, mib);
    parts.push(left > 0 ? `This leaves ${memText(left)} for the NAS.` : 'This leaves nothing for the NAS.');
  }
  return parts.join(' ');
}

// A labelled row: the name and the value written out on one line, the
// segmented steps under it, and a hint line.
function row(label, control, value, hint) {
  return h('div.vm-size-row',
    h('div.vm-size-row-head', h('span.vm-size-label', label), value),
    control, hint);
}

// sizeControls({ host, use, preset, pools, st, disk, onChange }):
// st holds { cores, memory (MiB), disk (GiB), pool } and is changed in place.
// Returns { el, problem() }: problem() is a message when Next must wait.
export function sizeControls({ host, use, preset, pools = [], st, disk = true, onChange = () => {} }) {
  const el = h('div.vm-size');
  const p = preset || null;
  const maxCores = Math.max(1, host.max_cpus || host.cores || 1);
  const maxMemGB = Math.max(1, Math.floor(hardMax(use) / 1024));

  // -- cores --
  const coreVal = h('span.vm-size-value');
  const coreHint = h('p.vm-size-hint');
  const coreSteps = steps(CORE_STEPS, maxCores, [st.cores, p && p.cores].filter(Boolean), { addMax: true });
  const cores = segmented(coreSteps.map((n) => ({ id: n, label: String(n) })), st.cores,
    (n) => { st.cores = n; update(); }, { label: 'Processor cores' });
  cores.classList.add('vm-seg');
  const pressed = cores.querySelector('[aria-pressed="true"]');
  if (pressed) pressed.autofocus = true;

  // -- memory (steps in GB, a VM's odd current value kept as it is) --
  const memVal = h('span.vm-size-value');
  const memHint = h('p.vm-size-hint');
  const memKeep = [st.memory, p && p.memory_mib].filter(Boolean);
  const memSteps = steps(MEM_STEPS_GB.map((g) => g * 1024), maxMemGB * 1024, memKeep);
  const memory = segmented(memSteps.map((m) => ({ id: m, label: memText(m) })), st.memory,
    (m) => { st.memory = m; update(); }, { label: 'Memory' });
  memory.classList.add('vm-seg');

  // -- what the memory leaves for the NAS --
  const context = h('div.vm-mem');
  const warnings = h('div.vm-size-warnings');

  // -- disk and pool --
  const diskBox = h('div.vm-size-disk');
  const pool = () => pools.find((x) => x.name === st.pool);
  const freeGiB = () => (pool() ? Math.floor(pool().free / GIB) : 0);
  const minDisk = p ? Math.max(1, p.min_disk_gib || 1) : 1;
  const renderDisk = () => {
    if (!disk) return;
    const free = freeGiB();
    const keep = [st.disk, p && p.disk_gib].filter(Boolean);
    // Tiny disks only show when the drive has little room or they were picked already.
    const from = free >= 512 ? Math.max(minDisk, 16) : minDisk;
    const ds = steps(DISK_STEPS_GB, free, keep, { min: from, limit: 6, dropLarge: true });
    if (ds.length && !ds.includes(st.disk)) st.disk = ds.filter((x) => x <= Math.max(st.disk, ds[0])).pop() || ds[0];
    const diskVal = h('span.vm-size-value', diskText(st.disk));
    const kindOf = (x) => (x.kind === 'SSD' ? 'SSD' : x.kind === 'HDD' ? 'Hard drives' : null);
    const pickPool = pools.length === 1 ? h('p.vm-pool-one', h('strong', pools[0].name), ' ',
      h('span', [kindOf(pools[0]), `${bytes(pools[0].free)} free`].filter(Boolean).join(', '))) : h('div.vm-pools', { role: 'radiogroup', 'aria-label': 'Drive for the disk' }, pools.map((x) => {
      const kindText = kindOf(x);
      const recommended = x.kind === 'SSD' && x.healthy !== false && pools.some((o) => o.kind === 'HDD');
      return h('label.choice.vm-pool',
        h('input', { type: 'radio', name: 'pool', value: x.name, checked: x.name === st.pool, onchange: () => { st.pool = x.name; renderDisk(); update(); } }),
        h('span.vm-pool-text',
          h('span.vm-pool-name', h('strong', x.name), recommended ? badge('info', 'Recommended') : null, x.healthy === false ? badge('warn', 'Needs a look') : null),
          h('span.vm-pool-sub', [kindText, `${bytes(x.free)} free`].filter(Boolean).join(', '))));
    }));
    const hasSSD = pools.some((x) => x.kind === 'SSD');
    const poolHint = hasSSD && pools.some((x) => x.kind === 'HDD')
      ? 'Virtual machines start and run faster from an SSD.'
      : null;
    const sizeRow = ds.length
      ? row('Disk size', Object.assign(segmented(ds.map((g) => ({ id: g, label: diskText(g) })), st.disk,
        (g) => { st.disk = g; diskVal.textContent = diskText(g); onChange(); }, { label: 'Disk size' }), { className: 'segmented vm-seg' }),
      diskVal, h('p.vm-size-hint', 'Room for the system and its programs. The space is set aside on the drive straight away.'))
      : notice('bad', `${st.pool} has only ${bytes(pool() ? pool().free : 0)} free${p ? `, and ${p.label} needs a disk of at least ${minDisk} GB` : ''}. Pick another drive or make room first.`);
    diskBox.replaceChildren(
      h('div.vm-size-row', h('div.vm-size-row-head', h('span.vm-size-label', 'Drive for the disk')), pickPool, poolHint ? h('p.vm-size-hint', poolHint) : null),
      sizeRow);
  };

  // -- requirements of what it runs --
  const needs = p ? h('p.vm-needs',
    `${p.label} needs at least ${coresText(p.min_cores || 1)}, ${memText(p.min_memory_mib)} of memory${disk ? ` and ${p.min_disk_gib} GB of disk` : ''}. `,
    `Recommended: ${coresText(p.cores)}, ${memText(p.memory_mib)} of memory${disk ? ` and ${diskText(p.disk_gib)} of disk` : ''}.`,
    p.tpm ? ' The security chip (TPM) and Secure Boot that Windows 11 asks for are included.' : '') : null;

  function update() {
    coreVal.textContent = coresText(st.cores);
    coreHint.textContent = p && st.cores < (p.min_cores || 1)
      ? `${p.label} needs at least ${coresText(p.min_cores)}. It may not install or may run very slowly.`
      : st.cores >= (host.cores || maxCores)
        ? 'Uses every core. The NAS shares them, so it keeps working, but both slow down when busy.'
        : 'More cores make it faster when it is busy.';
    coreHint.classList.toggle('warn', !!(p && st.cores < (p.min_cores || 1)));

    memVal.textContent = memText(st.memory);
    const low = p && p.min_memory_mib && st.memory < p.min_memory_mib;
    memHint.textContent = low ? `${p.label} needs at least ${memText(p.min_memory_mib)}. It may not install or may run very slowly.`
      : 'Memory is set aside while the virtual machine runs.';
    memHint.classList.toggle('warn', !!low);

    // The stacked bar: other VMs and apps, this VM, what is left for the NAS.
    if (use && use.known) {
      const total = use.total_mib;
      const others = Math.min(othersMiB(use), total);
      const mine = Math.min(st.memory, Math.max(0, total - others));
      const seg = (cls, mib) => { const sp = h('span.' + cls); sp.style.width = `${(mib / total) * 100}%`; return sp; };
      const bar = h('div.vm-mem-bar', { 'aria-hidden': 'true' },
        seg('vm-mem-mine', mine), others > 0 ? seg('vm-mem-others', others) : null, h('span.vm-mem-left'));
      const left = leftForNAS(use, st.memory);
      bar.classList.toggle('tight', left < use.floor_mib);
      context.replaceChildren(
        h('p.vm-mem-text', contextLine(host, use, st.memory)),
        bar,
        h('ul.vm-mem-legend',
          h('li.mine', 'This virtual machine'),
          others > 0 ? h('li.others', 'Other virtual machines and apps') : null,
          h('li.left', 'Left for the NAS')));
    } else {
      context.replaceChildren(h('p.vm-mem-text', contextLine(host, use, st.memory)));
    }

    const warn = [];
    const left = leftForNAS(use, st.memory);
    if (left !== null && left < use.floor_mib) {
      warn.push(notice('warn', left > 0
        ? `That leaves only ${memText(left)} for the NAS. TrueNAS needs about ${memText(use.floor_mib)} for itself and its file cache, or files and apps get slow. It still works, but pick less memory if you can.`
        : `That is more memory than the NAS has free with everything else running. The virtual machine may not start while the others are on. Pick less memory if you can.`));
    }
    warnings.replaceChildren(...warn);
    onChange();
  }

  if (disk) renderDisk();
  el.append(...[
    needs,
    row('Processor cores', cores, coreVal, coreHint),
    row('Memory', memory, memVal, memHint),
    context,
    warnings,
    disk ? diskBox : null,
  ].filter(Boolean));
  update();

  return {
    el,
    problem() {
      if (!(st.cores >= 1 && st.cores <= maxCores)) return `Pick between 1 and ${maxCores} processor cores.`;
      if (!(st.memory >= 256)) return 'Give it at least 256 MB of memory.';
      if (st.memory > hardMax(use)) return `Give it at most ${memText(hardMax(use))} of memory. The NAS needs some for itself.`;
      if (disk) {
        const pl = pool();
        if (!pl) return 'Pick the drive for the disk.';
        if (st.disk * GIB > pl.free) return `${pl.name} has only ${bytes(pl.free)} free. Pick a smaller disk or another drive.`;
        if (st.disk < minDisk) return `${p ? p.label : 'It'} needs a disk of at least ${minDisk} GB.`;
      }
      return '';
    },
  };
}
