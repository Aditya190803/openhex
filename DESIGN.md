# OpenHex design system (v4: product finish)

The person who owns this NAS said the last pass "still looks like slop, no
real polished UI feel". Pass 3 followed design-skill rules to the letter and
came out reading like a text document: big body type, every block a bordered
white box of equal weight, a font with slashed zeros, no colour from the apps
themselves. v4 aims for the finish of a well-made commercial app (HexOS,
Synology DSM 7, Apple's System Settings, Linear, Vercel's dashboard): calm,
dense, precise, consistent, with the apps' own colourful logos as the main
source of colour. It must not glow (no gradients, no neon, no coloured
shadows, no blur effects) and it must not look like a generic AI dashboard
(no row of four stat cards with icon squares, no purple, no emoji).

## What "polished" means here, concretely

1. **One component kit, used everywhere.** Every page is built from the
   shared components in `css/app.css` (below). Area CSS files only lay out
   their page; they never restyle a button, card, table row, badge or field.
   Inconsistency between pages is the biggest source of the cheap feel.
2. **App-like type size.** 14px body, 13px secondary, 12px meta. Pages are
   tools, not articles. Line length is short because content is in columns,
   rows and cards, not paragraphs.
3. **Precise alignment.** 4px grid. Card padding 20px, row padding 12px 16px,
   gaps 8/12/16/24/32. Left edges line up down the page; numbers right-align
   in tables; every row in a list has the same height.
4. **Depth through layers, not lines.** Page background is a soft grey; cards
   are white with a 1px hairline and a very small shadow. Inside a card,
   sections are split by hairlines, never by nested boxes.
5. **Colour from content.** The UI itself is near-neutral with one accent.
   The colour on a page comes from app logos, status badges and charts.
6. **Real states.** Every interactive thing has hover, active, focus-visible
   and disabled states. Rows highlight on hover. Transitions are 120–160ms.
7. **Words stay plain** (as before): sentence case, no jargon, no "→" in
   buttons, numbers with units, times in the person's locale.

## Type

- UI: **Geist** (variable, OFL, `fonts/geist.woff2`).
- Data, paths, addresses, ports: **Geist Mono** (`fonts/geist-mono.woff2`).
- `font-feature-settings: "tnum"` on tables and numbers. No slashed zero.
- Scale (size/line-height/weight, letter-spacing):
  - Page title: 24/32/600, -0.015em
  - Card title / section heading: 15/22/600, -0.005em
  - Body: 14/20/400
  - Secondary: 13/18/400, `--text-2`
  - Meta and table headers: 12/16/500, `--muted`
  - Big number (only inside a card that is about that number): 28/32/600, -0.02em

## Colour tokens

Light (dark in brackets):

| token | light | dark | use |
|---|---|---|---|
| `--bg` | #f5f6f8 | #0e0f11 | page |
| `--panel` | #ffffff | #17181b | cards, sidebar, dialogs |
| `--panel-2` | #fafbfc | #1c1d21 | table header row, inset rows |
| `--hover` | #f2f4f7 | #222328 | row and ghost-button hover |
| `--line` | #e6e8ec | #2a2c31 | hairlines, card border |
| `--line-strong` | #d3d7de | #383b42 | inputs, secondary buttons |
| `--text` | #111318 | #ededf0 | primary text |
| `--text-2` | #4b5260 | #b4b8c2 | secondary text |
| `--muted` | #7a828f | #868c98 | meta, headers, icons |
| `--accent` | #0b6e6a | #3fb8ae | primary buttons, links, current nav |
| `--accent-hover` | #095b58 | #5cc8bf | |
| `--accent-soft` | #e7f3f2 | #13302e | current nav background, selected rows |
| `--ok` / `--ok-soft` | #1a7f37 / #e8f5ec | #46c46b / #12301b |
| `--warn` / `--warn-soft` | #9a5b00 / #fdf3e1 | #e5a53b / #33260f |
| `--bad` / `--bad-soft` | #c4282f / #fdecec | #ff6b6b / #3a1618 |
| `--info` / `--info-soft` | #2457c5 / #eaf0fc | #7aa2ff / #17223d |

Shadows: `--shadow-xs: 0 1px 2px rgba(16,19,24,.05)`, `--shadow-sm: 0 1px 2px
rgba(16,19,24,.06), 0 1px 3px rgba(16,19,24,.04)`, `--shadow-pop: 0 8px 24px
rgba(16,19,24,.12), 0 2px 6px rgba(16,19,24,.06)` (menus, dialogs, toasts
only). Dark mode: cards lose the shadow and keep the border.

Radius: 6px small controls and badges, 8px buttons and inputs, 12px cards
and dialogs, 10px app icon tiles.

## Component kit (all in `css/app.css`, built by helpers in `js/ui.js`)

- **Page head** `.page-head`: title (24px) and one secondary line under it;
  actions on the right (at most one primary). 28px below it.
