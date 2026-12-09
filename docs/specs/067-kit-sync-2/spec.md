# 067: Kit sync: the accent as a fill and as ink

Status: Done · Updated: 2026-12-09

## Context

The kit ([055](../055-frontend-redesign/spec.md), last followed in [060](../060-kit-sync/spec.md)) has four commits after `74a09b2`. One changes the theme: the main button has white text in both themes. In dark no one blue holds white text and also reads as text on the dark ground, so the kit split the accent in two: `--primary` is a fill, and a new token, `--primary-ink`, is the accent drawn on the page's own ground. The others regroup the kit's settings block and its docs preview.

## Goals / Non-goals

Goals: the theme and the primitives match the kit at `445eb15`, except the lines marked "Ours"; our own code follows the kit's rule for the two tokens.

Non-goals: the kit's settings block, which now has the layout of [063](../063-settings-cards/spec.md) (an 864px column, a 32px head to a group, one setting to a line); the one difference, a control 288px wide against a third of the row here, stays as 063 has it. The kit's docs preview. Its chart tokens (the UI has no chart).

## Design

| # | Decision | Why |
|---|---|---|
| 1 | Dark: `--primary` and `--sidebar-primary` are the fill `#2076c9` under `--primary-foreground` `#ffffff`; `--primary-ink` is `#74ade8`, the accent until now; the ring stays `#74ade8`. Light: `--primary-ink` is the primary, `#0f66ac` | The kit's values |
| 2 | `bg-primary` is a fill and always carries `text-primary-foreground`: the main button, a filled badge, a checked box, radio or switch, a progress bar. A border, a focus ring and the tint of a control's own state (a checked card) stay on `--primary` too | The kit's rule |
| 3 | What is drawn on the page's own ground reads the ink, with the primary as the fallback, spelled as the kit does: `text-(--primary-ink,var(--primary))`, `bg-(--primary-ink,var(--primary))/10`. That is the current item and its tint (the sidebar's page, a tree node, a search filter, a selected row, a picked format), the informational tone (its dot, its badge, a row action that starts something, the "Low" share of the severity bar, an updated count) and a link in a badge or a description. No `text-primary` is left | In dark the fill is too deep to read as text |
| 4 | A hovered main button or filled badge link mixes 15% of black into its fill, in place of 15% of the text colour | The fill darkens under white text in both themes |

Files: `web/src/styles/theme.css`; `web/src/components/ui/button.tsx`, `badge.tsx`, `empty.tsx`, `field.tsx`; `web/src/components/tones.ts`, `RowActions.tsx`; `web/src/layout/Sidebar.tsx`; the features that mark a current item.

## Tasks

- [x] Spec
- [x] Tokens and primitives
- [x] Our code on the two tokens
- [x] Colours and contrast, measured in dark and light
- [x] Docs: 056, README index

## Verification

- `cd web && bun run typecheck && bun test src && bun run build`; `go test ./web/`.
- `grep -rE "text-primary([^-]|$)" web/src` finds nothing.
- Each of `button.tsx`, `badge.tsx`, `empty.tsx`, `field.tsx` differs from the kit's only in lines that belong to a note "Ours".
- On the embedded build, from rendered colours, in dark and light: the main button's fill and text; the active page of the sidebar (text and tint); an info badge; a selected row; a focus ring. Text on the fill and ink on its tint hold at least 4.5:1.

## Handoff

- Done. The kit cache (`.cache/quadra-shadcn`) is at `445eb15`.
- `button.tsx`, `badge.tsx` and `empty.tsx` differ from the kit's only in their "Ours" lines; `field.tsx` is the kit's file.
- From rendered colours on the embedded build. Dark: the main button is `#2076c9` under white (4.67:1); the sidebar's active page is `#74ade8` on its tint `#1e2730` (6.4:1); an info badge, its dot and the "Run now" action are `#74ade8` on the ink's 20% tint; a checked switch is `#2076c9`; the ring token is `#74ade8`. Light: the button is `#0f66ac` under white (5.97:1) and the active page `#0f66ac` on `#e1eaf3` (4.91:1), both as before.
- The hover rule with 15% of black is in the built stylesheet; the hovered button itself and a focus ring were not looked at.
- Left on the fill by the kit's rule: the focus border and ring of a row action, the border of a picked format, the tint of a checked choice card, the native progress bar of an upload.
