# 055: Frontend redesign on Quadra shadcn

Status: Done · Updated: 2026-12-08

## Context

The UI ([004](../004-ui-ux-design/spec.md), built in 013 and later specs) moves to the Quadra shadcn kit (`github.com/vnStrawHat/quadra-shadcn`): its primitives, theme and default app layout. Screens, routes, API calls, permissions and copy stay; the look, the layout and the component library change.

## Goals / Non-goals

Goals:
- Every screen uses the kit's default layout and style.
- One component library: the kit's primitives on Base UI. The previous primitives and their library are removed.
- No behaviour change: same routes and URLs, same query parameters, same permission checks, same API calls.

Non-goals: new screens or features, client-side sorting, a settings search, charts, i18n.

## Design

### Decisions

| # | Decision | Why |
|---|---|---|
| 1 | Primitives are copied from the kit into `web/src/components/ui` (copy-and-own). `components.json` names the registry `@quadra-shadcn` for later additions | The kit's install model |
| 2 | Theme tokens and the radius ladder are the kit's, light and dark, in `web/src/styles/theme.css`; the accent, the component radii and the motion defaults are set by [056](../056-ui-identity/spec.md). Dark stays the default; the `dark` class on `<html>` selects it | One mechanism, the kit's |
| 3 | Fonts stay Inter and JetBrains Mono, bundled. Nothing loads from another origin | The UI's CSP allows `'self'` only; air-gapped installs |
| 4 | The shell is the kit's frame: a 224px sidebar that collapses to a 48px rail, a 48px header with the breadcrumb, pages edge to edge | The kit's default layout |
| 5 | A status is a badge with a dot and a label, tinted in the colour of its tone; `severe` (malicious) is filled red. The tones are in [057](../057-ui-review/spec.md) | A state is told apart at a glance, never by colour alone |
| 6 | A component stays a routed page: its URL is shared and bookmarked. A repository opens in a sheet over the Repositories list, with an address of its own ([061](../061-repository-sheet/spec.md)) | Both can be linked to |
| 7 | Lists keep their data flow (filters in the URL, server or cursor paging) inside the kit's list frame. No client-side table library | Lists are paged by the server; sorting is not offered |
| 8 | Settings: one group to a page as line tabs, a centred column, and one Save in the page title that saves every form that changed; a group with unsaved changes is marked on its tab. A tab is its head and joined cards ([063](../063-settings-cards/spec.md)) | Room beside a form; one Save |
| 9 | A select is the kit's `Select` through `SelectBox` (059) | One look for every control |
| 10 | Kept from 004: the status vocabulary and its labels, every flow, the scale rules, write-only secrets |  |

### Navigation

```
Overview                                   (policy:read)
Artifacts        Search · Browse · Repositories
Security         Intel sources · Policy rules · Exceptions · Risk overview · Malware exposure
Administration   Access · Settings · Tasks · Audit log · Blob stores · Cleanup policies · API reference
User row (foot)  My tokens · Change password · Sign out
```

Items and sections a user cannot use are hidden, in the open sidebar and on the rail. On a phone-sized page the sidebar is a sheet opened from the header; picking a page closes it. The header holds the breadcrumb (home, then the page; a detail page adds its own crumbs) and, at the right, the component search and the theme switch.

### Files

| Path | What |
|---|---|
| `web/src/components/ui/*` | The kit's primitives, unchanged where possible |
| `web/src/styles/theme.css` | Tokens, radius ladder, state variants, base rules |
| `web/src/layout/Shell.tsx`, `Sidebar.tsx` | The frame: sidebar, header, breadcrumb, page slot |
| `web/src/components/panel.tsx` | Page parts: `Panel`, `Cells`, `Cell`, `Stat`, `figure`, `textLink`, `Facts`, `Fill` |
| `web/src/components/PageHeader.tsx` | The page title (title, one line of facts, actions) and the page's breadcrumb |
| `web/src/components/ListFrame.tsx` | The list frame: search and filter bar, table, foot with the count and the pager |
| `web/src/components/DataTable.tsx` | A list in that frame: heads that sort and move, the "Columns" menu, pages ([065](../065-data-table/spec.md)) |
| `web/src/components/StatusBadge.tsx` | Status badge (decision 5) |
| `web/src/features/settings/SettingsPage.tsx`, `parts.tsx` | Settings layout, `SettingRow`, and the one Save |
| `web/THIRD-PARTY-NOTICES.md` | Licence notice for the copied components |
| `.claude/launch.json` | Starts the UI dev server (`bun run dev` in `web/`, port 5173) for a browser preview |

### Page rules

Every screen is built from these parts. A page never sets its own outer padding, rounded cards or shadows.

