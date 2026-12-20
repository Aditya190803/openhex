// Help: short built-in guides. Not in the sidebar; reached from the person
// menu, search, and the Help links in page headers.
//   /help          every guide
//   /help/<topic>  one guide
import { h, mount, link, pageHead, empty, icon } from '../ui.js';
import { ARTICLES, article } from '../shell/help-content.js';
import { startTour } from '../shell/tour.js';
import { showWhatsNew } from '../shell/whatsnew.js';

function renderIndex(el) {
  const filter = h('input', { type: 'search', placeholder: 'Filter guides', 'aria-label': 'Filter guides', autocomplete: 'off' });
  const grid = h('div.shell-help-grid');
  const none = h('p.muted.shell-help-none', { hidden: true }, 'No guide matches that. Try fewer words, or search everything with Ctrl K.');
  const cards = ARTICLES.map((a) => {
    const c = link(`/help/${a.id}`, h('span.tone-tile', icon(a.icon)), h('span.shell-help-card-text', h('strong', a.title), h('span.muted', a.summary)), icon('chevron-right'));
    c.className = 'card shell-help-card';
    c.dataset.words = `${a.title} ${a.summary} ${a.keywords}`.toLowerCase();
    return c;
  });
  grid.append(...cards);
  filter.addEventListener('input', () => {
    const words = filter.value.toLowerCase().split(/\s+/).filter(Boolean);
    let shown = 0;
    for (const c of cards) { c.hidden = !words.every((w) => c.dataset.words.includes(w)); if (!c.hidden) shown++; }
    none.hidden = shown > 0;
  });
  mount(el,
    pageHead({ title: 'Help', icon: 'life-buoy', text: 'Short guides to looking after your NAS with OpenHex.' }),
    h('div.shell-help-tools', filter),
    grid, none,
    h('div.card.shell-help-more',
      h('div.card-head', h('div.card-title', h('span.tone-tile', icon('rocket')), h('h2', 'Getting around'))),
      h('ul.shell-help-tips',
        h('li', h('kbd', 'Ctrl K'), ' or ', h('kbd', '⌘ K'), ' opens search from anywhere. ', h('kbd', '/'), ' does too when you are not typing.'),
        h('li', 'Long tasks show in the Tasks panel at the bottom right; you can keep working while they run.'),
        h('li', 'Pages like Home and Storage refresh by themselves while they are open.')),
      h('div.actions',
        h('button', { type: 'button', onclick: () => startTour() }, icon('play'), 'Take the tour'),
        h('button', { type: 'button', onclick: () => showWhatsNew() }, icon('sparkles'), 'What’s new'))));
}

function renderArticle(el, a) {
  const section = (s) => h('section.shell-help-sec',
    h('h2', s.h),
    (s.p || []).map((t) => h('p', t)),
    s.steps ? h('ol.shell-help-steps', s.steps.map((t) => h('li', t))) : null,
    s.tips ? h('ul.shell-help-list', s.tips.map((t) => h('li', icon('check'), h('span', t)))) : null);
  const others = ARTICLES.filter((x) => x.id !== a.id).slice(0, 8);
  mount(el,
    pageHead({ title: a.title, icon: a.icon, text: a.summary, back: { href: '/help', label: 'All guides' },
      actions: (a.links || []).slice(0, 1).map((l) => { const b = link(l.href, h('span', l.label), icon('arrow-right')); b.className = 'button primary'; return b; }) }),
    h('div.shell-help-layout',
      h('article.card.shell-help-article', a.sections.map(section),
        (a.links || []).length ? h('div.shell-help-links', a.links.map((l) => { const b = link(l.href, h('span', l.label), icon('arrow-right')); b.className = 'button small'; return b; })) : null),
      h('aside.card.shell-help-side', { 'aria-label': 'Other guides' },
        h('h2', 'Other guides'),
        h('ul', others.map((x) => h('li', link(`/help/${x.id}`, icon(x.icon), h('span', x.title))))))));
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
    mount(el, pageHead({ title: 'Not found', back: { href: '/help', label: 'All guides' } }),
      empty({ icon: 'book-open', title: 'There is no guide by that name' }, 'Pick one from the list of guides.', (() => { const b = link('/help', h('span.button', icon('arrow-left'), 'All guides')); return b; })()));
  },
};
