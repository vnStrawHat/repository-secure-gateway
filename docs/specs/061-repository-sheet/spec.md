# 061: A repository opens in a sheet

Status: Done · Updated: 2026-12-08

## Context

A repository had a page of its own, `/repositories/<name>`, and since [059](../059-ui-review-2/spec.md) a sheet that showed a part of it with a button to the page. The two are now one: the sheet holds everything the page held, and the page is gone.

## Goals / Non-goals

Goals: a repository opens in a sheet from the right, from the Repositories list and from Browse, with its head, actions and tabs; every link to a repository leads to that sheet.

Non-goals: changing what a tab holds; a sheet for a component (it keeps its page, `/repositories/<name>/components`).

## Design

| # | Decision | Why |
|---|---|---|
| 1 | `RepoSheet` is the repository: the head has the name, then one row with the format and type, state and path (with a copy of the URL) at the left and the actions at the right (Browse, Invalidate cache, Rebuild metadata, Set offline or online, Delete) ([064](../064-list-actions/spec.md)); under it the tabs by type (Overview, Members, Settings, Whitelist, Cleanup), each under its head ([062](../062-tab-heads/spec.md)) | One place for a repository |
| 2 | The sheet is 896px wide (`SideSheet mid`, 064), the window's width below that; its body has no padding (`flush`), so the tabs run edge to edge as on a page | The tabs were laid out for a page; at 896px their grids keep their columns |
| 3 | Its address is the Repositories list with `?repo=<name>`, and `&tab=<tab>` to open on a tab; `repoLink(name, tab?)` builds it. A name in the list is a link that keeps the list's filters. Closing removes the two parameters and reloads the list | A repository can still be linked to: from an alert, a component, a policy rule |
| 4 | Links to a repository on other screens go to the list with the sheet open. In Browse, "Repository details" opens the sheet over the tree, without an address | The sheet belongs to the list; Browse is already about one repository |
| 5 | The route `/repositories/<name>` is gone; an old link falls to the landing page like any unknown path | Asked for; one address per repository |
| 6 | Closing a sheet that holds unsaved changes (Settings, Members) asks first: "Discard unsaved changes?" (`SideSheet dirty`). Escape on the question closes the question only | A click outside must not drop a draft |
| 7 | After Delete the sheet closes: the list reloads, Browse goes back to the picker. After creating a repository, "Open repository" swaps the create sheet for the repository's | |
| 8 | An alert for a failing upstream links to `/repositories?repo=<name>` | The server writes that link |

### Files

| Path | What |
|---|---|
| `web/src/features/repositories/RepoSheet.tsx` | The repository: head, actions, tabs, confirmations |
| `web/src/components/SideSheet.tsx` | `page`, `flush`, `actions`, `dirty` |
| `web/src/features/repositories/SaveBar.tsx`, `SettingsTab.tsx`, `MembersTab.tsx` | A draft reports that it has unsaved changes |
| `web/src/features/repositories/model.ts` | `repoLink` |
| `web/src/features/repositories/ListPage.tsx`, `CreateSheet.tsx`, `web/src/features/browse/BrowsePage.tsx`, `web/src/App.tsx` | Opening the sheet; the route removed |
| `internal/supplychain/findings/overview.go` | The alert's link |
| every screen that links to a repository | `repoLink` |

## Tasks

- [x] Spec
- [x] Sheet frame: width, flush body, actions, unsaved guard
- [x] `RepoSheet` with the page's content; page and route removed
- [x] Links, the create flow, Browse, the alert link
- [x] Docs: 004, 013, 055, 058, 059, README index
- [x] Verification below

## Verification

- `cd web && bun run typecheck && bun test src && bun run build`; `go test ./web/ ./internal/supplychain/...`.
- On the embedded build: a proxy, a hosted and a group repository, every tab, at 1440, 1280 and 400: no sideways scroll in the sheet or the page.
- A link with `tab`, an unknown name, a tab the type does not have.
- A dialog over the sheet (a confirmation, Move, a job): Escape closes the dialog only.
- Unsaved changes: Escape asks; "Discard changes" closes.
- On a repository made for the test: save, set offline, delete; the list shows each.

## Handoff

- Done. The sheet's width, its head and its Overview are as [064](../064-list-actions/spec.md) left them; what was seen at that width is in its handoff.
- Links, on the development server: `?repo=<name>&tab=cleanup` opens on Cleanup; a tab the type lacks (Whitelist on a group) opens Overview; an unknown name shows the server's "repository not found" in the sheet. On the embedded build, a name in a filtered list keeps the filter in its link, and closing returns to the filtered list.
- On the embedded build, on a repository made for the test: Set offline (the head and, after closing, the row show it), a saved setting, Delete from Browse (back to the picker, the repository gone). The create steps end in "Open repository", which leaves one sheet, the new repository's.
- Unsaved changes, on the development server: Escape asks; Escape again closes the question only and the draft stays; "Discard changes" closes the sheet. On the embedded build the delete confirmation over the sheet closes alone on Escape, and a sheet without a draft closes on Escape without a question.
- Switching tabs still drops an unsaved draft without asking, as the page did.
- A link to another repository inside the sheet (a member, a containing group) opens that repository without the list's filters.
- Not seen: the Move dialog and the job dialog over the sheet (the same dialog frame as the confirmations), the alert of a failing upstream (no repository's circuit was open), a role that may not edit.
