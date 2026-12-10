# 073: The logo and the project's README

Status: Done · Updated: 2026-12-09

## Context

The repository had no front page: a visitor landed on a list of folders, and the documentation index under `docs/` is written for contributors. The product's only mark was the 28px glyph of the web UI ([056](../056-ui-identity/spec.md)). With the first release ([072](../072-release/spec.md)) the project needs a face and a page that says what it is for.

## Goals / Non-goals

Goals: a logo; the same mark in the web UI and the favicon; a `README.md` at the root whose main part is the use cases the product solves, security first.

Non-goals: badges and registry addresses.

## Design

| # | Decision | Why |
|---|---|---|
| 1 | The logo is a construction drawing left unfinished: thin pencil lines (the guide circle, the isometric axes run on past the corners, cap and base lines, each letter's circles) under the inked strokes, and one face still being shaded. Pencil is the accent's blue, ink the text colour, and the accent fills one face | A gateway under construction in the open: the lines that built the shape are part of it |
| 2 | The mark is a package: an isometric cube, top face in the accent. Its top and bottom corners sit on the cap and base lines of the letters "RSG" beside it, drawn as single strokes from circles and straight lines. The cap, centre and base lines run on to the right edge, where the name is lettered on them in two lines, "Repository" and "Secure Gateway", like a drawing's title block | What the product handles, drawn on the lines that set the letters |
| 3 | Two files, `docs/assets/logo-light.svg` and `logo-dark.svg`, 1164 by 172, with no background, shown 720 wide. The name is text in the viewer's sans-serif font, set from the right edge so that its width cannot reach the letters; everything else is geometry | An image on GitHub cannot load a font |
| 4 | `README.md` at the root is the one document outside `docs/`: the logo centred, in a `<picture>` whose sources follow `prefers-color-scheme`; one line that says what the product is; under the introduction the drawing of how the gateway works, which moves ([074](../074-readme-animations/spec.md)); the use cases as tables of "you need to" and "what RSG does", the latter a bulleted list (`<ul>` in the cell), in three groups (supply chain security, access control, repositories); the formats; how to run it; how to develop. Every claim is in [001](../001-product-scope/spec.md) or tested in [032](../032-usecase-tests/spec.md) | The front page a code host shows |
| 5 | The README names the licence and points to the security policy ([072](../072-release/spec.md), 12); it names no version or registry | Those change with every release |
| 6 | The open sidebar's head is the logo redrawn as wide as the head, 32px high in its 47px, in the theme's tokens: at the left the cube, on the column of the navigation's icons, and the letters over their pencil lines; the cap, centre and base lines run on to the right edge, where the name is lettered on them in two lines of 11px, "Repository" and "Secure Gateway", like a drawing's title block. The three small labels are left out: they cannot be read at that size | The picture's proportions (10 to 3) cannot fill a head of 9 to 2; a drawing's guide lines can run as far as the sheet does |
| 7 | The sidebar's rail, the sign-in page and the favicon show the cube alone, in ink, top face in the accent, with no pencil lines and no shading ([056](../056-ui-identity/spec.md), 8) | At 28px the construction lines are noise; the shape is what is recognised |

Files: `README.md`; `docs/assets/logo-light.svg`, `docs/assets/logo-dark.svg`; `web/src/components/Logo.tsx`, `web/public/favicon.svg`; the rule "all docs live in `docs/`" in `CLAUDE.md`, `docs/README.md` and 003.

## Tasks

- [x] Spec
- [x] The logo in two inks
- [x] `README.md`; the docs rule
- [x] The mark in the web UI and the favicon
- [x] Verification below

## Verification

- Both files rendered by a browser at 720px and at 400px, on white and on `#0d1117`: the mark, the letters and the name read at both sizes; the pencil lines are visible and do not compete with the ink.
- Each row of the README's tables read against 001 (sections 1 to 8) and 032's use cases; the format table equals 001 §1; `rsg -h` has `-config`, and `rsg.example.yaml` the four keys the README names.
- The open sidebar's head shows the logo from its left padding to its right, in both themes, and the rail the cube; the sign-in page and `/favicon.svg` show the cube.
- `scripts/check-leaks.sh` passes.

## Handoff

- Done. The logo was picked by the owner from ten marks drawn in the same manner.
- Not seen: the README on GitHub (the `<picture>` there, and whether the page's own theme switch or the system's decides the source); the logo with a sans-serif font other than this machine's.
