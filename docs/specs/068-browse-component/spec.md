# 068: Browse shows the component beside the tree

Status: Done · Updated: 2026-12-09

## Context

In Browse a selected package, version or file showed the node's own facts, and a button, "Open component", opened the component (its versions, their decisions, its advisories) in a sheet over the tree ([064](../064-list-actions/spec.md)). What one browses for was a click away.

## Goals / Non-goals

Goals: the component of the selected node is in the detail column, without a button; the tree stays in view beside it; the tree and the column select the same node.

Non-goals: the component page and the links to it; what a node's facts are.

## Design

| # | Decision | Why |
|---|---|---|
| 1 | The detail column of a node that belongs to a package (a name, a version, a file of one) is a band, then tabs. The band is as tall as the tree's filter bar and on its line: "Component", the package's name, and "Add exception" at the right. The tabs are Overview, Versions and Files. The band and the tabs stay; a tab's content scrolls. A tab has no head of its own ([062](../062-tab-heads/spec.md)): each of its columns is a titled cell | One place for a package, whichever of its nodes is selected |
| 2 | Overview is two columns. Left: "Information", the package (its name, the latest allowed version, its counts), then "Repository", the repository being browsed (name, format, type, state, blob store, whitelist, anonymous access, a group's members; never an upstream address). Right, where the format has advisories: "Advisories by month" (3), then the package's advisories as a list of seven columns whose ids open a sheet ([070](../070-browse-decisions/spec.md)); from `lg` up and in two columns the list ends at the bottom of the column, its head and its foot stay and its rows scroll ([066](../066-list-foot/spec.md) #8); the columns are never under 496px, the chart and 256px of list, so in a shorter window the tab scrolls. Other formats have the left column only | What the package is, where it lives, what is known against it |
| 3 | "Advisories by month" is twelve bars, the months of one year by the advisories' publication date (in the browser's time zone, like the dates of the list), each stacked by severity, the worst at the baseline, in the severity colours of Risk overview (`severityFills`, one map for both). It opens on the latest year that has an advisory; two buttons step through the years that have any. Under it a legend of the severities; a month shows its counts on hover and focus; advisories without a date are counted in a note. It is drawn with the page's own elements, without a chart library | Dates run over years, so one fixed year would be empty for most packages; twelve bars need no dependency |
| 4 | Versions is three columns: "Versions" (the version and its decision), "Information" (the picked version's facts) and "Status" (its decision and why, without the next step); with no version picked the newest stored one is ([070](../070-browse-decisions/spec.md)). A Docker tag's image scan is a row under them. Files is two: "Files" (the picked version's), then the picked file's details ([069](../069-file-details/spec.md)); without a version, a line that asks for one | Each level's facts beside its list |
| 5 | The columns follow the column's own width, by container queries: side by side from 576px, Versions' "Information" and "Status" side by side from 768px, stacked below. Side by side and from `lg`, where the tab is what scrolls, the shorter columns stay in view while the list beside them scrolls; one taller than the tab shows its end only at the list's end | Browse's column is 479px to 815px on common windows; a picked row far down a list must not leave its facts behind |
| 6 | The selection is one, in the address, for both sides. A name, a version or a file picked in the tree opens Overview, Versions or Files (`levelTab`). The package's name in the band, a version under Versions and a file under Files select that node in the tree: its branch opens and its line comes into view in the tree's own box, as the picked row does at the right. A pick at the right keeps its tab; a tab chosen by hand is `tab` in the address and only changes the view; an unknown `tab` is the selection's own | Either side leads; the other follows |
| 7 | A namespace, and a file that belongs to no package, have the same band ("Namespace" or "File" and the name) over their facts, without tabs | Nothing else to show |
| 8 | The component loads once per package: picking another version or file of it reloads only that node's facts. While it loads or when it fails the tabs are there, the failure as a message above them: the selection's facts and files do not hang on it | A pick does not blank the column |
| 9 | There is no "Open component" and no component sheet; `SideSheet` has no 1024px width | Nothing opens it |
| 10 | A repository's Browse is a `Fill` page ([066](../066-list-foot/spec.md)): from `lg` it is as tall as the window, and the tree and a tab's content each scroll in their cell. Below `lg` the tree is a box of its own height above the details, and the page scrolls. The tree scrolls in the kit's scroll area (`web/src/components/ui/scroll-area.tsx`): its bar is drawn over the tree's right edge and takes no width from the rows | The detail column is now often taller than the window; a page that scrolled would take the tree away |
| 11 | The tree is 352px wide from `lg` and 432px from `xl`; a version's row carries its decision ([070](../070-browse-decisions/spec.md)) | The detail column keeps the widths its columns step at |
| 12 | The component page keeps its own layout: Versions (with the reason) and Advisories as tabs. It shares the pieces with Browse: the decision panel (here with its next step), the image scan, the advisories list (here with all its columns) | Its links from other screens are not Browse's |

Files: `web/src/features/browse/BrowsePage.tsx`, `Tree.tsx`, `NodePane.tsx`, `ComponentTabs.tsx`, `model.ts`; `web/src/features/risk/SeverityMonths.tsx`, `SeverityBar.tsx`, `model.ts`; `web/src/features/components/ComponentPage.tsx`, `WhyPanel.tsx`; `web/src/lib/reveal.ts`; `web/src/features/components/ComponentPage.tsx`; `web/src/components/SideSheet.tsx`.

## Tasks

- [x] Spec
- [x] The sheet deleted; the tree and the details scroll apart
- [x] The band; one selection for both sides; the tree follows
- [x] Overview, Versions and Files in columns
- [x] Advisories by month
- [x] Docs: 004, 064, README index
- [x] Verification below

## Verification

- `cd web && bun run typecheck && bun test src && bun run build`; `go test ./web/`.
- On the embedded build at 1440, 1280, 1024 and 400, on a proxy, a group and a Docker repository: the band's rule on the filter bar's; each tab's columns side by side or stacked by the column's width, no sideways scroll of the page.
- A name, a version and a file picked in the tree open Overview, Versions and Files with the node picked there; the band's name, a version and a file picked at the right select the node in the tree, from a closed branch too.
- The chart: the bars of a year sum to the advisories published in it; the year steps; dark and light.
- One request for the component across the picks of one package. A namespace: the band and its facts. The component failing: the message above the tabs.
- The component page: Versions and Advisories, the reason column, the split at 1440.

## Handoff

- Done. Seen on the embedded build in dark, signed in as an admin; the chart in light too.
- At 1440 the column is 783px and Overview is 288px and 494px; the widths of Versions and Files are in [070](../070-browse-decisions/spec.md). At 1280: two columns everywhere, Versions' "Information" over "Status". At 1024 and 400 everything stacks. No sideways scroll of the page; the band and the filter bar end on one line.
- The tree in the kit's scroll area: at 1440x900 its bar is the 10px at the tree's right edge, over the rows' own 16px of padding (a count ends 6px before it), the thumb in the border's colour in dark and in light; no native bar is left in the tree. On a fresh load, with no resize and no scroll, the thumb is the box's share of the tree (309px of 723 for 1688px of rows) and shrinks as branches open (285px for 1828px): the content part added to the kit's file is what follows the tree's size. A filter that leaves two rows takes the bar away. The tree is never wider than its box. A package picked by its address deep in the tree is brought to the middle of the box. At 1024 the same; at 400 the tree is a box of the window's height less 12rem above the details. Not seen: a drag of the thumb; the wheel and the keys (the box was scrolled by script; while it scrolls the box has `tabindex` 0); a name long enough to be cut short.
- Overview's list of advisories, `log4j-core` in a group, at 1440: at 900 high the foot ends at the window's bottom and nothing scrolls; at 768 the nine rows scroll in 223px under a head that stays, the chart and the foot in place; at 600 the columns are 496px and the tab scrolls, the rule between them to the bottom. A filter with no match and a package without advisories keep the foot at the bottom. At 1024 and 400, in one column, the foot follows the rows. The component page's Advisories: the foot at the window's bottom at 900 high, at the page's end at 500. Not seen: a list longer than a page of rows (the pager); a left column taller than 496px (a group of many members) in a window under about 770px high; 1280 wide; the light theme.
- Overview on a proxy: "Repository" (name, format, type, state, blob store, whitelist, anonymous access), "Information" (package, latest allowed, versions, files, size), the chart, the list with "Published". A group has "Members" in place of the blob store. A package without advisories has the list's empty line and no chart. Docker has the left column only.
- The chart on a package of nine advisories: 2026 opens with April at 4; 2025 has December at 1, 2022 January at 1, 2021 December at 3 (two critical under one high); the sum is the list's nine; "Earlier year" stops at 2021. A month's button names its counts; the tooltip shows them on hover and on focus ("April 2026", "Medium 4").
- Versions: two columns in the table ("Tag" for Docker); a group's member is "Served by" in "Information", and the version is checked once, in that member, after the component has loaded. With the window 520px high and 14 versions, "Information" stays at the tab's top while the list scrolls. A Docker tag has "Image scan" under the three columns.
- Files: a file picked in either side is picked in both, with its details beside the list.
- Both ways of selecting, the band's name, and one request for the component across them, as before. `tab=info` or `tab=advisories` in an old address opens the selection's own tab.
- The component answering 500: the message between the band and the tabs; Versions says the versions could not be loaded and still shows the picked version's facts and decision; Files and its facts are whole.
- At 400 a version picked in the column leaves the page where it was.
- The component page: Versions (with the reason) and Advisories (now with "Published"), `tab=advisories` in the address, the split at 1440. Risk overview's bar is unchanged.
- The palette validator of the chart guide, run on the six fills as a categorical palette, fails them on both surfaces: the neighbours "Malicious" and "Critical" are 9.5 apart in dark and 7.8 in light where 15 is asked, and the grey of "Unknown" is under the chroma floor by intent. They are the severity scale of [056](../056-ui-identity/spec.md), used as it is; the legend, the counts by name in each month's label and tooltip, and the list carry what colour alone does not.
- What a selection loads: the component once per package, the selected node's facts, the picked version's policy check and, for a Docker tag, its scan report, all by GET. The scan report queues a scan for an image that has none, once per image, as the component page does.
- Not seen: a month's focus ring; a file of no package; advisories without a date (the note); a malicious advisory in the chart; a role that may only read (no "Add exception"); a version with more than 100 files; a node past the tree's "Show more", which the tree cannot bring into view until it is loaded.
