# 059: UI review round 2

Status: Done · Updated: 2026-12-08

## Context

Twelve requests from a second review of the UI, after [057](../057-ui-review/spec.md) and [058](../058-form-sheets/spec.md). They change row actions, list toolbars and foots, selects, and the layout of Sign in, Settings, Job history, Overview, the create-repository settings and how a repository is opened from a list. Permissions and flows stay; the job list API gains one parameter.

## Goals / Non-goals

Goals: the decisions below, on every screen that has the part.

Non-goals: new Overview data from the API; search in the audit log (it has its own filters); toolbars for tables that sit inside a card, an editor or a dialog.

## Design

### Decisions

| # | Decision | Why |
|---|---|---|
| 1 | A row action is a 24px icon button. Its label is its accessible name and its tooltip. Tones and order stay (057) | The actions column is narrow and the same width on every row |
| 2 | Every list with a toolbar starts it with a search field (`ListSearch`); other filters follow. A list that is loaded whole is filtered in the browser (`useSearch`); Job history, which is paged by the server, sends `q` (`GET /api/v1/jobs?q=`: a substring of the task name, the job type or the error, or the job id). The audit log keeps its own filters. A table inside a card, an editor or a dialog has no toolbar and no search | One place to narrow any list |
| 3 | Sign in follows the kit's login block row for row: the mark, title and a line of text; provider buttons in two columns; the separator; the two fields with placeholders; a row with "Show password" at the left and "Forgot password?" at the right; the 36px button; a closing line. Each part does something real: "Show password" reveals the typed password, "Forgot password?" shows who can reset it, the closing line says how an account is made | The block's layout, without controls for features the gateway does not have |
| 4 | Settings, Outbound connections: the proxy URL, username and password are a row each, the control in the row's right half ([063](../063-settings-cards/spec.md)) | The URL was cut off in a narrower control |
| 5 | The link that names a row (a repository, a job, an entry) is not underlined; it underlines on hover (`rowLink`). Other links in a table keep the hairline | The name column is not a column of rules |
| 6 | Job history: the list at the left, the selected job at the right (status, times, error, log, Cancel), as in the audit log. Below `lg` the job is under the list. A repository's sheet keeps its job dialog; both show the same `JobView` | The list stays in place while jobs are read |
| 7 | A select is the kit's `Select` (a popup of ours), through `SelectBox`, which keeps the shape of the calls: `value`, `onChange(value)`, `Option` children. The browser's own select is no longer used | One look for every control |
| 8 | Overview: the statistics row has a head ("Findings on stored components", the total); each severity tile shows its count and its share of the total as a percentage; the last tile is the affected components | The unit is said once |
| 9 | Repository settings (the create step and the Settings tab) are grouped under headings: Repository, Access, Upstream, Cache, Path filter, Publishing, Signing, Advisories, Package index, Members. Columns follow the width of the form, not of the window: the upstream URL has its own row, then username and password | The step was a run of unlabelled rows with two, three and three columns |
| 10 | A repository's name in the Repositories list, and "Repository details" in Browse, open the repository in a sheet from the right (`RepoSheet`); what it holds is set by [061](../061-repository-sheet/spec.md) | A repository without leaving the list |
| 11 | The sheet frame is `SideSheet` (head, scrolling body, foot); `FormSheet` is a `SideSheet` around a form | One entrance and exit for every sheet |
| 12 | A list's count ("1–4 of 4") is at the left of its foot, before the note; the pager stays at the right. A list filtered in the browser counts its rows there too | The toolbar holds what narrows the list and, at its right, the list's action ([064](../064-list-actions/spec.md)) |

### Files

| Path | What |
|---|---|
| `web/src/components/RowActions.tsx` | Icon buttons with a tooltip |
| `web/src/components/ListFrame.tsx`, `ListSearch.tsx`, `web/src/lib/useSearch.ts` | Count in the foot; the search field; filtering in the browser |
| `web/src/components/ui/select.tsx`, `web/src/components/SelectBox.tsx` | The kit's select; the adapter |
| `web/src/components/SideSheet.tsx`, `FormSheet.tsx` | The sheet frame |
| `web/src/components/panel.tsx` | `rowLink` |
| `web/src/auth/SignInPage.tsx` | The login block's rows |
| `web/src/features/settings/OutboundSection.tsx` | Proxy rows |
| `web/src/features/tasks/JobsSection.tsx`, `JobView.tsx`, `JobDialog.tsx` | Two columns; the shared job view |
| `internal/platform/task/admin.go`, `internal/api/tasks.go`, `internal/api/openapi.json` | `q` on the job list |
| `web/src/features/overview/OverviewPage.tsx` | Statistics row |
| `web/src/features/repositories/SettingsForm.tsx`, `DraftFields.tsx` | Groups |
| `web/src/features/repositories/RepoSheet.tsx`, `ListPage.tsx`, `web/src/features/browse/BrowsePage.tsx` | The repository sheet |
| every screen with a list, a select or row actions | The parts above |

