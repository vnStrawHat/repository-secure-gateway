# 056: UI identity and polish

Status: Done · Updated: 2026-12-09

## Context

The UI ([055](../055-frontend-redesign/spec.md)) is the kit's layout and theme. This spec decides what the colours, the motion and the details mean for this product, and gives the two screens that show decisions (Overview, Component) one main thing each. Screens, routes, API calls, permissions and flows stay.

Direction:
- Product: a gateway between builds and public registries; it stores artifacts and blocks the ones that are malicious, vulnerable or not allowed, for a platform or security team.
- Character: watchful, exact, unhurried.
- World: a checkpoint on a night shift. Surfaces stay neutral; colour belongs to decisions and states.

## Goals / Non-goals

Goals:
- The accent fills the main action and marks what is selected; the tones of decisions, severities and states ([057](../057-ui-review/spec.md)) are the only other colour.
- Overview and Component lead with the decision data.
- One motion curve, radii that nest, one icon weight.

Non-goals: new fonts, new neutral colours, new features or data, charts over time, generated images.

## Design

### Decisions

| # | Decision | Why |
|---|---|---|
| 1 | The accent is blue in both themes, in two tokens (the kit's, [067](../067-kit-sync-2/spec.md)). `--primary` is the fill, under white text: `#2076c9` dark, `#0f66ac` light; it fills the main action (2) and a checked control. `--primary-ink` is the accent on the page's own ground: `#74ade8` dark, `#0f66ac` light; it marks what is selected (the active page, a selected row or option) and the informational tone ("in progress", low severity, an exception, a row action that starts something). The focus ring is the ink's blue. Nothing else | One meaning, the same in both themes |
| 2 | The main action is a `Button` filled with the accent, as in the kit; on hover the fill mixes in 15% of black ([067](../067-kit-sync-2/spec.md)) | The kit's primary button |
| 3 | A link in text or a table is the text colour with a hairline underline; the underline is full on hover. The name that leads a table row has no underline until hover ([059](../059-ui-review-2/spec.md)) | A table of names is not a column of accent |
| 4 | The gate line: a 2px line at the leading edge of a row that carries a decision. It takes the colour of the decision's badge: block is red, warn amber, allow and a passed check green; a check that decided nothing (skipped, excepted) has the border colour. It is on the Overview's recent blocks, a component's versions, and one version's verdict with its checks, nowhere else, and never replaces the decision's badge or label | One mark for "the gateway decided here" |
| 5 | Findings are one bar: the total, a segment per severity sized by its count (a non-zero count is never narrower than 4px), and a figure per severity. Malicious, critical and high are the red, stepped down; medium, low and unknown are the status tones. It is on Risk overview; Overview has the row of statistics (057) | The proportions are the information; seven equal figures hid them |
| 6 | Overview order: the statistics, needs attention, then recent blocks (two thirds) beside intel freshness. With no open alert, "Needs attention" is its head row only | The page title already gives the count |
| 7 | Component: the selected version's verdict heads its cell at title size and in its decision's colour (allowed is the text colour), on the gate line, above the checks | The verdict is what the page is opened for |
| 8 | The mark is the logo's package ([073](../073-logo-readme/spec.md)) without its pencil lines: an isometric cube stroked in the text colour, its top face filled with the accent; the favicon is the same glyph on a dark tile. The open sidebar shows the full logo, letters and pencil lines included (073, 6) | One mark for the product; construction lines do not survive 28px |
| 9 | Sign in is the kit's login block (057) | |
| 10 | Motion: one curve `cubic-bezier(0.22, 1, 0.36, 1)`; 150ms for hover and toggles, 200ms for menus, dialogs and the sheet. Only colour, opacity, shadow and position animate: the sidebar collapses without animating its width. Menus and dialogs fade and rise 4px; nothing scales | Layout animation stutters; one curve reads as one product |
| 11 | Radii nest: a dialog is `xl` (10px), a menu `lg` (8px) with `sm` (4px) items. Set through the kit's variables in `theme.css` | Inner radius = outer radius - padding |
| 12 | Icons are lucide at stroke 1.5; in 24px and 28px buttons, where the icon is 12 or 14px, stroke 2 | A 1px line at every size |
| 13 | A status line or an empty state of one sentence ends without a period | 055 "Style" already says so for descriptions |

### Files

| Path | What |
|---|---|
| `web/src/styles/theme.css` | Accent tokens, component radii, motion defaults, link rule, icon stroke |
| `web/src/components/ui/button.tsx`, `badge.tsx`, `switch.tsx`, `progress.tsx`, `tabs.tsx`, `sidebar.tsx`, `dialog.tsx`, `dropdown-menu.tsx`, `tooltip.tsx`, `sheet.tsx` | Marked "Ours": the fill of the default button, named transitions, entrances |
| `web/src/components/gate.ts` | The gate line classes by decision |
| `web/src/features/risk/SeverityBar.tsx` | The findings bar and its figures |
| `web/src/components/panel.tsx` | `textLink`: a button that reads as a link |
| `web/src/components/Logo.tsx`, `web/public/favicon.svg` | The mark |
| `web/src/features/overview/OverviewPage.tsx`, `web/src/features/risk/RiskPage.tsx` | Findings bar; Overview order |
| `web/src/features/components/ComponentPage.tsx`, `WhyPanel.tsx` | Gate line, verdict |
| `web/src/auth/SignInPage.tsx` | Sign in |

## Tasks

- [x] Spec
- [x] Tokens: accent, radii, motion, links, icon stroke
- [x] Primitives: button fill, transitions, entrances
- [x] Gate line, findings bar, mark
- [x] Overview, Risk overview, Component, Sign in
- [x] Copy: closing periods
- [x] Docs: 004, 055, README index
- [x] Verification below

## Verification

- `cd web && bun run typecheck && bun test src && bun run build`; `go test ./web/`.
- These find nothing under `web/src`: `transition-all`, `zoom-in`, `zoom-out`, `ease-linear`, `tracking-`.
- Contrast, computed: accent on the page and on a selected row, text on the accent, and the main button, in both themes, are at least 4.5:1.
- On the embedded build, both themes: Overview, Risk overview, Repositories, Settings, Sign in. A component with allowed and blocked versions; a dialog and a menu open centred and close; the sidebar collapses and opens, its rail shows tooltips, its sheet closes on navigation; recent blocks has no horizontal scroll at 1440 and 1280.

## Handoff

- Done. Verified on the embedded build. Both themes: Overview, Risk overview, Repositories, Settings, Sign in, the main button, the active page, a checked radio. Dark only: a component with an allowed and a blocked version, a menu and a dialog (centred, 8px and 10px corners, unmounted on close). Also: the sidebar collapsing and opening, a rail tooltip, the sheet at 400px closing on navigation, a switch at 18 by 32px, recent blocks without sideways scroll at 1440 and 1280. Contrast: accent on the page 8.4 dark and 6.0 light, on a selected row 6.4 and 4.9, text on the accent 7.1 and 6.0, the main button 7.1 and 6.0; the warn verdict 8.9 and 4.8.
- Not seen with the dev data: a non-zero malicious count, an open alert in "Needs attention", a `warn` decision.
- A check that passed, was skipped or was excepted has the allow line; only `warn` and `block` colour it.
- Search results carry no decision, so they have no gate line.
- The gate line of an allowed version, of its row in a versions list and of a passed check is green (the badge's emerald); a skipped check keeps the border colour; blocked stays red. Seen in Browse's Versions tab, dark theme.
- When updating a primitive from the kit, keep the lines marked "Ours (spec 056)".
