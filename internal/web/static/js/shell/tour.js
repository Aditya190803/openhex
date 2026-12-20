// First-run tour: four short steps pointing at the main sections. Remembered
// with the pref "tour.done"; can be skipped, and taken again from Help.
import { h, prefs, go, icon } from '../ui.js';
import { RELEASE, showWhatsNew } from './whatsnew.js';

const STEPS = [
  { path: '/', title: 'Your NAS at a glance', text: 'Home shows what needs your attention, how busy the NAS is and how full your storage is.' },
  { path: '/storage', title: 'Disks and pools', text: 'Turn your disks into a pool, check their health, and add space when you need more.' },
  { path: '/shares', title: 'Folders for every device', text: 'Make shared folders and open them from Windows, a Mac or your phone, with access for the right people.' },
  { path: '/apps', title: 'Apps on your NAS', text: 'Install a media server, a photo library and more from the catalogue, and open them from here.' },
];

let open = null;

export function tourOpen() { return !!open; }

function target(path) {
  return [...document.querySelectorAll(`[data-nav="${path}"]`)].find((el) => el.offsetParent !== null) || null;
}

export function startTour() {
  if (open) return;
  let i = 0;
  const spot = h('div.shell-tour-spot');
  const count = h('span.shell-tour-count');
  const title = h('h2', { id: 'shell-tour-title' });
  const text = h('p.muted');
  const dots = h('div.shell-tour-dots', STEPS.map(() => h('span')));
  const back = h('button.small', { type: 'button' }, icon('arrow-left'), 'Back');
  const next = h('button.small.primary', { type: 'button' });
  const skip = h('button.small.ghost', { type: 'button' }, 'Skip tour');
  const card = h('div.shell-tour-card', { role: 'document' }, count, title, text,
    h('div.shell-tour-foot', dots, h('div.shell-tour-btns', skip, back, next)));
  const dlg = h('dialog.shell-tour', { 'aria-labelledby': 'shell-tour-title' }, spot, card);

  const place = () => {
    const t = target(STEPS[i].path);
    const vw = window.innerWidth; const vh = window.innerHeight;
    const cw = Math.min(340, vw - 24);
    card.style.width = `${cw}px`;
    if (!t) { spot.hidden = true; card.style.left = `${(vw - cw) / 2}px`; card.style.top = `${vh / 3}px`; card.style.bottom = ''; return; }
    spot.hidden = false;
    const r = t.getBoundingClientRect();
    const pad = 4;
    Object.assign(spot.style, { left: `${r.left - pad}px`, top: `${r.top - pad}px`, width: `${r.width + pad * 2}px`, height: `${r.height + pad * 2}px` });
    const phone = r.top > vh * 0.6; // the tab bar sits at the bottom
    if (phone) {
      const left = Math.max(12, Math.min(vw - cw - 12, r.left + r.width / 2 - cw / 2));
      Object.assign(card.style, { left: `${left}px`, top: '', bottom: `${vh - r.top + 14}px` });
    } else {
      const top = Math.max(12, Math.min(vh - card.offsetHeight - 12, r.top - 12));
      Object.assign(card.style, { left: `${Math.min(r.right + 16, vw - cw - 12)}px`, top: `${top}px`, bottom: '' });
    }
  };
  const show = () => {
    const s = STEPS[i];
    count.textContent = `Step ${i + 1} of ${STEPS.length}`;
    title.textContent = s.title;
    text.textContent = s.text;
    [...dots.children].forEach((d, n) => d.classList.toggle('on', n === i));
    back.hidden = i === 0;
    next.replaceChildren(...(i === STEPS.length - 1 ? [icon('check'), 'Done'] : ['Next', icon('arrow-right')]));
    if (location.pathname !== s.path) go(s.path);
    requestAnimationFrame(place);
    next.focus();
  };
  const finish = () => {
    window.removeEventListener('resize', place);
    dlg.close();
    dlg.remove();
    open = null;
    prefs.set('tour.done', true);
    if (prefs.get('whatsnew.seen') !== RELEASE) prefs.set('whatsnew.seen', RELEASE);
  };
  next.addEventListener('click', () => { if (i === STEPS.length - 1) finish(); else { i++; show(); } });
  back.addEventListener('click', () => { if (i > 0) { i--; show(); } });
  skip.addEventListener('click', finish);
  dlg.addEventListener('cancel', (e) => { e.preventDefault(); finish(); });
  dlg.addEventListener('keydown', (e) => {
    if (e.key === 'ArrowRight' && i < STEPS.length - 1) { i++; show(); }
    if (e.key === 'ArrowLeft' && i > 0) { i--; show(); }
  });
  window.addEventListener('resize', place);
  document.body.append(dlg);
  dlg.showModal();
  open = dlg;
  show();
}

// After sign-in: the tour the first time, then "What's new" once per release.
// Automated browsers (tests, screenshots) get neither.
export function onboard() {
  if (navigator.webdriver) return;
  if (!prefs.get('tour.done', false)) { setTimeout(startTour, 600); return; }
  if (prefs.get('whatsnew.seen') !== RELEASE) setTimeout(showWhatsNew, 600);
}
