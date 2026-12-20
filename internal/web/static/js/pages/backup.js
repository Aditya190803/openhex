// Backups pages. Owned by the backup feature.
//   /backup                undo points and backups at a glance
//   /backup/undo           undo point schedules per folder
//   /backup/undo/<folder>  one folder's undo points
//   /backup/buddy          back up to a friend's box every night
//   /backup/local          copy to another pool
//   /backup/restore        get files back from a buddy
//   /backup/host           be someone's buddy
//   /backup/import         bring files over from elsewhere
import { h, mount, empty, link } from '../ui.js';
import { renderOverview } from './backup/overview.js';
import { renderUndoList, renderUndoFolder } from './backup/undo.js';
import { renderBuddy, renderLocal, renderRestore } from './backup/plans.js';
import { renderHost } from './backup/host.js';
import { renderImport } from './backup/import.js';

const sections = { buddy: renderBuddy, local: renderLocal, restore: renderRestore, host: renderHost, import: renderImport };

export default {
  path: '/backup',
  title: 'Backups',
  icon: 'history',
  nav: true,
  async render(el, ctx) {
    const [section, ...rest] = ctx.parts || [];
    if (!section) return renderOverview(el, ctx);
    if (section === 'undo' && !rest.length) return renderUndoList(el, ctx);
    if (section === 'undo') return renderUndoFolder(el, ctx, rest.map((p) => decodeIfNeeded(p)).join('/'));
    if (sections[section] && !rest.length) return sections[section](el, ctx);
    mount(el, h('h1', 'Not found'), empty('There is nothing here', null, link('/backup', h('span.button', 'Back to Backups'))));
  },
};

// The app decodes path parts already; this keeps a stray %xx working too.
function decodeIfNeeded(p) {
  try { return /%[0-9a-f]{2}/i.test(p) ? decodeURIComponent(p) : p; } catch { return p; }
}