| Screen kind | Structure |
|---|---|
| Any page | `<PageHeader title description actions crumbs />`, then one of the bodies below. The action of a list (create, refresh) is in the list's toolbar, not in the title ([064](../064-list-actions/spec.md)). An `Alert` placed directly in the page gets its margins from the shell |
| Overview or detail | `<Panel>` holding `<Cells cols>` rows of `<Cell title note action>`; the last row grows. Statistics are `<Stat>` |
| List | `<DataTable rows columns rowId bar={<ListSearch … />, filters} action={the list's action} actions={a row's `RowAction`s} count={…}>` ([065](../065-data-table/spec.md)): a `ListFrame` whose heads sort and move, with a "Columns" menu and pages of 50; the count is at the foot's left; the name link is `rowLink` (059). A page that ends with the list wraps it in `<Fill>` and gives it `fill` (inside a cell: `fill` on `Panel`, `Cells` and `Cell` too): the bars stay put and the rows scroll (057, [066](../066-list-foot/spec.md)). A table without a toolbar is a plain `<Table>` |
| Tabbed detail | `PageHeader`, then `<Tabs>` with a line `TabsList` ruled below (`pageTabs`), each `TabsContent` holding a `Panel` or a `DataTable` |
| Settings | Line tabs, a centred column, the tab's head, joined cards of `SettingRow`s; a group's list is a `Table` in its card (063) |
| Form | A form that creates or edits a record is a `FormSheet`: a sheet from the right, fields stacked `gap-4`, Cancel and the action at its foot ([058](../058-form-sheets/spec.md)) |
| Dialog | `Dialog` for a confirmation, a form that runs an action and a read-only view; Cancel is outline, the action is default or destructive |
| Empty | `Empty` centred in the panel or the list |

Style:
- Controls are 32px (`sm`, 28px, in bars, headers and filters); table rows 32px, their first and last cell on the page's 16px edge; body `text-sm`; spacing on the 4px grid.
- Two weights, 400 and 500. Sentence case, no uppercase labels.
- Names, versions, hashes, counts, sizes, dates and ages are `figure` (mono, `text-xs`, tabular).
- A description is facts joined by ` · `, without a closing period; so is a status line or an empty state of one sentence.
- Colour comes from the tone map (057): statuses, row actions, HTTP methods. The accent marks what is selected, keyboard focus and "in progress" (056).
- Icons are lucide at 16px, one per navigation row; none in card titles.

Base UI differences from the previous primitives: `render={<Link … />}` instead of `asChild` (with `nativeButton={false}` on a `Button`); state attributes `data-open`, `data-checked`, `data-active`, `data-popup-open` instead of `data-[state=…]`; menu items take `onClick`; tab panels stay mounted with `keepMounted`.

Token mapping from the previous theme:

| Before | Now |
|---|---|
| `text-subtle-foreground` | `text-muted-foreground` |
| `bg-selected` | `bg-primary/10` |
| `bg-row-hover` | `bg-muted/50` |
| `text-brand`, `text-brand-hover` | the text colour on a hairline (`a`, `textLink`) |
| `border-row-border`, `bg-row-border` | `border-border`, `bg-border` |
| `bg-table-head` | `bg-muted/50` |
| `--tone-*` variables | `StatusBadge`, or `text-destructive` / amber-500 classes |
| `text-[12.5px]`, `text-[13px]`, `text-[13.5px]`, `text-[15px]` | `text-xs` for figures, `text-sm` otherwise |
| `font-semibold` | `font-medium` |
| `rounded-lg border bg-card p-4` sections | a `Cell` in a `Panel` |

## Tasks

- [x] Spec
- [x] Theme, primitives, registry entry, licence notice
- [x] Shell, sidebar, header, breadcrumb, page parts, shared components
- [x] Reference screens: Repositories list and detail, Overview, Settings, Blob stores, Sign in
- [x] Remaining screens: search, browse, component, create repository, repository tabs, intel, policy, risk, malware, access, tasks, audit, cleanup, tokens, API reference, account
- [x] Remove the previous primitive library and leftover tokens
- [x] Docs: 002, 004 visual system, 005, 013, README index
- [x] Verification below

## Verification

- `cd web && bun run typecheck && bun test src && bun run build`; `go test ./web/`.
- These find nothing under `web/src`: `asChild`, `data-[state=`, `forceMount`, `subtle-foreground`, `bg-selected`, `row-hover`, `row-border`, `table-head`, `text-brand`, `--tone-`, `radix`.
- The built `web/dist` references no other origin (no `https://` URL that is fetched).
- On the embedded build: every route as an administrator and as a user with one repository role; the sign-in page signed out; both themes; the sidebar open, as a rail and on a phone-sized page; no console errors and no CSP violations.
- One pass through the controls: create and revoke a token, create and delete a repository, tick a role in a dialog by its label, open a dialog, switch a tab and reload.

## Handoff

- Done. Verified on the embedded build: all 20 routes as an administrator with no console message and no CSP violation; as a user with one repository role (navigation filtered, `/settings` redirects, repository settings read-only); the sign-in page signed out; both themes; the sidebar open, as a rail and as a sheet at 400px. The page Save was checked end to end on the retention setting; a token was created and revoked, a repository created and deleted, and a role ticked by its label.
- Changed on the way, beyond look and layout:
  - Repositories list: the row of state tiles is a State filter with a count per state.
  - Settings: the per-section Save buttons are one Save in the title; it saves every form that changed, in any group, and a group with unsaved changes shows an amber dot on its tab. Enter no longer submits a settings form.
  - Risk overview: the totals per severity and the affected components, summed from the rows the page already loads.
  - Advisory and malware tables: long text is one truncated line with the full text in `title`.
  - Tokens are reached from the user row only (no navigation entry).
- Base UI switches, checkboxes and radios are not native controls, so a disabled `<fieldset>` does not disable them by itself: the three primitives use `useFieldsetDisabled` (`web/src/hooks`) to follow it. Keep that when updating them from the kit.
- `bun add` writes the registry URL into `web/bun.lock`; strip it before committing (013 handoff).
- A save that fails in a settings group that is not open shows only the amber dot on its tab; the message is in that group.
- Not built: the kit's settings search, client-side sorting, charts. The main bundle is about 528 kB (169 kB gzip).
- UI preview while developing: `.claude/launch.json` starts `bun run dev` (port 5173, proxying the API on 8080).
