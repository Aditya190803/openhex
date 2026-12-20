// Changing an installed app (see internal/features/apps/edit.go): the
// install sheet again, filled in with its current settings. The key
// choices come first (processor and memory, the graphics card, its
// address); every other setting is under "All settings". Also: the shared
// folders it can see, and the graphics card driver.
import { h, mount, get, put, post, followJob, toast, notice, icon, iconButton, field, modal, confirmDialog, action } from '../../ui.js';
import { enc, avatar, fixPortal } from './common.js';
import { fieldInput, readValues, applyShowIf, defaultsOf, sentence } from './form.js';
import { limitControls, limitsText } from './limits.js';

const limitPaths = new Set(['resources.limits.cpus', 'resources.limits.memory']);
let seq = 0;

// openSettings(app, done, { focus }): the change settings sheet. focus
// 'port' opens All settings at the app's web port.
export async function openSettings(app, done, { focus = '' } = {}) {
  const id = `apps-edit-${++seq}`;
  const dlg = h('dialog.modal.apps-sheet.apps-edit-sheet', { 'aria-labelledby': id });
  const close = () => { if (dlg.open) dlg.close(); dlg.remove(); };
  dlg.addEventListener('close', () => dlg.remove());
  const titleEl = h('h2', { id }, 'Change settings');
  const subEl = h('p', `${app.title} restarts with the new settings. Its files stay as they are.`);
  mount(dlg, h('div.apps-sheet-head', h('span.apps-sheet-logo', avatar(app.catalog_app || app.name, app.title, 'lg')),
    h('div.apps-sheet-title', titleEl, subEl), iconButton('x', 'Close', close)),
  h('div.apps-sheet-body', h('div.loading', h('span.spinner'), 'Loading…')));
  document.body.append(dlg);
  dlg.tabIndex = -1;
  dlg.showModal();
  dlg.focus(); // start at the sheet, not on its Close button
  let data;
  try {
    data = await get(`/api/apps/installed/${enc(app.name)}/settings`);
  } catch (err) {
    mount(dlg.querySelector('.apps-sheet-body'), notice('bad', err.message));
    return;
  }
  sheet(dlg, data, app, close, done, focus);
}

