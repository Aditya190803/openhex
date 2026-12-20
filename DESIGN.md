# OpenHex design

This file is the design system. Every page follows it. It was written after
reading Anthropic's frontend-design skill, Impeccable (pbakaus) and the Taste
skill (Leonxlnx), and it replaces the earlier look, which those skills would call
"the SaaS-card kit": Inter, an indigo accent, an icon tile on every card, a row of
stat cards on every page, ALL-CAPS labels and middle-dot meta strings.

## Subject, audience, job

- **Subject:** a home storage box: disks, the files on them, the people who use
  them, the apps that run on it.
- **Audience:** a household's "tech person" who is not a storage engineer, and the
  family members they add. They visit when something needs them, or to add a
  folder, a person or an app.
- **Job (Impeccable "Operate" mode):** answer "is everything all right?" in one
  look, then let them do a task. The interface should disappear into the task:
  earned familiarity, precision and restraint, not decoration.

## Point of view

A well-labelled shelf, not a dashboard. Plain sentences say how things are; lists
and tables carry the detail; the one colour is kept for what you can do. Status
colour appears only where something is actually wrong. Nothing is boxed unless the
box groups things that belong together.

## Tokens

### Type

- **Atkinson Hyperlegible Next** (variable, self-hosted, OFL), designed by the
  Braille Institute for legibility: distinct letterforms suit an audience that is
  not technical and reads disk names and serial numbers. One family for everything.
- **Atkinson Hyperlegible Mono** for paths, addresses, serials and code only
  (data, never as a "technical" costume).
- Fixed rem scale, ratio about 1.2, sentence case everywhere:

| Role | Size / weight | Use |
|---|---|---|
| title | 1.75rem / 700, -0.015em | page title (h1) |
| heading | 1.125rem / 650 | panel and section headings (h2) |
| subheading | 1rem / 650 | group headings inside a panel (h3) |
| body | 1rem / 400, line-height 1.5 | everything readable |
| small | 0.875rem / 400 | secondary lines, help text, table headers (600) |
| meta | 0.8125rem / 400 | timestamps, counts |

Body measure at most 72ch. Numbers use tabular figures. `text-wrap: balance` on
headings, `pretty` on paragraphs.

### Colour

Restrained: neutrals carry the page; one accent for actions, focus and selection;
status colours only for status. Accent is petrol, a deep blue-green taken from the
idea of a cool, quiet machine room, not a preset purple.

| Token | Light | Dark | Role |
|---|---|---|---|
| --bg | #f3f4f1 | #111413 | canvas |
| --panel | #ffffff | #181c1b | panels, inputs |
| --rail | #e9ebe6 | #0c0f0e | sidebar (second neutral layer) |
| --sunken | #eceee9 | #1f2423 | wells, hovered rows |
| --line | #dcdfd9 | #2a302e | hairlines |
| --line-strong | #c3c8c1 | #3a4240 | control borders |
| --text | #191c1b | #e7eae8 | primary text |
| --text-2 | #3b4240 | #c4cac7 | secondary text |
| --muted | #59625f | #9aa3a0 | help text, meta (AA on --bg and --panel) |
| --accent | #136a6f | #63b6b2 | primary buttons, links, focus, selection |
| --accent-ink | #ffffff | #0b1514 | text on accent |
| --accent-soft | #e1eeed | #17302f | selected row, current nav |
| --ok | #1c7a3d | #5cc483 | healthy |
| --warn | #965700 | #e7a84a | needs a look |
| --bad | #b3202f | #ff7c86 | failing, destructive |

Status backgrounds (`--ok-bg`, `--warn-bg`, `--bad-bg`) are pale tints used only
behind a status message, never as decoration. There is no "info" colour.

### Shape and space

- Radius: 6px for controls (buttons, inputs, chips), 10px for panels and dialogs.
  Status chips are not pills; they are a dot and a word.
- Spacing on a 4px base: 4, 8, 12, 16, 24, 32, 48. More space above a heading
  than below it. Panels have 20px padding (16px on phones).
