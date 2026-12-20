// "What's new" in this release. Shown once per release (pref "whatsnew.seen")
// and from the person menu.
import { h, modal, prefs, icon } from '../ui.js';

export const RELEASE = '0.2';

export const CHANGES = [
  { icon: 'search', title: 'Search everything', text: 'Press Ctrl K (⌘ K on a Mac) to jump to any page, setting, pool, disk, folder, person, app or virtual machine.' },
  { icon: 'refresh-cw', title: 'Tasks run in the background', text: 'Long jobs show their progress in a small Tasks panel, so you can keep working while they finish.' },
  { icon: 'activity', title: 'Pages stay up to date', text: 'Home, Storage, Apps and the other main pages refresh by themselves while you look at them.' },
  { icon: 'undo-2', title: 'Undo from the notice', text: 'Some changes offer an Undo button right in the notice that confirms them.' },
  { icon: 'smartphone', title: 'Made for your phone', text: 'A tab bar on small screens, and you can add OpenHex to your home screen like an app.' },
  { icon: 'sliders-horizontal', title: 'Your preferences follow you', text: 'Theme and layout choices are kept on the NAS, so they are the same in every browser you sign in from.' },
  { icon: 'book-open', title: 'Built-in help', text: 'Short guides on storage, sharing, backups and more, linked from the pages they explain.' },
];

export function showWhatsNew() {
  const body = [
    h('p.muted.shell-wn-lead', `Here is what changed in OpenHex ${RELEASE}.`),
    h('ul.shell-wn', CHANGES.map((c) => h('li', h('span.tone-tile', icon(c.icon)), h('div', h('strong', c.title), h('p.muted', c.text))))),
  ];
  const d = modal({ title: 'What’s new', body, actions: [{ label: 'Got it', primary: true, cancel: true }], closable: true });
  d.el.classList.add('shell-wn-dialog');
  prefs.set('whatsnew.seen', RELEASE);
  return d;
}
