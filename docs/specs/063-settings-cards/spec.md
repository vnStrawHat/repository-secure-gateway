# 063: Settings in cards

Status: Done · Updated: 2026-12-10

## Context

Settings is a centred column ([055](../055-frontend-redesign/spec.md)): per tab it showed a group's title and note over cards with a gap between them. The other tabbed screens start a tab with its head ([062](../062-tab-heads/spec.md)) and join their cells; inside its column, Settings now does the same.

## Goals / Non-goals

Goals: every Settings tab starts with its title and one line; each group of settings is a card named after the group; cards follow each other without a gap, as the cells of a repository's sheet do. The column, with the room at its left and right, stays.

Non-goals: changing a setting, its control or its text; the one Save in the page title; the settings of a repository.

## Design

| # | Decision | Why |
|---|---|---|
| 1 | The page keeps its centred column and its tab strip in that column (055); a tab with unsaved changes keeps its dot | Room at the left and right of a form |
| 2 | Each tab starts with `TabHead` (plain: no padding or rule, the column has its own) without a title: one line, 16px under the strip and 16px over the cards' frame | The strip right above names the tab; the owner's choice. The line stands midway between the two rules |
| 3 | Under the head, the tab's groups are in one frame (`Cards`), joined by a 1px rule. A group (`SettingsGroup`) is a cell as it is everywhere: a 32px head on the card surface with the group's name and its one action, then its rows on the panel's ground | The cells of a repository's sheet |
| 4 | A group has no line of its own: its name and its rows say what it is. A group's further card ("Status", "Test message") is a head of the same kind inside the group's cell | The tab's line introduces its groups |
| 5 | A cell's rows are one column at every width, and the page's column is 864px at most. A setting is one row: label and description (12px type) at the left, the control in the right third of the row; a tall control (a textarea) keeps its label at the top. No rule between rows: 6px above and below each, 8px above the first and under the last; a row with a 32px control is 44px, 48px with a description. In a cell under 576px the control is under its label | One setting a line, read left to right; a control of 277px in the 864px column: a field no longer than what usually goes in it |
| 6 | A group's list is a table directly in the cell, without a frame of its own; an alert or a closing line has the cell's padding | One frame, the cell's |
| 7 | A group's action in the head is a 24px button | The head is 32px |
| 8 | A group's further card has a rule above and below its head | Rows have no rule of their own |
| 9 | A tab's line and a setting's description are one short line with one idea: what an empty or a special value does, or the form of the value. A limit is said by the field's error | Read at a glance; the row stays one line of text under its name |
| 10 | A card's name does not repeat its tab's: under "Sign-in providers" the card is "Providers", under "Signing keys" "Keys" | The tab's name is right above it, in the strip |

Heads:

| Tab | Line | Cards |
|---|---|---|
| General | Outbound connections and the download history | Outbound connections, Download history |
| Sign-in providers | Directories and single sign-on, asked in order | Providers |
| Image scanner | Databases that Docker images are scanned against, downloaded daily | Databases (with Status) |
| Notifications | Channels and the mail server for e-mail | Channels, E-mail (with Test message) |
| Signing keys | Keys that sign Alpine and Debian package indexes | Keys |

Files: `web/src/features/settings/SettingsPage.tsx`, `parts.tsx`, and the seven sections.

## Tasks

- [x] Spec
- [x] Parts and page
- [x] Sections: notes, tables, actions
- [x] Docs: 055, 062, README index
- [x] Verification below
- [x] Short lines; card names that do not repeat the tab's
- [x] One column of rows without rules; the control in the right third

## Verification

- `cd web && bun run typecheck && bun test src && bun run build`; `go test ./web/`.
- On the embedded build, every tab at 1440, 1920 and 400: the head is first; one 1px rule between two cards and none between two rows; no sideways scroll.
- A changed field marks its tab and enables Save; it is still there after another tab was opened.

## Handoff

- Done. Measured on the embedded build in dark. At 1440 every tab: the column is 864px, centred; the head is at its top and the cards' frame 16px under it; two cards are 1px apart; a card's rows are one column with no rule between them, 8px over the first and under the last; a card's head is on the card surface (`#15181b`), its rows on the panel's ground (`#0f0f10`), which is also the ground around the column. A row is 44px, 48px with a description; one whose description wraps is taller; the control is 277px, the row's right third; a textarea's label is at its top. The head of a further card ("Status", "Test message") has a rule above and below. At 1920 the column is still 864px, centred, with one column of rows. At 400 the column is the window less 16px each side, a control is under its label at the full width, and a card's head keeps its action on one line.
- At 1440 every tab's line and every setting's description is one line of text, and no card is named as its tab is.
- A changed field (not saved) marks its tab, enables Save, and is still there after another tab was opened.
- While a group loads its card is absent; a tab with nothing loaded shows its line only.
- Without the title (decision 2), seen at 1440x900 in dark on Notifications and Signing keys: the line is 16px under the strip's rule and the cards' frame 16px under the line.
- A value of 30 characters or more in a monospace field does not fit the 277px control and scrolls in it.
- Not seen: General and Image scanner at 400; light; a role that may only read; a sign-in provider, a channel or a signing key in its table (the dev data has none of the last two).
