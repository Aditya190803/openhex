// Every page OpenHex knows about, in sidebar order. Each page module exports
// { path, title, icon, nav, live, render(el, ctx) }. ctx.parts holds the rest of
// the path after page.path, e.g. /storage/disks/sda -> ['disks', 'sda'].
// Pages with live: true are re-rendered quietly while they are open (after a
// change, when the window gets focus and every 20 seconds).
import home from './home.js';
import setup from './setup.js';
import storage from './storage.js';
import shares from './shares.js';
import people from './people.js';
import apps from './apps.js';
import backup from './backup.js';
import vms from './vms.js';
import system from './system.js';
import activity from './activity.js';
import help from './help.js';

// live may also be a function of ctx.parts, to leave pages that hold
// half-done work (wizards, forms) alone. A module's own setting wins.
const live = new Map([
  [home, true],
  [storage, true],
  [shares, true],
  [apps, (parts) => !parts.length || parts[0] === 'installed'],
  [vms, (parts) => parts[0] !== 'new'],
  [backup, (parts) => !parts.length || ['undo', 'buddy', 'local', 'restore'].includes(parts[0])],
]);
for (const [p, v] of live) if (p.live === undefined) p.live = v;

export default [home, storage, shares, people, apps, backup, vms, system, setup, activity, help];