## Tasks

- [x] Spec
- [x] 12: count in the foot
- [x] 1: icon row actions
- [x] 7: select
- [x] 11: sheet frame
- [x] 2: search in every list toolbar; `q` on the job list
- [x] 5: row links
- [x] 3: Sign in
- [x] 4: proxy rows
- [x] 6: Job history in two columns
- [x] 8: Overview statistics
- [x] 9: repository settings groups
- [x] 10: repository sheet (Repositories, Browse)
- [x] Docs: 055, 057, 058, README index
- [x] Verification below

## Verification

- `cd web && bun run typecheck && bun test src && bun run build`; `go test ./web/ ./internal/platform/task/ ./internal/api/`.
- These find nothing under `web/src`: `NativeSelect`, `zoom-in`, `zoom-out`.
- On the embedded build, every route: no page overflow, one line under the last row, the count at the foot's left.
- Select: an option with an empty value; a popup inside a sheet and inside a dialog; "Add member" returns to its prompt; a required select stops the form; a read-only repository Settings tab cannot change one.
- Row actions: each has an accessible name and a tooltip; the column stays pinned.
- Job history at 1280 and 1440: no sideways scroll beside the job; a search reaches the server and resets the page.
- A form sheet's entrance, exit and foot are as in 058.

## Handoff

- Done. Seen on the development server against the dev gateway at 1440x900, in dark unless said. On the embedded build: the Repositories list (a select, the count, the copy button), a form sheet (its starting offset on first paint and its resting place; the travel was not timed, the pane was throttled), Sign in, the job pane, Exceptions and a component's Advisories tab.
- The routes of the sidebar, Search and a component page: no page overflow; no browser select left; lists with a toolbar start it with the search field and end with the count ("8 rows", "2 of 8 rows", "1–15 of 15"). One line under the last row (the foot's rule overlaps the row's).
- Row actions: 24px icon buttons, each with its label as accessible name; the tooltip was seen on hover ("Delete"). The move buttons of group members keep their own names. "Copy" beside a repository's URL in the list and in a repository's sheet is an icon button too (`CopyButton icon`); elsewhere it keeps its label.
- Select: an empty value shows its option ("All formats"); the popup opens above a sheet (create repository) and above a dialog (move repository); "Add member" adds and returns to its prompt; a required select stops the move form with the browser's message; signed in with a read-only role, the path filter select of a repository's Settings tab is disabled and does not open.
- Job history: 50 rows scroll under a fixed head beside the job (384px at 1440 and at 1280), no sideways scroll at either width. Typing in the search keeps the focus, sends `q`, and clears the selected job. `Jobs` is tested in `internal/platform/task`: text in the type and the error, ignoring case; an id; "%" as text.
- Sign in (light and dark at 1440; dark at 400, where the providers stack and nothing overflows): two provider buttons side by side, placeholders in both fields, "Show password" switches the field's type, "Forgot password?" shows its answer, the closing line under the button.
- Settings: the proxy URL is 832px wide; username and password share a row. This is a reading of "not reasonable": if a browser fills the gateway's own sign-in into these two fields, that was not seen here and is not known to be fixed.
- Overview (seen in light): the head with the total, then six tiles with a percentage each and "affected" on the last.
- Repository settings: groups Repository, Access, Upstream, Cache, Path filter in the create sheet; Access, Upstream, Cache, Path filter in one cell of a repository's Settings tab. Hosted, signed and OS-package formats were not opened.
- Not given a search: tables inside a card, an editor or a dialog (Overview cells, intel ecosystems, a component's versions, settings groups, group members, whitelist, a cleanup preview, a channel's deliveries), the audit log, and the search results. The repositories of Risk overview and the tokens of My tokens are a list frame inside their cell: the search in its toolbar, the count in its foot. Users are searched by the server, as before.
- A list filtered in the browser counts rows; a list paged by the server by cursor (jobs, audit) has no total and shows none.
- `SelectBox` reads its `Option` children once per render to build the items; an option's value must be a string. When updating `ui/select.tsx` from the kit, keep the line marked "Ours (spec 056)".
- The browse picker's own toolbar has no count.
- A row's name link is marked where it is written (`rowLink`), also the repository in the first cell of an exception; a repository named in a later cell keeps the hairline.
- Not opened: the image scan panel (its findings got the search), the job dialog of a repository (it shows the same `JobView`), a list's "Nothing matches the search" line.
