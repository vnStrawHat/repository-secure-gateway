# 066: A list's foot at the window's bottom; the audit action as a select

Status: Done · Updated: 2026-12-09

## Context

Audit log and Tasks are as tall as the window ([057](../057-ui-review/spec.md) #7): the foot of their list, with its count and pager, is always at the bottom. On the other pages that end with a list the foot followed the last row, so it moved with every search and, on a long list, was below the fold. The sidebar's two lines, under its name and above its last row, did not meet the page's: the one was a pixel under the header's, the other four above the foot's.

The audit log's action filter was a text field that took a prefix: the reader had to know the names of the actions.

## Goals / Non-goals

Goals: every page that ends with a list is as tall as the window; the sidebar's lines continue the page's; the audit log's action is picked from the actions the log holds.

Non-goals: bounding a component's page, whose lists follow other content: the page scrolls, and the foot of its advisories is at the window's bottom only while the list is shorter than the window; below `lg` nothing is pinned, as in 057.

## Design

| # | Decision | Why |
|---|---|---|
| 1 | A page whose content is one list is a `Fill` around a `DataTable fill`: Repositories, Browse (the repository picker), Policy rules, Exceptions, Malware exposure, Access (each tab), Blob stores, Cleanup policies, My tokens. From `lg` up the title, the tabs, the toolbar, the table head and the foot stay put and the rows scroll | One rule for every list page; the count and the pager are always in view |
| 2 | The repository picker's foot counts its rows | A pinned foot with nothing in it is an empty bar |
| 3 | `GET /api/v1/audit/actions` (system:audit:read) answers the distinct actions of the log, sorted. It walks the `(action, ts)` index one action at a time | The log holds every blocked download; a scan of it per page view would grow with the log |
| 4 | `SearchSelect` (`web/src/components/SearchSelect.tsx`): a 28px trigger that shows the value, and a popup whose first row is a search field over the choices; the first choice stands for no value | The kit's combobox with its field inside the popup |
| 5 | The audit log's action filter is a `SearchSelect`: "All actions", then the actions. It sends the action picked; the API still matches a prefix. An action in the address that the log does not hold (an older link with a prefix) is shown and applied as it is | A reader picks from what was recorded |
| 6 | A change of an audit filter keeps the list mounted: the cursor goes back to the newest page by its key (`useCursor`), as in Job history. An entry that is selected stays selected while the new result still holds it | The list was remounted on every change, so a filter field lost its focus after each letter and the columns went back to their defaults |
| 7 | A turn of `DataTable`'s own page scrolls the rows back to the first | In a filled list the rows scroll in the table's container, which kept its place |
| 8 | A page with content above or beside its list fills the window too: Risk overview (the totals stay, the repositories scroll), Search (the form stays; the filters and the results scroll each in its cell) Intel sources, and the advisories of Browse's Overview ([068](../068-browse-component/spec.md) #2), under their chart. `Panel`, `Cells` and `Cell` take `fill`, which bounds them so a `DataTable fill` scrolls inside the cell. Intel's sources share the height, none under 256px: one fills the window, two halve it, and with more the panel scrolls | The same foot on every list page |
| 9 | The foot of an `inset` list is 41px: its rule below is a pixel of its own, so its rule above is at the same height as a framed list's | Two kinds of list, one line across the window |
| 10 | The sidebar's head is 47px over its separator, which is the header's 48th pixel; its last band (the collapse button) is 40px under its separator, which is at the height of the upper rule of a foot at the window's bottom. Open and on the rail | The page's lines run on through the sidebar |

Files:

| Path | What |
|---|---|
| `web/src/components/ui/combobox.tsx` | The kit's combobox |
| `web/src/components/SearchSelect.tsx` | The select with a search field |
| `internal/security/audit/query.go` | `Actions` |
| `internal/api/tasks.go`, `api.go`, `openapi.json` | The route |

## Tasks

- [x] Spec
- [x] The list pages fill the window
- [x] `GET /api/v1/audit/actions`
- [x] The action select; the audit list no longer remounts on a filter
- [x] Risk overview, Intel sources and Search fill the window
- [x] The sidebar's lines meet the page's
- [x] Docs: 021, 055, 057, 065, README index

## Verification

- `cd web && bun run typecheck && bun test src && bun run build`; `go build ./... && go test ./internal/api/ ./internal/security/audit/ ./web/`.
- On the embedded build at 1440x900, per page of decision 1: the document is as tall as the window and the foot is at its bottom, with rows and without; with more rows than fit, the rows scroll under the head. At 400 the page scrolls as a whole and not sideways.
- Audit log: the select opens on its search field, typing narrows the actions, picking one filters the list and puts it in the address; "All actions" clears it.

## Handoff

- Done.
- Seen on the embedded build in dark at 1440x900, signed in as an admin. Every page of decision 1 (Access on its four tabs, Exceptions on both): the document is 900px, the foot ends at the window's bottom, with rows and with none. Repositories with 120 rows from a stub: the rows scroll under the head, the foot shows "1–50 of 120" and the pager; the next page starts at its first row, the rows scrolled back to the top. A stubbed 500 on Policy rules: the alert sits between the title and the list, the foot stays at the bottom. A head dragged over another on Blob stores, whose head is sticky, moves the column. At 400 the pages scroll as a whole and not sideways.
- My tokens keeps its cell (`Panel`, `Cells`, `Cell` with `fill`).
- Risk overview, Intel sources and Search at 1440x900: the document is 900px and the foot is at the bottom. Risk overview at 1440x600: the rows scroll in the 198px left to them. Search before a query shows its hint in the filled panel. Intel sources with two, three and five sources from a stub: two halve the window, three and five are 256px each and the panel scrolls.
- Measured on eight pages (plain and inset lists): the header's rule and the sidebar's upper separator are both at 47–48px; the upper rule of the foot and the sidebar's lower separator are both at 859–860px of 900. The same with the sidebar on its rail.
- Audit log: the select opens with the caret in its search field and 50 actions under "All actions"; "user.cr" leaves `user.create`, Enter picks it, the popup closes, the address holds `action=user.create` and every row shown is that action. An older link with `action=user.` shows "user." in the trigger and lists the four `user.` actions. Two letters typed in Actor one after the other both land and the field keeps the focus. After "Older", a new filter is back at the newest page. "All actions" clears the filter and the address. From the keyboard: Tab reaches the trigger, Enter or Space opens it on the search field, Escape closes it and puts the focus back on the trigger, and it opens again with the whole list; a search with no match reads "Nothing matches"; picking the action already picked keeps it.
- `go test ./internal/api/` covers the route (each action once, sorted).
