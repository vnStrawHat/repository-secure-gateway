# 064: List actions in the toolbar; a sheet for a token

Status: Done · Updated: 2026-12-09

## Context

A page's main action (create, refresh) sat in the page title, away from the list it acts on, while the tabs of Access already had theirs in the list's toolbar ([059](../059-ui-review-2/spec.md)). A repository opens in a sheet ([061](../061-repository-sheet/spec.md)); a token was created in a card above the list.

## Goals / Non-goals

Goals: one place for a list's action, its toolbar; the repository sheet narrower, one column, its actions beside its facts; the token form in a sheet; an empty "Needs attention" that says so.

Non-goals: the Overview's and the API reference's page actions; the component route and the links to it from other screens; what an action does.

## Design

| # | Decision | Why |
|---|---|---|
| 1 | A list's action is the last item of its toolbar, at the right after "Columns" (`DataTable`'s `action`, [065](../065-data-table/spec.md)), a 28px button; the page title has no button for it. Create: Repositories, Policy rules, Exceptions, Blob stores, Cleanup policies. Refresh: Risk overview, Malware exposure, Tasks (Schedules and Job history) | The action is next to what it changes, as on Access |
| 2 | Risk overview and Intel sources draw their list only once loaded: when the load failed, the alert has "Try again" | Refresh is in a list that is not there |
| 3 | Intel sources: a source's cell is its name over a `ListFrame`: a toolbar with the search at the left ([065](../065-data-table/spec.md)) and "Edit source" (outline) and "Refresh" at the right, the table, and a foot with the source's type, mode, schedule and base URL at the left (the full text in a tooltip when cut) | The facts of a source are one line under its table |
| 4 | Overview, "Needs attention" with no alert: 96px with an icon over "No open alerts", centred; the head has a count only when there are alerts | An empty cell read as a fault |
| 5 | Overview, "Recent blocks": a repository's and a component's link have no underline until hovered (`rowLink`) | A table of underlined text |
| 6 | The repository sheet is 896px. Its head is the name, then one row: format, type, state and the repository's path at the left (as in the list: the path, with a button that copies the whole URL; it is cut first), the actions at the right; in a window too narrow for both, the actions wrap under the facts | Actions beside the facts they act on |
| 7 | A repository's Overview is one column: Configuration, Check a version (no line in its head), Client setup; a group's read-only Members come last. Configuration has a "Groups" row: the groups that contain the repository, linked, or "none" | Read top to bottom in a narrower sheet |
| 8 | Browse shows a node's component in its detail column ([068](../068-browse-component/spec.md)) | The tree stays in view |
| 9 | `ComponentBody` is the component page's content: it takes the coordinate, the picked version and tab, a setter, and a `frame` that draws the title around it (`PageHeader`). Browse lays the same pieces out its own way ([068](../068-browse-component/spec.md)) | The content apart from its title |
| 10 | My tokens is one cell, "Tokens"; "Create token" in its toolbar opens a form sheet (name, days). On success the sheet closes and the token is shown once in an alert at the top of the cell | The value cannot be fetched again and a sheet closes on Escape |

Files: `web/src/components/SideSheet.tsx`, `ListFrame.tsx`; `features/overview/OverviewPage.tsx`; `features/repositories/RepoSheet.tsx`, `OverviewTab.tsx`, `Summary.tsx`, `CheckVersion.tsx`, `ListPage.tsx`; `features/browse/NodePane.tsx`; `features/components/ComponentPage.tsx`; `features/intel/IntelPage.tsx`, `SourceCard.tsx`; `features/policy/RulesPage.tsx`, `ExceptionsPage.tsx`; `features/risk/RiskPage.tsx`; `features/malware/MalwarePage.tsx`; `features/tasks/TasksPage.tsx`, `JobsSection.tsx`; `features/blobstores/BlobStoresPage.tsx`; `features/cleanup/CleanupPage.tsx`; `features/tokens/TokensPage.tsx`, `CreateTokenSheet.tsx`.

## Tasks

- [x] Toolbar actions on the list pages
- [x] Intel sources
- [x] Overview
- [x] Repository sheet
- [x] `ComponentBody`, a component's content apart from its frame
- [x] Token sheet
- [x] Docs: 055, 059, 061, README index
- [x] Verification below

## Verification

- `cd web && bun run typecheck && bun test src && bun run build`; `go test ./web/`.
- On the embedded build at 1440 and 400: each page of #1 has its action at the right of the toolbar and none in the title; no sideways scroll.
- Overview with no alert shows the empty state; a link in "Recent blocks" has no underline.
- A proxy, a hosted and a group repository: the sheet's head on one row at 1440; every tab fits the sheet.
- My tokens: create a token in the sheet, copy it from the alert, revoke it.

## Handoff

- Done. Seen on the embedded build in dark, signed in as an admin.
- At 1440 and 400, Repositories, Policy rules, Exceptions, Blob stores, Cleanup policies, Risk overview, Malware exposure, both Tasks tabs and My tokens: the action is the last item of the toolbar, its right edge 16px from the frame's; the title has no button; no sideways scroll. At 400 the action wraps to its own line of the toolbar, still at the right.
- Intel sources at 1440: the cell is the source's name, a toolbar with "Edit source" and "Refresh", the table, and the foot with the source's facts. At 400 no sideways scroll.
- Overview with no alert: "Needs attention" is its head and a 96px body with the icon over "No open alerts"; the links of "Recent blocks" have no underline.
- A proxy (five actions), a hosted and a group repository at 1440: the sheet is 896px; the head's second row is one line, 28px, with the path whole. Overview is Configuration (with "Groups"), Check a version, Client setup, and a group's Members. A proxy's Settings, Whitelist and Cleanup and a group's Members fit the sheet. At 400 (a group) the actions are a second line under the facts.
- The component page: the breadcrumb is Repositories, the repository, the package; picking a version writes `version` to the address; `tab=advisories` opens Advisories; "Add exception" is in the title; an unknown repository shows the title, then the server's message with the page's margins.
- My tokens: the sheet created a token; it closed, the alert with the value and its copy button was at the top of the cell, and the list had the new row.
- Not seen: "Try again" after a failed load; a hosted repository's tabs other than Overview and a group's Settings at 896px; light; a role that may only read.
