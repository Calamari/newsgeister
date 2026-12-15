NewsGeister is a personal news stream: it collects a person's feeds and news pages, summarises every story in a "what" and a "why", scores it for facts, hype and AI, and shows what friends read. The interface is calm and light: a pale ground, white tiles, deep navy text and one green accent. This system is the Day Stream look. Build every NewsGeister screen from it.

## Rules for building with this system

- Build screens only from the components in `components/` (`window.NewsGeister` from `components/bundle.js` with `components/bundle.css`; the React sources are in `components/src/`, the props in `components/index.d.ts`). Read a component's README before using it.
- Take every colour, space, radius, control size and type style from `tokens.json`. Each token is the CSS variable `--<name>` (`var(--accent)`, `var(--space-20)`); each type style is a class of the same name (`class="body"`). Never write a hex value, a font size or a pixel radius in a screen.
- When a screen needs something no component covers, compose it from existing components and tokens. If that is not enough, stop and ask before inventing a new component, colour or size.
- Do not add a second accent colour, soft or blurred shadows, gradients, background decoration or a dark variant. There is one theme, `day`.
- Keep the component order, labels and behaviour described here even when it seems faster to simplify.

## Voice and wording

- Plain, short sentences in sentence case. Address the person as "you". No exclamation marks, no emoji, no marketing words.
- Buttons start with a verb: "Add a source", "Save changes", "Invite a friend". Screen titles are the area name: Stream, Sources, Friends, Stats, Agent, Settings.
- Handles are written with the at sign and in lowercase: `@mara`. Source names are written as the source writes them.
- Counts come with what they count: "6 sources · 212 stories in the last 7 days". Use a middle dot between facts on a meta line: "Stadtbote · 06:40 · 4 min read".
- Every story carries two generated lines. "What" says what the story reports, in one or two sentences. "Why" says why this person sees it ("Your topic transit, and two friends read this source") and names the reason for a low rank honestly ("High hype, so ranked low").
- The three signals are always called Facts, Hype and AI, in that order, each with its number from 1 to 100.
- Paid features are named "Private plan" and are shown locked, not hidden. Never invent prices.

## Colour

- The page is `ground`. Content sits on `surface` cards with a 1px `line` border. `surface-sunken` marks quiet fills: neutral chips, the active nav item, the agent's chat bubbles.
- Text is `ink` for titles and values, `ink-soft` for body copy, `ink-muted` for meta lines and captions. All three are legible on `ground`, `surface` and `surface-sunken`.
- `accent` is the only brand colour. It marks the primary button, selected and pressed states, the ghost of the logo, the "Why?" label and the Facts bar. Text on an accent fill is `on-accent`. Use one primary button per screen.
- `signal-facts`, `signal-hype` and `signal-ai` colour the three signal bars and nothing else. They never stand without their word and number.
- `status-ok`, `status-warn` and `danger` are for source status and destructive buttons only, always with an icon or a word.
- The `cover-*` palettes belong to `CoverArt`, for the placeholder picture of stories without an og:image. Do not use them for interface elements.

## Type

- One family, Lexend (`--font-sans`), loaded from Google Fonts by `bundle.css`. The base weight is 300; emphasis is weight 500, headings 600. No italics, no capitals for emphasis, no underlined text except links in running copy.
- Use the styles by name: `title-page` for the h1 of a screen, `title-section` for card headings, `tile-title-xl`, `tile-title-lg`, `tile-title-md` and `tile-title-sm` for story titles by tile size, `kpi` for headline numbers, `body` for copy, `label` for field labels, `meta` for source and time lines, `caption` for chips, signals and table headers. `display` is for the landing page headline only.
- Nothing is smaller than `caption` (12px).

## Space, shape and depth

