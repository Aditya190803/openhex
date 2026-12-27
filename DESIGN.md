# OpenHex design system (v5: shelves)

OpenHex is for people who don't want to tweak. They want a NAS that works, with
good choices already made. So the interface has one job: show the few things
people use, big enough to press, and keep every other setting one step away.

The person who owns this project picked this direction ("Dark shelves") and asked
for it in light and dark. Its rules follow.

## What it should feel like

1. **Apps first.** People run a NAS for what is on it. Home and Apps open with a
   shelf of big app tiles; storage and folders come next; numbers come last.
2. **Take the suggestion.** Every choice arrives with a good answer already picked.
   Ask one thing at a time, large. What OpenHex decided by itself sits under a
   closed "What OpenHex picked for you", there to change and not to read.
3. **Things look like things.** A pool is a box, a disk is a drive, a folder is a
   folder (`js/shell/objects.js`). Their colour says how they are: orange in use,
   grey free, yellow needs a look, red broken or about to be erased.
4. **Trouble comes to you.** The strip on top of Home has one tile per problem with
   its button, then one that says how the rest is.
5. **Everyday words.** Short sentences, no slogans, no wordplay, no jargon where a
   plain word exists. RAIDZ1 is "if 1 disk fails, nothing is lost"; the technical
   name lives on the pool's own page.
6. **No outlines, no glow.** Tiles are filled shapes on a plain ground. No
   gradients, blur, coloured shadows, purple or emoji, and no pills.

## Type

- UI: **Instrument Sans** (variable, OFL, `fonts/instrument-sans*.woff2`).
- Paths, addresses, ports, logs: **Geist Mono** (`fonts/geist-mono.woff2`).
- Numbers use tabular figures.
- Scale (size/line-height/weight, letter-spacing):
  - Page title 28/36/600, -0.028em
  - Section heading 20/26/600, -0.018em
  - Card title 17/24/600
  - Body 15/22/400, secondary 14/20 in `--muted`, meta 13/18
  - A pool's name on its tile 28/34/600

## Colour tokens (`css/app.css`)

| token | light | dark | use |
|---|---|---|---|
| `--bg` | #eef0f3 | #0d0f12 | page, top bar |
| `--rail` | #ffffff | #14171b | the rail, phone tab bar, side panel in dark |
| `--panel` | #ffffff | #1a1e23 | tiles, cards, dialogs |
| `--hover` | #eceff3 | #282e36 | buttons on a tile, current place, row hover |
| `--text` / `--text-2` / `--muted` | #14171b / #444c57 / #5d6672 | #f3f4f5 / #c0c6ce / #a0a8b2 | words |
| `--accent` | #b24309 | #ff9a63 | links, the current icon: orange that can be read |
| `--fill` + `--fill-ink` | #ff7f3f + #230f04 | #ff8a4c + #1d0d03 | the one filled button, meters, ticks |
| `--ok` `--warn` `--bad` `--info` | with `-soft` and `-line` | same | status only |
| `--o1` `--o2` `--o3` `--o-*` | | | the drawn objects |
| `--track` | #e2e6eb | #343a43 | empty part of a meter or ring |

`--accent` is for words and marks, `--fill` for filled shapes: the bright orange
does not have enough contrast as text on white. Both themes follow the device
unless the person picks one.

Radius: 7 badges, 10 controls, 14 menus and choices, 16 tiles and cards, 20 dialogs.
Shadows only under menus, dialogs and toasts.

## Shell

- **Rail** (104px, wide screens): the mark, then places as a 23px icon over its
  name. The current one has a `--hover` tile and an orange icon. People and
  Settings sit at the bottom.
- **Top bar** (72px, on `--bg`): the NAS's name and connection, search (`Ctrl K`),
  activity with its count, and the person menu (theme, help, sign out).
- **Phone** (860px and under): mark, search, activity and person on top; Home,
  Storage, Folders, Apps and More at the bottom.
- Content: up to 1320px wide, 36px at the sides (16px on phones).

## Component kit (`css/app.css`, helpers in `js/ui.js`)

Every page is built from these. Area files lay out; they never restyle the kit.

- **Tile** `.tile`: one thing you can open. Filled, no outline, lighter on hover.
- **Shelf** `.shelf` (`js/pages/apps/shelf.js`): app tiles in one row that scrolls
  sideways. The logo sits on a pale tint chosen by name, or a dark ground for
  logos drawn for one. A stopped app goes grey.
- **Card** `.card`: for lists, tables and forms. Head, body and an optional foot.
- **Side panel** `modal({ side: true })`: slides in from the right with a picture,
  a name, the facts and a row of actions. Used for a pool. On phones it comes up
  from the bottom.
- **Dialog** `modal()` and `confirmDialog()`: for a question. Erasing shows the
  exact disks in red and asks for the name to be typed.
- **Ring** and **meter**: how full. Yellow from 80%, red from 90%, always with the
  numbers in words beside it.
- **Button** `.btn`: 38px, filled with `--hover`; `.primary` once per view.
- **List, table, badge, notice, tabs, segmented, field, menu, toast, empty**: as in
  `css/app.css`.

## Home

1. The strip: up to three problems, then "Nothing else needs a look" with the
   processor and memory now.
2. Apps: the shelf, ending in "Add an app".
3. Storage and Folders side by side.
4. The last hour: processor and memory with a scale and times.
5. Recent activity, virtual machines, notes from TrueNAS, battery, About.
6. "Choose what shows here" at the very end.

## The site (`site/index.html`)

Same type, colours and theme switch as the app, with real screenshots in both
themes. The headline says what OpenHex is: "The easy way to run TrueNAS".

## Refused

Gradients, glows, glass, coloured shadows, purple, emoji, all-caps labels over
headings, pills, rows of identical stat cards with icon squares, decorative
illustrations, charts without a scale, more than one primary button in a view,
clever headlines.
