# 065: Every list is a data table

Status: Done · Updated: 2026-12-09

## Context

A list was a plain `Table` in a `ListFrame` ([055](../055-frontend-redesign/spec.md), [059](../059-ui-review-2/spec.md)): its columns were fixed and its rows stayed in the order the server sent. The kit's data table sorts by a column, hides and moves columns and pages its rows; every list becomes one.

## Goals / Non-goals

Goals: one part, `DataTable`, for every list with a toolbar: sort, hide and move columns, pages; what a list shows, filters and does stays.

Non-goals: a column of ticks (no list has an action on several rows, [057](../057-ui-review/spec.md) #2); remembering a reader's columns after the page is left; tables without a toolbar (cells of the Overview, a settings group, a whitelist, a component's versions, members, a dialog), which stay a plain `Table`.

## Design

| # | Decision | Why |
|---|---|---|
| 1 | `DataTable` (`web/src/components/DataTable.tsx`) draws a list inside `ListFrame`: it takes the rows the page has already filtered and its columns (`Col`: id, label, the value it sorts by, the cell). Built on `@tanstack/react-table` and, for moving columns, `@dnd-kit`, at the kit's versions | The frame, the search and the filters of a page stay as they are |
| 2 | A column with a value sorts: its head is a button with the direction at its right; a click sorts ascending, the next descending, the next not at all. The value is the raw one (a time, a count of bytes, a severity's rank through `severityOrder`), not the text shown. Text sorts without regard to case and with numbers in order, an empty value last. Nothing is sorted at first: the server's order shows. A column of figures is `right`: its head and its cells are set at the right, the direction at the head's left | A date sorts as a date, a size as a number |
| 3 | The toolbar ends with "Columns", then the list's action ([064](../064-list-actions/spec.md)). The menu hides and shows every column but the one that names the row | |
| 4 | A column moves by dragging its head (a click still sorts) or, with the keyboard, by the grip that shows on focus. The expander and the row's actions stay put | The kit's data table |
| 5 | A list loaded whole pages by 50 rows: the foot's count is "1–50 of 120" and the pager is at its right; a list of one page keeps its count and has no pager. A reload of the rows keeps the page; a new search or filter goes back to the first. The page is not in the address. A list that scrolls in a box of its own (a scanned image's advisories, 480px) has no pages | Short lists look as they did |
| 6 | A list paged by the server (Audit log, Job history, Search) does not sort and keeps its own pager: it would order one page only. It hides and moves columns. Users is searched by the server but arrives whole, so it sorts and pages like the others | |
| 7 | A row's actions are `actions`: the pinned last column of [057](../057-ui-review/spec.md). A row that opens (Risk overview, Malware exposure) is `expand`: a leading 40px column with the chevron and a row under it that spans the visible columns; it stays open through a search. A row that is selected for a pane beside the list (Audit log, Job history) takes its state and its click through `rowProps`; the button for the keyboard is in the cell of the column that cannot be hidden | One place for both |
| 8 | A row that keeps its own state (an intel ecosystem: its upload, its sync and their outcome) is wrapped by `rowWrap`, which holds the state for the row's cells. Such a list has no pages: a row that left the page would lose its state. Its search does take a row away: that row forgets the progress or the outcome it showed, while the load itself goes on and the list reloads after it | |
| 9 | One line to a row: what an action on an intel ecosystem answers ("Sync started", an upload's progress, "Imported") is in the row's "Result" cell, in place of the last load's result, until the ecosystem's load changes (its status, its time or its error) or the page is left. A failure is read in full, so it wraps | The kit's rule; no row is added under another |
| 10 | Intel sources, "Last change": three figures in columns of their own width, added, updated and removed, each behind its sign (+, ~, −). A figure that moved takes its tone (positive, info, danger); a zero is dimmed. The column sorts by their sum | The sign says which figure it is, so the colour is never the only signal; a row that changed stands out |
| 11 | The foot of an `inset` list is ruled below as well as above ([066](../066-list-foot/spec.md) #9) | Nothing under it closes it when it is the last thing in its cell |

Lists:

| List | Sorts | Notes |
|---|---|---|
| Policy rules | yes | |
| Intel sources | yes | `rowWrap`; no pages; the search looks in the ecosystem's name and its status |
| Repositories | yes | its search and selects stay in the address |
| Browse: pick a repository | yes | every repository, in pages |
| Search | no | paged by the server; its toolbar holds "Columns" only |
| A component's advisories | yes | |
| A scanned image's advisories | yes | no pages: scrolls in its box |
| Exceptions | yes | one table for both tabs: sort and columns carry over |
| Risk overview | yes | `expand` |
| Malware exposure | yes | `expand` |
| Users, Roles, Privileges, Scopes | yes | a column that lists names (child roles, privileges, paths, used by) does not sort |
| Schedules | yes | |
| Job history | no | paged by the server; `rowProps` |
| Audit log | no | paged by the server; `fill`, `rowProps` |
| Blob stores, Cleanup policies, My tokens | yes | |

A list that is all of its page's content fills the window ([066](../066-list-foot/spec.md)).

An error of a list that keeps its rows (Users, Audit log, Job history) is an alert above the list, not between its toolbar and its table; under a tab's head the alert's band is ruled below.

## Tasks

- [x] Spec
- [x] `DataTable`; Policy rules and Intel sources
- [x] The lists loaded whole
- [x] The lists that open a row
- [x] The lists paged or searched by the server
- [x] The intel outcome in the "Result" cell
- [x] Intel "Last change" in tones; a rule under an inset list's foot
- [x] The search of Intel sources
- [x] Checks: `compare` (`DataTable.test.ts`), `severityOrder` (`components/model.test.ts`)
- [x] Docs: 055 page rules, 064, README index

## Verification

- `cd web && bun run typecheck && bun test src && bun run build`; `go test ./web/`.
- On the embedded build at 1440 and 400, per list: a head sorts both ways and back; "Columns" hides and shows a column; a head dragged over another swaps them; the row's actions stay at the right; no sideways scroll of the page.

## Handoff

- Done: every list with a toolbar is a `DataTable`; no page builds a `Table` inside a `ListFrame` itself.
- Seen on the embedded build in dark, signed in as an admin. At 1440, on every list of the table above: a head sorts up, down and back to the server's order, and the lists that do not sort have no sort heads; "Columns" hides and shows a column, and the name's column is not in the menu; the row's actions stay last. At 400 no page scrolls sideways.
- Moving a head was seen on Policy rules only (dragged over another, and with its grip and the arrow keys; a second move builds on the first): the other lists share that code.
- Risk overview: a row opens under its repository and stays under it through a sort. Audit log and Job history: the head stays put while the rows scroll, a clicked row is selected and fills the pane.
- Intel sources, with the requests answered by stubs: "Sync started" shows in the row's "Result" cell and no row is added; it stays through a sort and a reload that brings nothing new, and gives way to the load's result once the ecosystem's load time changes. A long failure wraps in the cell (the row grows to 89px at 1440, 109px at 400) without a sideways scroll. An upload's progress in that cell was not seen (it needs a file).
- The pager, on Repositories with 120 rows from a stub: "1–50 of 120", "Page 1 of 3", next and previous move it and stop at the ends; a sort orders across the pages; a filter goes back to the first page. A reload that leaves fewer pages than the current one was not seen.
- A stubbed 500 on Users, Audit log and Job history: the alert is above the list, the rows' frame below it, no sideways scroll. A scanned image's advisories with a filter that matches nothing: the table is left out and the bar closes the block.
- "Last change" shows green and blue figures on the rows the last load changed and dimmed zeros elsewhere (no row had a removal, so the red was not seen). The five inset lists (Intel sources, Risk overview, Exceptions, My tokens, Search) end on one rule under the foot, none doubled.
- The search of Intel sources: "fresh" leaves the four loaded ecosystems and the foot reads "4 of 10 rows" before the source's facts; a search with no match shows "Nothing matches the search" with the foot still at the window's bottom; the field keeps the focus. A row hidden by the search during an upload was not tried.
- Not seen with rows: Malware exposure, My tokens and Scopes were empty on the dev data.
- `bun add` wrote the registry's address into `web/bun.lock`; it was stripped (the lock still installs with `--frozen-lockfile`).
