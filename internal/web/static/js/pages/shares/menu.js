// A small context menu: opens at the pointer (right-click) or under a button
// (the ⋯ button on touch), moves with the arrow keys, closes on Escape, a
// click elsewhere, scrolling or resizing, and gives focus back.
import { h, icon } from '../../ui.js';

let current = null;

export function closeMenu() {
  if (!current) return;
  const { el, restore, off } = current;
  current = null;
  off();
  el.remove();
  if (restore && restore.isConnected) restore.focus({ preventScroll: true });
}

// items: [{label, icon, run, hint}] or '-' for a line; heading: {title, sub};
// note: a node shown muted at the bottom. at: {x, y} or anchor: element.
export function openMenu({ items, heading, note, at, anchor, restore, label = 'Actions' }) {
  closeMenu();
  const buttons = [];
  const list = items.filter(Boolean).map((it) => {
    if (it === '-') return h('div.menu-sep.sh-menu-sep', { role: 'separator' });
    const b = h('button.menu-item.sh-menu-item', { type: 'button', role: 'menuitem', tabindex: '-1',
      onclick: () => { closeMenu(); it.run(); } },
    icon(it.icon || 'file'), h('span.sh-menu-label', it.label), it.hint ? h('kbd.sh-menu-hint', it.hint) : null);
    buttons.push(b);
    return b;
  });
  const el = h('div.menu.sh-menu', { role: 'menu', 'aria-label': label },
    heading ? h('div.sh-menu-head', h('strong', { title: heading.title }, heading.title), heading.sub ? h('span', heading.sub) : null) : null,
    list,
    note ? h('div.sh-menu-note', note) : null);
  document.body.append(el);

  // Place it inside the window.
  const pad = 8;
  const w = el.offsetWidth;
  const ht = el.offsetHeight;
  let x;
  let y;
  if (anchor) {
    const r = anchor.getBoundingClientRect();
    x = r.right - w;
    y = r.bottom + 4;
    if (y + ht > window.innerHeight - pad) y = r.top - ht - 4;
  } else {
    x = at.x;
    y = at.y;
    if (x + w > window.innerWidth - pad) x = at.x - w;
    if (y + ht > window.innerHeight - pad) y = at.y - ht;
  }
  el.style.left = `${Math.max(pad, Math.min(x, window.innerWidth - w - pad))}px`;
  el.style.top = `${Math.max(pad, Math.min(y, window.innerHeight - ht - pad))}px`;

  let i = 0;
  const focus = (n) => { i = (n + buttons.length) % buttons.length; buttons[i].focus({ preventScroll: true }); };
  el.addEventListener('keydown', (e) => {
    if (e.key === 'ArrowDown') { e.preventDefault(); focus(i + 1); }
    else if (e.key === 'ArrowUp') { e.preventDefault(); focus(i - 1); }
    else if (e.key === 'Home') { e.preventDefault(); focus(0); }
    else if (e.key === 'End') { e.preventDefault(); focus(buttons.length - 1); }
    else if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); closeMenu(); }
    else if (e.key === 'Tab') { e.preventDefault(); closeMenu(); }
  });
  const outside = (e) => { if (!el.contains(e.target)) closeMenu(); };
  const away = () => closeMenu();
  const scrolled = (e) => { if (!el.contains(e.target)) closeMenu(); };
  setTimeout(() => {
    if (current && current.el === el) {
      document.addEventListener('pointerdown', outside, true);
      document.addEventListener('contextmenu', outside, true);
    }
  }, 0);
  window.addEventListener('resize', away);
  window.addEventListener('blur', away);
  document.addEventListener('scroll', scrolled, true);
  window.addEventListener('openhex:navigate', away);
  const off = () => {
    document.removeEventListener('pointerdown', outside, true);
    document.removeEventListener('contextmenu', outside, true);
    window.removeEventListener('resize', away);
    window.removeEventListener('blur', away);
    document.removeEventListener('scroll', scrolled, true);
    window.removeEventListener('openhex:navigate', away);
  };
  current = { el, restore: restore || document.activeElement, off };
  if (buttons.length) focus(0);
  return el;
}
