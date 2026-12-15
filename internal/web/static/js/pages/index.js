// Every page OpenHex knows about, in sidebar order. Each page module exports
// { path, title, icon, nav, render(el, ctx) }. ctx.parts holds the rest of the
// path after page.path, e.g. /storage/disks/sda -> ['disks', 'sda'].
import home from './home.js';
import setup from './setup.js';
import storage from './storage.js';
import shares from './shares.js';
import people from './people.js';
import apps from './apps.js';
import backup from './backup.js';
import vms from './vms.js';
import system from './system.js';

export default [home, storage, shares, people, apps, backup, vms, system, setup];
