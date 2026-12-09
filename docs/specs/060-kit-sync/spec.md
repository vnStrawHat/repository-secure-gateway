# 060: Kit sync

Status: Done · Updated: 2026-12-08

## Context

The kit ([055](../055-frontend-redesign/spec.md)) changed after the copy: its light theme got an accent of its own, a stronger fault red and input border, and a filled control no longer fades on hover. This spec brings the copy in `web/` up to the kit at commit `74a09b2`.

## Goals / Non-goals

Goals: the light theme tokens and the primitives match the kit, except the lines marked "Ours".

Non-goals: the kit's chart tokens (the one chart, of [068](../068-browse-component/spec.md), is drawn without them), its examples and blocks, a change to the dark theme (the kit's did not change).

## Design

| # | Decision | Why |
|---|---|---|
| 1 | Light theme: the accent, the ring and the sidebar's accent are `#0f66ac`; the fault red (`--destructive`) is `#c1253b`; `--secondary` is `#e5e7eb`; `--input` is `#d1d5db` | The kit's values; the accent replaces the `#2a68ad` of [056](../056-ui-identity/spec.md) |
| 2 | A badge that is a link mixes a darker colour into its fill on hover, in place of fading to 80% (15% of black, [067](../067-kit-sync-2/spec.md)) | The kit's rule: the fill moves away from its text |
| 3 | The main button is the kit's: filled with the accent, darker on hover ([067](../067-kit-sync-2/spec.md)) | A primary button takes the kit's theme |

Files: `web/src/styles/theme.css`, `web/src/components/ui/badge.tsx`, `button.tsx`.

## Tasks

- [x] Spec
- [x] Tokens and badge
- [x] Every primitive compared with the kit
- [x] Contrast in light, measured
- [x] Docs: 056, README index

## Verification

- `cd web && bun run typecheck && bun test src && bun run build`; `go test ./web/`.
- Each file in `web/src/components/ui` differs from the kit's only in lines that belong to a note "Ours".
- In light, from rendered colours, at least 4.5:1: the accent on the page and on a selected row, text on the accent, the text of each tone on its tint.

## Handoff

- Done, against the kit at `74a09b2`; [067](../067-kit-sync-2/spec.md) follows it further. Of the 28 primitives, 13 are the kit's files unchanged; the other 15 differ only where a note "Ours" says so (`button.tsx` and `empty.tsx` got the note here).
- Contrast in light, from rendered colours on the development server: the accent on the page 6.0, text on the accent 6.0, the accent on its own tint (the active page, an info badge) 4.9, the fault red on the page 5.8; lowest text on a tint per tone: positive 4.7, danger 5.2, warning 6.3. Dark is unchanged.
- The main button in light, on the embedded build: `#0f66ac` under white (6.0:1). Its hover was not seen.
- Not taken: the kit's chart tokens.
