// Theme: follows the device unless the person picks light or dark. The choice
// is a pref ("theme"), so it follows the person to any browser.
import { prefs } from '../ui.js';

export const THEMES = [
  { id: 'system', label: 'System', icon: 'laptop', long: 'Same as your device' },
  { id: 'light', label: 'Light', icon: 'sun', long: 'Light' },
  { id: 'dark', label: 'Dark', icon: 'moon', long: 'Dark' },
];

// Bar colour phones use for the status bar, matching --panel (the top bar).
const BAR = { light: '#ffffff', dark: '#17181b' };

export function currentTheme() {
  const t = prefs.get('theme', 'system');
  return THEMES.some((x) => x.id === t) ? t : 'system';
}

export function applyTheme(t = currentTheme()) {
  const root = document.documentElement;
  if (t === 'light' || t === 'dark') root.dataset.theme = t; else delete root.dataset.theme;
  for (const m of document.querySelectorAll('meta[name="theme-color"]')) {
    const scheme = (m.getAttribute('media') || '').includes('dark') ? 'dark' : 'light';
    m.setAttribute('content', BAR[t === 'system' ? scheme : t]);
  }
}

export async function setTheme(t) {
  applyTheme(t);
  await prefs.set('theme', t);
}

window.addEventListener('openhex:prefs', (e) => { if (e.detail && e.detail.key === 'theme') applyTheme(); });