function sheet(dlg, data, app, close, done, focus) {
  const f = data.form;
  const defaults = defaultsOf(f);
  const used = new Set(data.used_ports || []);
  const body = dlg.querySelector('.apps-sheet-body');
  const foot = h('div.actions.apps-sheet-foot');
  const form = h('form.apps-sheet-form', { novalidate: true }, body, foot);
  dlg.append(form);

  // ---- the key choices ----
  const rows = [];
  const choice = (ic, title, sub, ctl, extra) => {
    const subEl = h('span.apps-choice-sub', sub || '');
    const li = h('li.apps-choice', icon(ic), h('div.apps-choice-text', title, subEl), ctl ? h('div.apps-choice-ctl', ctl) : null, extra || null);
    li._sub = subEl;
    rows.push(li);
    return li;
  };

  let limits = null;
  if (data.resources) {
    limits = limitControls(data.resources, { paths: true });
    const panel = h('div.apps-choice-more', { hidden: true }, limits.node);
    const edit = h('button.ghost.sm', { type: 'button', 'aria-label': 'Edit processor and memory', 'aria-expanded': 'false', onclick: () => {
      panel.hidden = false;
      edit.hidden = true;
      edit.setAttribute('aria-expanded', 'true');
      limits.cores.focus();
    } }, 'Edit');
    const row = choice('cpu', h('span.apps-choice-title', 'Processor and memory'), limitsText(data.resources.cpus, data.resources.memory), edit, panel);
    limits.onChange((r) => { row._sub.textContent = limitsText(r.cpus, r.memory); });
  }

  let gpuBox = null;
  const gpu = data.gpu;
  if (gpu) {
    const gid = `apps-gpu-${seq}`;
    gpuBox = h('input', { id: gid, type: 'checkbox', checked: gpu.on, 'aria-describedby': `${gid}-sub` });
    const usable = gpu.text && gpu.cards && gpu.cards.length;
    gpuBox.disabled = !usable && !gpu.on;
    const row = choice('microchip', h('label.apps-choice-title', { for: gid }, 'Use the graphics card'), '', gpuBox);
    row._sub.id = `${gid}-sub`;
    row._sub.textContent = usable ? `${gpu.text}. It converts video and runs AI much faster than the processor.`
      : gpu.nvidia ? 'This NAS has an NVIDIA card. Apps can use it once its driver is on.'
        : 'TrueNAS does not offer a graphics card to apps right now.';
    if (gpu.nvidia && !gpu.driver_on) {
      row.append(h('div.apps-choice-more.apps-choice-note',
        h('span', usable ? 'This NAS also has an NVIDIA card. Apps can use it once its driver is on.' : ''),
        h('button.ghost.sm', { type: 'button', onclick: action(async () => { if (await turnOnNvidia()) { close(); done(); } }) }, 'Turn on the driver')));
    }
  }

  const portField = f.advanced.flatMap((g) => g.fields).find((x) => x.path === 'network.web_port.port_number')
    || f.advanced.flatMap((g) => g.fields).find((x) => /port_number$/.test(x.path));
  const addr = (app.portals || [])[0];
  if (portField) {
    const change = h('button.ghost.sm', { type: 'button', onclick: () => openAll(portField.path) }, 'Change');
    choice('globe', addr ? h('span.apps-choice-title', ['Opens at ', h('span.apps-mono', shortURL(addr.url))])
      : h('span.apps-choice-title', ['Web port ', h('span.apps-mono', String(portField.default ?? ''))]),
    'Its port can be changed under All settings.', change);
  }
  const planList = rows.length ? h('ul.apps-plan', rows) : null;

  // ---- the app's own questions (a key, an admin account) ----
  const mains = f.main.filter((x) => !limitPaths.has(x.path)).map((x) => fieldInput({ ...x, label: sentence(x.label) }));
  const mainBox = mains.length ? h('fieldset.apps-plain.apps-sheet-sec.apps-sheet-ask',
    h('legend', 'App settings'), mains) : null;

  // ---- every other setting ----
  const groups = f.advanced.map((g) => ({ ...g, fields: g.fields.filter((x) => !(limits && limitPaths.has(x.path))) })).filter((g) => g.fields.length);
  const all = groups.length ? h('details.apps-all',
    h('summary', 'All settings'),
    h('p.apps-sheet-hint', 'Everything TrueNAS lets you change for this app. Leave what you do not know as it is.'),
    groups.map((g) => h('fieldset.apps-plain.apps-adv-group', h('legend', g.title),
      h('div.apps-fields', g.fields.map((x) => fieldInput({ ...x, label: sentence(x.label) })))))) : null;
  function openAll(path) {
    if (!all) return;
    all.open = true;
    const input = all.querySelector(`[data-path="${path}"]`);
    if (input) { input.scrollIntoView?.({ block: 'center' }); input.focus(); }
  }

  const status = h('div.apps-sheet-status', { role: 'status' });
  const saveBtn = h('button.primary', { type: 'submit' }, 'Save');
  const cancel = h('button', { type: 'button', onclick: close }, 'Cancel');
  mount(body,
    planList,
    mainBox,
    all,
    status);
  mount(foot, h('span.grow'), cancel, saveBtn);
  // A form that only reads: TrueNAS has nothing to change.
  if (!planList && !mainBox && !all) mount(body, notice('info', 'This app has no settings OpenHex can change.'));

  // Ports another app uses: say so as it is typed.
  for (const input of form.querySelectorAll('input[data-path$="port_number"]')) {
    const warn = h('small.apps-port-warn', { role: 'status' });
    input.after(warn);
    const check = () => {
      const n = Number(input.value);
      if (input.value && used.has(n)) {
        let free = n + 1;
        while (used.has(free)) free++;
        warn.textContent = `Another app uses port ${n}. Try ${free}.`;
      } else warn.textContent = '';
    };
    input.addEventListener('input', check);
    check();
  }

  form.addEventListener('input', () => applyShowIf(form, defaults));
  form.addEventListener('change', () => applyShowIf(form, defaults));
  applyShowIf(form, defaults);
  if (focus === 'port' && portField) queueMicrotask(() => openAll(portField.path));

  form.addEventListener('submit', async (e) => {
    e.preventDefault();
    for (const input of form.querySelectorAll('input, select, textarea')) {
      if (!input.disabled && !input.closest('[hidden]') && !input.checkValidity()) {
        if (all && all.contains(input)) all.open = true;
        input.reportValidity();
        input.focus();
        return;
      }
    }
    const values = readValues(form);
    for (const w of form.querySelectorAll('[data-show-if][hidden] [data-path]')) delete values[w.dataset.path];
    const body = { values };
    if (gpuBox && gpuBox.checked !== !!gpu.on) body.gpu = gpuBox.checked;
    saveBtn.disabled = true;
    cancel.disabled = true;
    mount(status);
    try {
      const reply = await put(`/api/apps/installed/${enc(app.name)}/settings`, body);
      if (reply.unchanged) {
        toast('Nothing changed.');
        close();
        return;
      }
      close();
      await followJob(reply, `Saving settings for ${app.title}…`);
      toast(`${app.title} restarts with the new settings.`);
      done();
    } catch (err) {
      if (!dlg.isConnected) { toast(err.message, 'error'); done(); return; }
      mount(status, notice('bad', [h('strong', 'Nothing was changed. '), err.message]));
      status.scrollIntoView?.({ block: 'nearest' });
    } finally {
      saveBtn.disabled = false;
      cancel.disabled = false;
    }
  });
}