- No shadows on panels. Dialogs and menus float with one soft offset shadow.
- Motion: 150–200ms, ease-out, only for state changes (open, close, expand,
  confirm). No page-load choreography, no hover lifts. Reduced motion respected.

## Layout

```
┌───────────┬──────────────────────────────────────────────────────┐
│ OpenHex   │ Storage / tank                       (breadcrumb)     │
│           │ tank                                 [Add a disk] [⋯] │
│ Search ⌘K │ Mirror of 2 disks, 3.6 TB free of 8 TB               │
│           │                                                        │
│ Home      │ ┌ Capacity ───────────────────────────────────────┐   │
│ Storage   │ │ ████████████░░░░░░░░░  4.4 TB used, 3.6 TB free  │   │
│ Folders   │ └──────────────────────────────────────────────────┘   │
│ Backups   │ Disks                                                  │
│ Apps      │  sda   4 TB   WD Red   38 °C   Healthy            ›   │
│ VMs       │  sdb   4 TB   WD Red   52 °C   ● Running warm     ›   │
│ People    │                                                        │
│ Settings  │                                                        │
│ ───────── │                                                        │
│ Home NAS  │                                                        │
│ you ▾     │                                                        │
└───────────┴──────────────────────────────────────────────────────┘
```

- **Sidebar** on the rail colour: wordmark, search, nav (icon + label, no group
  labels; a hairline separates the admin items), NAS and person at the bottom.
  Current item: panel-coloured background, accent icon, semibold text. Phones: top
  bar plus bottom tab bar.
- **Page head:** optional breadcrumb (sub-pages), title, one sentence of
  description or status, actions on the right (secondary first, primary last). No
  icon tile in page heads; an app's logo or a person's avatar may stand left of
  the title because it is content.
- **Body:** a single column of sections at most 1040px wide. A section is a
  heading followed by its content: a list, a table, a form or a panel. Use a panel
  (white, 1px line, 10px radius) only to group a list or form; never nest panels.
- **Summary numbers** go into the page head's sentence or into the content they
  describe, never into a row of stat cards.
- **Lists:** rows with the name in body weight, a secondary line in small muted,
  status as dot + word on the right, a chevron when the row opens something.
- **Tables:** for things with several comparable columns (disks, files, plans).
  Sentence-case small headers, no backgrounds on header rows, hairlines between rows.
- **Status:** `● Healthy` style: a 8px dot in the status colour and the word in
  text colour. Problems get a tinted message block with the fix as a button.
- **Empty states** say what the place is for and offer the first action. No
  illustration.

## Refused (do not use anywhere)

Taken from the three skills; each is a template default, not a choice for this product.

- Icon tiles (icon in a tinted square) in card or page headers; icon + heading +
  text card grids as page structure; nested cards.
- Rows of stat cards ("hero metric": big number, small label, supporting stats).
- Sparklines, progress rings and decorative charts. A chart is allowed only when
  it has labelled axes or times and answers a question.
- ALL-CAPS labels, eyebrows/kickers above headings, section numbers unless the
  content is a real sequence (wizard steps are).
- Meta strings joined with middle dots (A · B · C); write a short sentence or use
  labelled facts.
- Arrows appended to button or link text ("Sign in →", "Look ›"). A chevron is
  allowed at the end of a navigable row.
- Pills and badges as decoration; one-sided accent bars on boxes; gradients,
  glows, blur, coloured shadows; hover lifts.
- Purple or indigo accents, neon, cream backgrounds, tinted near-black.
- Unicode glyphs or emoji as icons; illustrations in empty states.
- Greetings ("Good morning, …") and cheerleading copy.

## Words

Plain verbs, sentence case, the user's vocabulary (folders, not datasets; disks,
not vdevs, unless on an expert page). A button says what happens ("Add a
person"), and the toast repeats the verb ("Person added"). Errors say what
happened and how to fix it, without apology.
