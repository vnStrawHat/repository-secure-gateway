# 070: Browse: a version's decision in the tree; an advisory in a sheet

Status: Done · Updated: 2026-12-09

## Context

In Browse ([068](../068-browse-component/spec.md)) the tree named a version and its number of files, but not whether a client may have it: that showed only after the version was picked. The Versions tab opened empty beside its list until a row was picked, and its "Status" column ended in advice that the band's "Add exception" already covers. The advisories list in Overview carried nine columns in half the detail column, and an advisory's summary was a cut line.

## Goals / Non-goals

Goals: a version's decision readable in the tree; the Versions tab never without a version while one is stored; the advisories list down to the columns that sort and compare, with the rest in a sheet; a little more room for the tree and for the files of a version.

Non-goals: an advisory's description and references (the intel data keeps the summary, the severity, the aliases and the affected versions); the versions an advisory names one by one, which can be hundreds (their number is shown); the component page ([068](../068-browse-component/spec.md) #12), which keeps its tabs, its columns and the next step under a decision.

## Design

| # | Decision | Why |
|---|---|---|
| 1 | `GET .../tree` gives each version node `action`: the decision a client gets for that version in the repository that holds it, by the same check as `GET .../components`. A raw file's version has none (no policy applies to it), nor a Docker tag (a pull also answers to the image's scan, shown with the tag in the Versions tab) | One answer in the tree and in the Versions tab, and no badge that a pull could contradict |
| 2 | A version's row in the tree ends with its decision as a badge ("Allowed", "Warn", "Blocked"), then its number of files. In a group the row no longer names the member that holds the version: that is "Served by" in the version's "Information" | Whether a version may be had is the first thing asked of it; the member is a detail |
| 3 | The tree is 352px from `lg` and 432px from `xl`. At 1440 the detail column keeps the 768px its three columns need, at 1280 the 576px of two | Room for the badge; the detail column's steps hold |
| 4 | On the Versions tab with no version picked, the newest stored version is picked: on a click of the tab, and on an address that names the tab | The tab's two other columns are about one version |
| 5 | Browse's "Status" ends with the reasons and the advisories of the version; the next step is not shown there | The band has "Add exception"; the newest allowed version is in Overview |
| 6 | Overview's left column is "Information", then "Repository" | The package first, then where it lives |
| 7 | Overview's advisories list has seven columns: Advisory, Aliases, Severity, CVSS, Fix, Published, Stored versions affected. The advisory's id is a button that opens a sheet from the right with what is known of it, as a panel of three titled cells: "Summary", in full; "Details" (kind, severity, CVSS, when it was published, its aliases, the versions it affects as constraints such as ">= 3.0.0, < 3.0.2", or, when it has no range, the number of versions it names one by one; and the versions that fix it, "Available" when the data has a fix but names no version); "Stored versions affected", each with its decision and a link that picks it. Inside a cell the rows have no rule between them | A list to scan; the words in a place that has room |
| 8 | The Files tab's list is 352px wide once the detail column is 768px, 288px below | Long file names; the details keep 300px for the head's buttons at 1280 |
| 9 | `GET .../components` gives each advisory `ranges` (`introduced`, and `fixed`, `last_affected` or `limit`) and `listed`, the number of versions it names one by one. They are the entries a version is matched against, read where the decision looks them up for the member that holds it; a range's events are read in the order of the match, equal stretches of several entries count once, and the oldest comes first | The sheet says what the match rests on |

Files: `internal/repository/browse/tree.go`; `internal/supplychain/policy/engine.go`; `internal/api/components.go`, `components_ranges_test.go`; `internal/api/search.go`, `search_test.go`, `openapi.json`; `web/src/features/browse/BrowsePage.tsx`, `Tree.tsx`, `ComponentTabs.tsx`, `AdvisorySheet.tsx`; `web/src/features/components/ComponentPage.tsx`, `WhyPanel.tsx`, `model.ts`; `web/src/api/types.ts`.

## Tasks

- [x] Spec
- [x] `/tree`: a version's `action`, its test
- [x] The tree's badge; the widths
- [x] Versions: the newest picked; no next step
- [x] Overview: the order, the seven columns, the sheet
- [x] Docs: 022, 068, README index
- [x] Verification below

## Verification

- `go build ./... && go test ./internal/api/ ./web/`; `cd web && bun run typecheck && bun test src && bun run build`.
- `/components`: an advisory with two stretches in one range whose events are out of order, one repeated by a second entry, an open one, and two named versions (`TestComponentAdvisoryRanges`).
- `/tree` against `/components`: the same action for each version, directly and through a group, with a blocked version.
- On the embedded build at 1440, 1280, 1024 and 400: the tree's badges; three columns of Versions at 1440 and two at 1280; the head of "File info" whole; no sideways scroll.
- Versions by a click and by address picks the newest version, with one policy check.
- The sheet by mouse and by keyboard; Esc closes it and the focus returns to the advisory.

## Handoff

- The tree at 1440 is 432px and the detail column 783px: Versions keeps three columns (240, 256, 270px). At 1280 the detail column is 623px: Versions is two columns, Files 288px beside 319px with the head of "File info" whole. At 1440 Files is 352px beside 415px. At 1024 the tree is 352px and the tabs stack; at 400 everything stacks. No sideways scroll at any of them, and no tree row overflows.
- A version's row reads its badge, then its files: "2.14.1", "Blocked", "4"; "2.24.3" reads "Allowed"; through a group the same, without the member. At 1024 the row fits.
- Versions by a click and by an address with `tab=versions` picked 2.24.3, the newest stored, with one policy check; the tree's selection followed.
- "Status" of the blocked 2.14.1 ends with "Advisories for this version"; the component page still shows the next step.
- Overview: "Information" over "Repository"; the list's heads in order are Advisory, Aliases, Severity, CVSS, Fix, Published, Stored versions affected. The sheet opened from the keyboard (512px: "Summary" 84px tall, "Details" 303px, "Stored versions affected" with "2.14.1" and "Blocked" taking the rest), closed on Esc, and the focus was back on the advisory's id. For GHSA-jfh8-c2jp-5v3q of `log4j-core` it reads three stretches, oldest first (">= 2.0-beta9, < 2.3.1", ">= 2.4, < 2.12.2", ">= 2.13.0, < 2.15.0"), and "Fixed in" 2.3.1, 2.12.2, 2.15.0; in a 400px window it is as wide as the window and no row runs out.
- The check runs once per version row of a tree page (at most 100), as the component view runs it once per stored version. A failing check now fails the listing of a package's versions, which did not depend on the policy before.
- A Docker tag and a raw file have no badge: `demo/alpine`'s tag reads its count alone.
- A version picked in the sheet closed it and opened Versions on that version; the page scrolled and took clicks after. The tree's badges read the same in the light theme, on the selected row too.
- Not seen: a "Warn" badge in the tree; an advisory without a summary; one with named versions only, with an open stretch or with a last affected version (the constraint text is tested); an OS package's advisory.
