# 062: A tab starts with its title

Status: Done · Updated: 2026-12-10

## Context

Under a tab strip the content started at once: a toolbar, a table, a row of cells. Which tab was open, and what it is for, was told only by the strip.

## Goals / Non-goals

Goals: the content of a tab starts with the tab's title and one line about it, then the content. Not the tabs of a page that is a list (Access, Exceptions, Tasks): there the list starts right under the strip.

Non-goals: moving a tab's buttons or toolbar; changing what a tab holds.

## Design

| # | Decision | Why |
|---|---|---|
| 1 | `TabHead` (in `panel.tsx`) is the first thing under a tab strip: the title at 16px and one muted line, on the page's 16px edge, ruled below. The frame or panel that follows has no top rule of its own | One part, the look of a settings group's title |
| 2 | The title is the tab's label; the line states what is already true of the tab (its lists, its dialogs, the page's description), in sentence case without a closing period | No new claims |
| 3 | The screen that holds the tabs places the heads, not the tab's own component | A tab cannot be added without one being seen to be missing |
| 4 | Settings has the head too, plain (no padding or rule) at the top of its centred column and without the title: the line alone. Its lines and cards are set by [063](../063-settings-cards/spec.md) | The column has its own padding |
| 8 | In a repository's sheet the head is on the ground of the cells under it (`--panel`), not on the sheet's surface | The head belongs to the content, not to the sheet's frame |
| 6 | A head that repeats what a tab's first cell said replaces it: the Members cell loses its title and paragraph, the repository Settings cell its title | |
| 5 | Access, Exceptions and Tasks have no head: under the strip the toolbar and the list start at once, the strip's lower rule being the one above them | The page's title and the strip already say where one is, and a list wants the height; the owner's choice |

Heads:

| Screen | Tab | Line |
|---|---|---|
| Component | Versions | Stored versions, newest first · select one to see why it is allowed or blocked |
| | Advisories | The advisories of this package, from the loaded intel data |
| Repository | Overview | How clients use this repository and how it is configured |
| | Members | Repositories of the same format, in lookup order · the first member that has a file serves it |
| | Settings | What can be changed after creation · saving is recorded in the audit log (a group: A group has no upstream, storage or policy of its own) |
| | Whitelist | When on, only packages that match an entry are served |
| | Cleanup | The cleanup policies attached to this repository and the last cleanup run |

Files: `web/src/components/panel.tsx` (`TabHead`); `ComponentPage.tsx`, `RepoSheet.tsx`, `SettingsPage.tsx`; `MembersTab.tsx`, `SettingsTab.tsx`.

## Tasks

- [x] Spec
- [x] `TabHead` and the heads of the screens
- [x] Docs: 004, 057, 059, 061, README index
- [x] Verification below

## Verification

- `cd web && bun run typecheck && bun test src && bun run build`; `go test ./web/`.
- On the embedded build, every tab of a component, a repository's sheet and Settings: the head is the first thing under the strip and one rule lies between it and the content. Every tab of Access, Exceptions and Tasks: the toolbar or the list is the first thing under the strip, one rule between them.
- Tasks, both tabs, at 1440x900: the document is as tall as the window and the pager is at its bottom.
- A repository's sheet at 400: the content under the head, the strip and the tab's head can be reached.

## Handoff

- Done. Measured on the embedded build at 1440x900, in dark: on every tab of a component, and a proxy and a group repository, the head starts at the strip's bottom edge and one 1px rule lies between it and the content. Settings: see 063.
- Access (Users), Exceptions (both tabs) and Tasks (both tabs), seen at 1440x900 in dark: no head, the toolbar starts under the strip, and the document is as tall as the window. Not seen: the other three tabs of Access, which are built the same way.
- A group's sheet at 400, Members: the head wraps to two lines and the editor follows; nothing scrolls sideways.
- In a proxy repository's sheet the head of each of the four tabs has the ground of the cells (`#0f0f10` in dark), the sheet's surface being `#15181b`; on a page the head stays on the page.
- Not seen: light; a hosted repository's tabs (the same hosts as a proxy's).