- **Card** `.card`: white, 1px line, `--shadow-xs`, radius 12. Optional
  `.card-head` (title 15px/600, optional secondary text, right-side actions
  or a link), `.card-body` (padding 20px), `.card-foot` (hairline above,
  `--panel-2`, small actions). Cards sit in a grid with 16px gaps.
- **List** `.list` inside a card: rows 56px min (`.list-row`), 12px 16px
  padding, hairline between, hover `--hover`, optional leading media
  (32px app icon or 20px line icon in `--muted`), title 14/500, secondary
  13px, right side: meta, badge, chevron or one small button.
- **Table** `.table`: header row 36px, 12px/500 `--muted`, `--panel-2`
  background, hairline under; rows 48px, hover; numbers right-aligned with
  tabular figures; first column left with optional media.
- **Badge** `.badge` (`.ok .warn .bad .info .neutral`): 20px tall, radius
  6px, 12px/500, soft background, coloured 6px dot then the word. This is
  the one status style. ("Running", "Healthy", "Needs a look".)
- **Button** `.btn`: 32px, radius 8, 13px/500, 0 12px. `.primary` (accent
  fill, white), default (white, `--line-strong` border, `--shadow-xs`),
  `.ghost` (no border, hover background), `.danger` (red text, red border
  on hover; red fill only in the confirm dialog). `.sm` 28px. Icon-only
  buttons 32×32 with an `aria-label` and tooltip.
- **Field** inputs/selects 36px, radius 8, `--line-strong` border, focus
  ring `0 0 0 3px` accent at 20%. Labels 13px/500 above; hint 12px under.
- **Meter** `.meter`: 6px track (`--hover`), radius 3, accent fill; warn
  at 80%, bad at 90%. A meter always has its numbers written next to it.
- **Stat** `.stat` (only inside a card that is about it, never a row of four
  across the top of a page): label 12px `--muted`, value 28px/600, a
  secondary line.
- **Tabs** `.tabs`: text tabs with a 2px accent underline on the current one.
- **Segmented** `.segmented`: `--hover` track, white raised current segment.
- **Empty** `.empty`: centred in its card, 20px line icon in `--muted`,
  title 14/600, one line, one button.
- **Notice** `.notice.(warn|bad|info|ok)`: soft background, 1px line in the
  same hue, radius 10, icon 16px, text, optional actions at the right.
- **Open select list**: same look as a menu (`select::picker(select)`), at least
  as wide as its field; older browsers show their own list.
- **Menu / dialog / toast**: `--panel`, radius 12 (menu 10), `--shadow-pop`.
- **App icon** `.app-icon`: the app's own full-colour logo, 40px in lists
  (32px dense, 48px on an app page, 64px on the catalog detail head), drawn
  on a white tile with a hairline and radius 10 so every logo sits on the
  same shape. No logo: the first letter on a tinted tile picked from a
  fixed palette by the name.

## Shell

- Sidebar 240px, `--panel` with a right hairline. Top: logo mark + "OpenHex"
  wordmark (15/600). Search field (32px, `--hover` fill, "Search" + `Ctrl K`).
- Nav items 32px, radius 8, 14/500, 16px line icon; hover `--hover`; current
  `--accent-soft` background, accent icon and text. One hairline between the
  main group and People/Settings.
- Bottom: the NAS (name, status dot + "Connected") and the person (avatar,
  name, menu button), as rows, no box.
- Content: max width 1200px, 32px padding (16px on phones), on `--bg`.
- Phone: top bar (logo, search, bell, avatar) and bottom tab bar on
  `--panel` with a hairline.

## Home (the reference page)

1. Page head: the NAS's name as the title, with a badge for overall status
   ("Healthy" / "2 things need a look"), and one line: "TrueNAS 25.10.9 ·
   on for 3 days" written as "Runs TrueNAS 25.10.9, on for 3 days".
2. If anything needs the person: a notice list card at the top, each item a
   row with its fix button.
3. A two-column grid (one column on phones):
   - **Storage** card: big number "12.5 TB free", a meter per pool with
     "707 GB of 13.2 TB used", the pool's health badge, disk count and
     temperature line; link "Manage" in the head.
   - **System** card: processor and memory as stats with a small labelled
     line chart each (last hour, time labels), network in/out as text.
   - **Apps** card spanning both columns: the installed apps as a launcher
     grid of tiles (48px icon, name, badge if not running; click opens the
     app's address, a menu offers the app's page). "Browse apps" in the head.
   - **Recent activity** card: 5 rows, "All activity" link.
   - **Virtual machines** card when any exist.
4. "About this NAS" as a card of label/value rows at the end.

## Refused (still)

Gradients, glows, glass/blur, coloured shadows, purple, emoji, ALL-CAPS
eyebrows, rows of identical stat cards with icon squares across the top of a
page, decorative illustrations, sparklines without labels, middle-dot meta
strings, arrows in button text, more than one primary button in a view,
nested bordered boxes.