- Spacing tokens are named by their pixel value (`space-4` to `space-40`). The default gap between cards and tiles is `space-20`; card padding is `space-20`; the page has `space-32` side padding.
- Corners are nearly square: every radius token is 2px. Keep using the token that names the element (`radius-xl` for cards and tiles, `radius-lg` for buttons, inputs and chips, `radius-md` for nav items and icon buttons, `radius-sm` inside segmented controls, `radius-bar` for signal bars), so each can change on its own later. Avatars are circles.
- There are no drop shadows. Depth comes from the `line` border on `surface` against `ground`. The one exception is buttons: Button and the outline IconButton stand on a hard 3px `ink` ledge along their right and bottom sides (`raise`) and move by `raise-depth` right and down onto it when pressed or toggled on. The only shadows are `focus-ring`, `mark-gap` and `raise`.
- Interactive targets are at least `control-md` (44px) high.

## States

- Hover: links and nav items turn `accent`; secondary buttons darken their border to `control-border`; icon buttons get a `surface-sunken` fill.
- Pressed or selected (`aria-pressed`, the current segment, an applied proposal): `accent` fill with `on-accent` content. A selected `OptionCard` or `ProposalOption` gets an `accent` border.
- Focus: every interactive element shows `focus-ring` on keyboard focus. Never remove it.
- Locked: the option stays visible and readable, is disabled, and carries a `Chip` with `tone="lock"` reading "Private plan".

## Layout

- Every signed-in screen is an `AppShell` with the `SideNav` and, first in `main`, a `PageHeader`. Content is at most `shell-max` wide.
- Lay out screens with wrapping flex rows of `Card`s. Use two columns for forms and for list-plus-detail screens; let them wrap to one column on narrow screens. Do not write breakpoint-specific layouts beyond what the components do themselves.
- The stream is a `Mosaic`: seven stories per block on a six-column grid, the best match in the largest tile. Cycle the three layouts block by block. Do not show stories in an even grid or a plain list unless the person chose that presentation style.

## Icons and pictures

- Icons come from the `Icon` component: 20 line icons on a 16-unit grid, 1.5 stroke, round ends, drawn in the text colour. Add to this set in the same style; do not mix in another icon library. No emoji.
- The logo is the ghost in `accent` reading an open newspaper that it holds in front of itself, slightly to the right, plus the lowercase wordmark; use the `Logo` component, or `assets/Logos/newsgeister-mark.svg` where a component cannot run.
- A story's picture is the article's own og:image. When the article has none, or the image fails to load, the generated placeholder is shown instead. `CoverArt` does both; pass it the og:image URL and the placeholder palette. There is no other imagery or illustration in the app.

## Charts

- Use the chart components as they are: `StatTile` for one number, `FunnelChart` for steps of one flow, `DailyBars` for a part inside a total per day, `SignalCompare` for the three signals against a reference (it can also carry draggable handles for the person's own signal limits), `DataTable` for records.
- One measure per chart and one axis. Values are written next to the marks; hovering only repeats them. A chart's title says what it shows, not a conclusion.
- `accent` is the highlighted series and `chart-context` the total behind it. Do not introduce more chart colours.

## Screens and what they are made of

- Stream: `PageHeader`, a shuffle `Button`, `Mosaic` of `StoryTile`s.
- Sources: `PageHeader` with a search `TextField` and the primary "Add a source" `Button`, `SegmentedControl`, a `Card` holding a `DataTable` with `Chip`, `SignalBars` values, `StatusBadge` and row `IconButton`s, then suggestion `Card`s.
- Add a source: three numbered `Card`s (address `TextField`; what was found as `OptionCard`s with scored previews; how much to show as `SelectField` and `Checkbox`), with a catalogue `Card` beside them.
- Friends: `FriendCard`s, recommendation `Card`s (friend's note as a `ChatBubble`, the story, `Comment`s, a comment field), an activity `Card`.
- Stats: `StatTile`s, `FunnelChart`, `DailyBars`, `SignalCompare`, a `DataTable` by source.
- Agent: the story in question in a `Card`, "Your rules" as `Checkbox` rows, and the conversation: `ChatBubble`s, `ProposalOption`s, `Composer`.
- Settings: `Card`s of `TextField`, `OptionCard`, `Checkbox`, `Slider`, `SelectField`; one primary "Save changes".
