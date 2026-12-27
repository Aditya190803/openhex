// "What's new" in this release. Shown once per release (pref "whatsnew.seen")
// and from the person menu.
import { h, modal, prefs } from '../ui.js';

export const RELEASE = '0.3';

export const CHANGES = [
  { title: 'A new look', text: 'Your apps come first, storage and folders sit right under them, and it all comes in light and dark.' },
  { title: 'Take the suggestion', text: 'Setting up storage and installing apps now start from a good choice OpenHex already made for you.' },
  { title: 'Search everything', text: 'Press Ctrl K (⌘K on a Mac) to go to any page, setting, pool, disk, folder, person, app or virtual machine.' },
  { title: 'Tasks run in the background', text: 'Long jobs show their progress in a small Tasks panel, so you can keep working while they finish.' },
  { title: 'Pages stay up to date', text: 'Home, Storage, Apps and the other main pages refresh by themselves while you look at them.' },
  { title: 'Undo from the notice', text: 'Some changes offer an Undo button in the notice that confirms them.' },
  { title: 'On your phone', text: 'A tab bar on small screens, and you can add OpenHex to your home screen like an app.' },
  { title: 'Preferences follow you', text: 'Theme and layout choices are kept on the NAS, so they are the same in every browser you sign in from.' },
  { title: 'Built-in help', text: 'Short guides on storage, sharing, backups and more, linked from the pages they explain.' },
];

export function showWhatsNew() {
  const body = h('ul.shell-wn', CHANGES.map((c) => h('li', h('h3', c.title), h('p', c.text))));
  const d = modal({ title: `What’s new in OpenHex ${RELEASE}`, body, actions: [{ label: 'Close', cancel: true }], closable: true });
  d.el.classList.add('shell-wn-dialog');
  prefs.set('whatsnew.seen', RELEASE);
  return d;
}
