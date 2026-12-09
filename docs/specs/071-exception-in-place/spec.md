# 071: "Add exception" opens its form where it is asked

Status: Done · Updated: 2026-12-09

## Context

"Add exception" on a component, in Browse ([068](../068-browse-component/spec.md)) and on the component page, was a link: it left for the Exceptions screen, which opened the form prefilled ([058](../058-form-sheets/spec.md)). The person lost the package they were looking at, and after saving stood on a list of every exception instead of the decision they had just changed.

## Goals / Non-goals

Goals: the form opens as a sheet over the screen that asked for it; after saving, that screen shows the new decisions.

Non-goals: the Exceptions screen, which keeps its own "Add exception" and still opens the form from an address that carries a prefill.

## Design

| # | Decision | Why |
|---|---|---|
| 1 | "Add exception" in Browse's band, in the component page's header and under a blocked version's decision there is a button that opens the exception sheet in place, prefilled: the format, the package, and the picked version where there is one | The package stays in view |
| 2 | The repository prefilled is the one whose decision the exception changes: the repository that holds the picked version, else the one that holds the newest stored version: in a group that is a member, never the group, where the package has a stored version | A decision is made for the repository that holds the version; an exception for a group would cover none |
| 3 | After a save the sheet closes and the screen reloads what the exception may have changed: in Browse the tree and the detail column, on the component page the versions and the picked version's decision | The badge beside the form's result is the proof it worked |
| 4 | Cancel, Escape and the close button leave the screen as it was | |

Files: `web/src/features/policy/ExceptionDialog.tsx`, `model.ts`, `model.test.ts`; `web/src/features/browse/BrowsePage.tsx`, `NodePane.tsx`, `ComponentTabs.tsx`; `web/src/features/components/ComponentPage.tsx`, `WhyPanel.tsx`.

## Tasks

- [x] Spec
- [x] The sheet in place, in the three places
- [x] Docs: 058, README index
- [x] Verification below

## Verification

- `cd web && bun run typecheck && bun test src && bun run build`; `go test ./web/`.
- On the embedded build: the button opens the sheet over Browse with the address unchanged; the prefill names the member, the format, the package and the picked version; Escape closes it.
- An exception saved for a blocked version: the sheet closes, the version reads "Allowed" in the tree, in the Versions tab and in "Status"; the exception is deleted afterwards.

## Handoff

- Browse, `log4j-core` 2.14.1 seen through a group: "Add exception" opened the sheet over the page with the address unchanged, prefilled with the member (`maven-central`), Maven, the package and 2.14.1.
- A saved exception closed the sheet and, on the same address, turned 2.14.1 to "Allowed" in the tree, in the Versions list and in "Status", whose rules step read "Exception" with the reason. The exception was deleted afterwards and the version is blocked again.
- The component page: "Add exception for 2.14.1" under the blocked decision opened the same sheet with the same prefill, on the page's own address.
- With no version picked in the group, the sheet named the member that holds the newest version and left Versions empty; Escape closed it on the same address.
- No screen writes the prefill into an address any more; the Exceptions screen still reads one.
- Not seen: the component page's header button and a save from that page (the same sheet and reload as its decision's button); a package of a hosted or proxy repository browsed directly; a package with no stored version; Cancel and the close button.
