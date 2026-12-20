// Processor and memory for an app: the two simple controls used by the
// install sheet, the full install form and an installed app's page. Values
// are what TrueNAS takes in resources.limits: whole cores and memory in MB.
import { h, field } from '../../ui.js';

let seq = 0;

// memText(4096) -> "4 GB", memText(512) -> "512 MB".
export function memText(mb) {
  if (mb >= 1024) return mb % 1024 === 0 ? `${mb / 1024} GB` : `${(mb / 1024).toFixed(1)} GB`;
  return `${mb} MB`;
}

// limitsText(2, 4096) -> "Up to 2 cores and 4 GB".
export function limitsText(cpus, mb) {
  return `Up to ${cpus} ${cpus === 1 ? 'core' : 'cores'} and ${memText(mb)}`;
}

// What the NAS has, in words: "Your NAS has 12 cores and 32 GB of memory."
export function nasText(r) {
  if (!r.nas_cores && !r.nas_memory) return '';
  const parts = [];
  if (r.nas_cores) parts.push(`${r.nas_cores} ${r.nas_cores === 1 ? 'core' : 'cores'}`);
  if (r.nas_memory) parts.push(`${memText(Math.floor(r.nas_memory / 1024) * 1024 || r.nas_memory)} of memory`);
  return `Your NAS has ${parts.join(' and ')}. These are upper limits: the app uses less when it is idle.`;
}

// Memory choices in MB: whole gigabytes up to what the NAS has, in coarser
// steps on big machines, plus the current value if it is not one of them.
function memChoices(maxMB, cur) {
  const maxGB = Math.max(1, Math.floor((maxMB || Math.max(cur, 16384)) / 1024));
  const gb = [];
  for (let g = 1; g <= maxGB; g++) {
    if (g <= 8 || (g <= 32 && g % 4 === 0) || (g <= 128 && g % 16 === 0) || g % 64 === 0 || g === maxGB) gb.push(g);
  }
  const out = gb.map((g) => g * 1024);
  if (cur && !out.includes(cur)) out.push(cur);
  return out.sort((a, b) => a - b);
}

// limitControls(r, { paths }): two selects (cores, memory) for r = { cpus,
// memory, nas_cores, nas_memory }. With paths, the selects carry the schema
// paths so the install form's readValues sends them, only when changed.
// Returns { node, read(), onChange(fn) }.
export function limitControls(r, { paths = false } = {}) {
  const id = ++seq;
  const maxCores = Math.max(r.nas_cores || 0, r.cpus || 1, r.nas_cores ? 0 : 16);
  const coreOpts = Array.from({ length: maxCores }, (_, i) => i + 1);
  const attrs = (path, def) => (paths ? { dataset: { path, kind: 'number', filled: '1', def: String(def) } } : {});
  const cores = h('select', { id: `apps-cores-${id}`, ...attrs('resources.limits.cpus', r.cpus) },
    coreOpts.map((n) => h('option', { value: String(n), selected: n === r.cpus }, `${n} ${n === 1 ? 'core' : 'cores'}`)));
  const mem = h('select', { id: `apps-mem-${id}`, ...attrs('resources.limits.memory', r.memory) },
    memChoices(r.nas_memory, r.memory).map((mb) => h('option', { value: String(mb), selected: mb === r.memory }, memText(mb))));
  const hint = nasText(r);
  const node = h('div.apps-limits',
    h('div.apps-limits-row', field('Processor', cores), field('Memory', mem)),
    hint ? h('p.apps-limits-hint', hint) : null);
  const read = () => ({ cpus: Number(cores.value), memory: Number(mem.value) });
  return {
    node, read, cores, mem,
    onChange(fn) { for (const s of [cores, mem]) s.addEventListener('change', () => fn(read())); },
  };
}
