# 057: UI review round

Status: Done · Updated: 2026-12-08

## Context

Eleven requests from a review of the UI after [055](../055-frontend-redesign/spec.md) and [056](../056-ui-identity/spec.md). They change how statuses, tables and row actions look everywhere, and the layout of Audit log, Tasks, Overview and Sign in. Routes, API calls and permissions stay.

## Goals / Non-goals

Goals: the decisions below, on every screen that has the part.

Non-goals: new API fields, bulk actions, client-side sorting.

## Design

### Decisions

| # | Decision | Why |
|---|---|---|
| 1 | Every status tone has its colour: positive green, warning amber, danger red, info the accent, neutral grey; `severe` stays filled red. The badge is tinted (ground, rule, text) and keeps its dot and label. One tone map (`web/src/components/tones.ts`) serves statuses, row actions and HTTP methods | A state is told apart at a glance; never by colour alone |
| 2 | A table's first and last cell, and a list frame's bars, are on the page's 16px edge, in line with the page title | Rows no longer start 8px from the sidebar. No empty or select column: there is no bulk action for one to serve |
| 3 | Row actions are one part (`RowActions`, `RowAction`): 24px icon buttons, their label a tooltip ([059](../059-ui-review-2/spec.md)), neutral first and the removing one last. Tones: neutral (edit, view, download), run (start, test, preview: the accent), warn (reset: amber), danger (delete, revoke, remove: red). The column is pinned at the end while the table scrolls sideways and is as wide as its buttons | One look and one place for actions |
| 4 | The last row of a table keeps its bottom rule; a rule that follows it (a pager, a frame, a cell line) overlaps it | A short table ends on a line |
| 5 | API reference: the method badge takes a tone: GET info, POST positive, PUT and PATCH warning, DELETE danger, others neutral | |
| 6 | Audit log: the list at the left, the selected entry at the right (its fields, then its details as JSON). A row is selected by a click or by the button on its time; paging or a new filter clears it. Below `lg` the entry is under the list | The list stays in place while entries are read |
| 7 | A page whose content is one list (Audit log, Tasks and the pages of [066](../066-list-foot/spec.md)) is as tall as the window from `lg` up: a tab's head ([062](../062-tab-heads/spec.md)), the filter bar, the table head and the pager stay put and the rows scroll (`Fill`, `ListFrame fill`) | The pager is always reachable |
| 8 | Tasks has two tabs, Schedules and Job history (`?tab=jobs`). A link that carries `task` or `status` opens Job history. "Run now" answers with a link to the job history | |
| 9 | The tab strip of a tabbed page is ruled above as well as below | Every page body starts on a rule |
| 10 | Overview leads with the row of joined statistics, one per severity and one for affected components, each a link to Risk overview; a head row gives the total and each severity shows its share (059). Risk overview keeps the findings bar | |
| 11 | Sign in is the kit's login block: a dot grid ground and a centred card; its rows are set by 059 | |

### Files

| Path | What |
|---|---|
| `web/src/components/tones.ts` | The tone map: tint classes per tone |
| `web/src/components/StatusBadge.tsx` | Tinted badge |
| `web/src/components/RowActions.tsx` | `ActionsHead`, `RowActions`, `RowAction` |
| `web/src/components/ui/table.tsx` | Edge padding, last-row rule, row group for the pinned cell |
| `web/src/components/ListFrame.tsx` | Bars on the 16px edge; `fill` |
| `web/src/components/panel.tsx` | `Fill`, `Stat`, `pageTabs`, `tabBody` |
| `web/src/components/ui/field.tsx` | The kit's field parts, for the login block |
| `web/src/features/audit/AuditPage.tsx` | Two columns: the list and `EntryPane` |
| `web/src/features/tasks/TasksPage.tsx`, `JobsSection.tsx`, `model.ts` | Tabs; `tasksTab` picks the tab from the URL |
| `web/src/features/overview/OverviewPage.tsx` | Statistics row |
| `web/src/features/apiref/ApiReferencePage.tsx` | Method tones |
| `web/src/auth/SignInPage.tsx` | Login block |
| every screen with a table that has actions | `RowActions` |

## Tasks

- [x] Spec
- [x] Tones, status badge, table edges and bottom rule, row actions part
- [x] Row actions on every table
- [x] Audit log, Tasks, tab strip, Overview, API reference, Sign in
- [x] Docs: 004, 055, 056, README index
- [x] Verification below

## Verification

- `cd web && bun run typecheck && bun test src && bun run build`; `go test ./web/`.
- Contrast of each tone's text on its tint, both themes, at least 4.5:1, measured from rendered colours.
- On the embedded build, every route in dark and the changed screens in light: no page overflow, one line under the last row (a list with a pager, a list without, a table that fills a cell, a table in a settings card, the API parameter table).
- Audit log and Tasks at 1440x900 with a full page of rows: the document is as tall as the window, the pager is at its bottom, the rows scroll under a fixed head.
- A table narrower than its columns: the actions stay at the end, opaque, over the row's hover ground.

## Handoff

- Done. Measured on the embedded build at 1440x900: Audit log and both Tasks tabs are as tall as the window, the pager at its bottom, 50 rows scrolling under a fixed head; below `lg` the audit entry is under the list. No route overflows the page (20 routes in dark; Access, API reference, Risk overview, Intel, Repositories, Settings, Tasks, Audit log and Sign in in light). The audit list does not scroll sideways from 1280 up: the entry pane is 320px from `lg`, 384px from `xl`, 448px from `2xl`. An empty list keeps its pager at the bottom. A stuck head and a pinned column stay under the shell header (the table container isolates their z-order). One line under the last row with a pager, without one, in a cell, in a frame and in the API parameter table. At 700px the actions stay at the end, opaque, with their rule.
- Contrast of text on its tint, lowest per theme: dark 4.6 (danger), light 4.68 (positive, as a method badge).
- A table's borders are on its cells (`border-separate`): a row hides its rule with `border-b-0` on the row, which the cells follow.
- Still inline, not in the actions column: "Copy" beside a repository URL, the expand chevrons of Risk and Malware, "Preview" beside a repository in Cleanup policies (a row action in look), the move buttons of group members (neutral, before "Remove").
- The Overview statistics are the figures the API already serves; nothing is invented. A trend or a count of blocked downloads per day needs new API fields.
- Not seen with the dev data: a `severe` badge (no malicious finding), an audit entry with long JSON, a notification channel row (its test result shares the actions cell), a signing key row.