function shortURL(url) {
  const u = fixPortal(url);
  try { const x = new URL(u); return x.host + (x.pathname !== '/' ? x.pathname : ''); } catch { return u; }
}

// turnOnNvidia(): asks, then turns on TrueNAS's NVIDIA driver. Resolves
// true when it is on.
export async function turnOnNvidia() {
  const ok = await confirmDialog({
    title: 'Turn on the NVIDIA driver?',
    text: 'TrueNAS loads its NVIDIA driver and restarts the apps service, so running apps stop for a minute and start again. Your apps and their settings stay as they are.',
    confirm: 'Turn on',
  });
  if (!ok) return false;
  const reply = await post('/api/apps/gpus/nvidia', { on: true });
  if (reply && reply.job) await followJob(reply, 'Turning on the NVIDIA driver…');
  toast('The NVIDIA driver is on. Apps can use the NVIDIA card now.');
  return true;
}

// ---- shared folders an installed app can see ----

// The folders the app sees now, as the folders route takes them.
function extrasOf(folders) {
  return folders.filter((x) => x.extra && x.path).map((x) => ({ path: x.path, mount_path: x.mount_path, read_only: !!x.read_only }));
}

async function saveFolders(app, list, title) {
  const reply = await put(`/api/apps/installed/${enc(app.name)}/folders`, { folders: list });
  if (reply.unchanged) return false;
  await followJob(reply, title);
  return true;
}

// addFolder(app, data, done): pick one of the person's shared folders for
// the app to see, read only or not.
export function addFolder(app, data, done) {
  const have = new Set(extrasOf(data.folders).map((x) => x.path));
  const free = (data.shared_folders || []).filter((x) => !have.has(x.path));
  if (!free.length) {
    toast(`${app.title} can already see all your shared folders.`);
    return;
  }
  const leafOf = (p) => (free.find((x) => x.path === p) || {}).leaf || p.split('/').pop();
  const pick = h('select', { name: 'folder' }, free.map((x) => h('option', { value: x.path }, x.name)));
  const mp = h('input', { type: 'text', name: 'mount_path', value: `/media/${free[0].leaf}`, spellcheck: 'false', autocomplete: 'off' });
  let typed = false;
  mp.addEventListener('input', () => { typed = true; });
  pick.addEventListener('change', () => { if (!typed) mp.value = `/media/${leafOf(pick.value)}`; });
  const ro = h('input', { type: 'checkbox', name: 'read_only', checked: data.read_only_default !== false });
  modal({
    title: `Give ${app.title} a shared folder`,
    body: [
      h('p.apps-dialog-text', `${app.title} restarts and can then use the files in it, like your movies or photos.`),
      field('Shared folder', pick),
      field('Shows up inside the app as', mp, 'Where to find it when you add a library in the app.'),
      h('label.check', ro, h('span', h('strong', 'Read only'), h('small.muted.apps-help', 'The app can look but not change or delete anything.'))),
    ],
    actions: [{ label: 'Add folder', primary: true, onclick: async () => {
      const list = [...extrasOf(data.folders), { path: pick.value, mount_path: mp.value.trim(), read_only: ro.checked }];
      await saveFolders(app, list, `Giving ${app.title} ${leafOf(pick.value)}…`);
      toast(`${app.title} can now use ${leafOf(pick.value)}.`);
      done();
      return true;
    } }],
  });
}

// removeFolder(app, data, folder, done): stop sharing one folder with the app.
export async function removeFolder(app, data, folder, done) {
  const name = folder.path.split('/').pop();
  const ok = await confirmDialog({
    title: `Stop sharing ${name} with ${app.title}?`,
    text: `${app.title} restarts and no longer sees ${name}. The folder and its files stay as they are.`,
    confirm: 'Stop sharing',
  });
  if (!ok) return;
  const list = extrasOf(data.folders).filter((x) => !(x.path === folder.path && x.mount_path === folder.mount_path));
  await saveFolders(app, list, `Taking ${name} away from ${app.title}…`);
  toast(`${app.title} no longer sees ${name}.`);
  done();
}
