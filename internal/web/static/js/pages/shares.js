// Shared folders pages. Owned by the shares feature.
//   /shares                    every shared folder, how to connect, advanced settings
//   /shares/<name>[/<sub>...]  one shared folder: details and its files
import { renderList } from './shares/list.js';
import { renderFolder } from './shares/folder.js';

export default {
  path: '/shares',
  title: 'Shared folders',
  icon: 'folder-open',
  nav: true,
  async render(el, ctx) {
    const [name, ...rest] = ctx.parts || [];
    if (!name) return renderList(el, ctx);
    return renderFolder(el, ctx, name, rest);
  },
};
