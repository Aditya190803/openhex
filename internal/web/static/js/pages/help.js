// Help: short built-in guides. Not in the sidebar; reached from the person
// menu, search, and the Help links in page headers.
//   /help          every guide
//   /help/<topic>  one guide
import { h, mount, link, pageHead, empty, icon } from '../ui.js';
import { ARTICLES, article } from '../shell/help-content.js';
import { startTour } from '../shell/tour.js';
import { showWhatsNew } from '../shell/whatsnew.js';
import { searchKeys } from '../shell/layout.js';

const button = (href, text, primary) => { const b = link(href, text); b.className = 'button' + (primary ? ' primary' : ''); return b; };

function renderIndex(el) {
  const filter = h('input#shell-help-filter', { type: 'search', placeholder: 'Filter guides', autocomplete: 'off' });
  const none = h('p.muted.shell-help-none', { hidden: true }, `No guide matches that. Try fewer words, or search everything with ${searchKeys}.`);
  const rows = ARTICLES.map((a) => {
    const li = h('li', link(`/help/${a.id}`,
      h('span.shell-help-row-text', h('span.shell-help-row-title', a.title), h('span.shell-help-row-sub', a.summary)),
      icon('chevron-right')));
    li.dataset.words = `${a.title} ${a.summary} ${a.keywords}`.toLowerCase();
    return li;
  });
  const list = h('ul.shell-help-rows', rows);
  filter.addEventListener('input', () => {
    const words = filter.value.toLowerCase().split(/\s+/).filter(Boolean);
    let shown = 0;
    for (const r of rows) { r.hidden = !words.every((w) => r.dataset.words.includes(w)); if (!r.hidden) shown++; }
    list.hidden = shown === 0;
    none.hidden = shown > 0;
  });
  mount(el,
    pageHead({ title: 'Help', text: `${ARTICLES.length} short guides to looking after your NAS with OpenHex.` }),
    h('section.shell-help-sec', { 'aria-labelledby': 'shell-help-guides' },
      h('div.shell-help-bar', h('h2#shell-help-guides', 'Guides'),
        h('label.shell-help-filter', h('span.sr-only', 'Filter guides'), icon('search'), filter)),
      h('div.card.shell-help-panel', list, none)),
    h('section.shell-help-sec', { 'aria-labelledby': 'shell-help-around' },
      h('h2#shell-help-around', 'Getting around'),
      h('ul.shell-help-tips',
        h('li', h('kbd', 'Ctrl K'), ' (', h('kbd', '⌘K'), ' on a Mac) opens search from anywhere. So does ', h('kbd', '/'), ' when you are not typing.'),
        h('li', 'Long tasks show in the Tasks panel at the bottom right, and you can keep working while they run.'),
        h('li', 'Home, Storage and the other main pages refresh by themselves while they are open.')),
      h('div.actions',
        h('button', { type: 'button', onclick: () => startTour() }, 'Take the tour'),
        h('button', { type: 'button', onclick: () => showWhatsNew() }, 'What’s new'))));
}

function renderArticle(el, a) {
  const links = a.links || [];
  const section = (s) => h('section',
    h('h2', s.h),
    (s.p || []).map((t) => h('p', t)),
    s.steps ? h('ol', s.steps.map((t) => h('li', t))) : null,
    s.tips ? h('ul', s.tips.map((t) => h('li', t))) : null);
  const others = ARTICLES.filter((x) => x.id !== a.id);
  mount(el,
    pageHead({ title: a.title, text: a.summary, back: { href: '/help', label: 'Help' },
      actions: [...links.slice(1, 2).map((l) => button(l.href, l.label)), ...links.slice(0, 1).map((l) => button(l.href, l.label, true))] }),
    h('article.shell-article', a.sections.map(section)),
    h('nav.shell-help-others', { 'aria-labelledby': 'shell-help-others' },
      h('h2#shell-help-others', 'Other guides'),
      h('ul', others.map((x) => h('li', link(`/help/${x.id}`, x.title))))));
}

export default {
  path: '/help',
  title: 'Help',
  icon: 'circle-question-mark',
  nav: false,
  async render(el, ctx) {
    const [topic] = ctx.parts || [];
    if (!topic) return renderIndex(el);
    const a = article(topic);
    if (a) return renderArticle(el, a);
    mount(el, pageHead({ title: 'Not found', back: { href: '/help', label: 'Help' } }),
      empty({ title: 'There is no guide by that name' }, 'Pick one from the list of guides.', button('/help', 'All guides')));
  },
};
