# 074: Animated drawings in the README

Status: In progress · Updated: 2026-12-10

## Context

The README ([073](../073-logo-readme/spec.md)) says what the gateway does in tables. A visitor reads a table only after deciding to stay; what the gateway does to a package on its way to a build is a sequence, and a sequence is seen faster than it is read.

## Goals / Non-goals

Goals: drawings that move, in the README, that show how the gateway works and, for each of the three groups of use cases, one mechanism of that group.

Non-goals: recordings of the web UI (heavy, small type, redone with every change of a screen); anything that needs a script, a font file or a player.

## Design

| # | Decision | Why |
|---|---|---|
| 1 | Four drawings: how the gateway works, under the README's introduction, and one beside each group of use cases (supply chain security, access control, repositories). The first is made and published before the other three | Whether a drawing moves inside a README is known only on GitHub; the look is settled once, on one drawing |
| 2 | A drawing is the logo's construction drawing: pencil guide lines, inked shapes, the accent on a package's top face. A refusal has a fourth colour and is always said by a mark or a number as well (a cross, `403`) | One hand for the logo and the drawings; colour alone says nothing to some readers |
| 3 | A drawing is an SVG animated by CSS: no script, no file of its own to load. Text is in the reader's sans-serif or monospace font, at 20 units or more, and no box is fitted to a label | An image in a README runs no script and loads nothing; a font's width differs between machines |
| 4 | Every animation of a file has the same length, the loop, and the class `a`; a keyframe at N% is at N hundredths of the loop. Without animation (`prefers-reduced-motion`, a viewer that plays none) the file is the finished drawing: everything it shows at the end of a loop | Animations of different lengths drift apart; a still must be a whole picture |
| 5 | Two files a drawing, `docs/assets/<name>-light.svg` and `<name>-dark.svg`, 1164 units wide, shown 720 wide in a `<picture>` like the logo's. They differ in one rule, the first of the `<style>`, which names the five colours | The page's ground is not the drawing's to know |
| 6 | The light file is the source and is edited by hand; the dark file is a copy with that rule replaced. A still at N seconds: add `.a { animation-delay: -Ns; animation-play-state: paused }` to the style | A reader of the file sees the whole drawing; nothing generates it |
| 7 | A drawing shows only what a row of the README states, in the README's words where it has them. Packages have made-up names (`alpha`, `omega`); a real package is never shown as malicious | No new claims; no accusation |
| 8 | The image's alternative text in the README says what the drawing shows, from its first state to its last | The drawing is content, not decoration |

The colours:

| | Ink | Pencil | Accent | Label | Refusal |
|---|---|---|---|---|---|
| Light | `#0b1220` | `#0f66aca6` | `#0f66ac` | `#3d4a5c` | `#b42318` |
| Dark | `#dce0e5` | `#74ade899` | `#2f86d6` | `#a3adba` | `#f97066` |

### How the gateway works (`how-it-works`, 1164 by 520, a loop of 18 s)

From left to right: where packages come from, the gateway with its storage and its three checks in the README's order (malicious, whitelist, policy rules), the builds. Under the checks, the advisories, joined by a pencil line to the two checks that read them, and the audit log.

| At | What |
|---|---|
| 0.3 s | `alpha 1.4` appears at the registries and goes into storage |
| 2.4 to 6.9 s | It stops before each check in turn; a tick appears at each |
| 8.0 s | It reaches the builds: `200`, "served" |
| 9.0 s | An advisory arrives: "omega 3.0 malicious" |
| 9.6 s | `omega 3.0` appears and goes into storage |
| 12.4 s | It stops at the first check: a cross and a bar on the check |
| 13.1 s | The builds get `403`, "blocked, with the reason" |
| 13.8 s | The audit log gets "blocked omega 3.0" |
| 17.2 s | Everything that appeared fades; the loop starts again |

Files: `docs/assets/how-it-works-light.svg`, `how-it-works-dark.svg`; `README.md`.

## Tasks

- [x] Spec
- [x] How the gateway works, in two inks; in the README
- [ ] Seen on GitHub: it moves, and it follows the theme
- [ ] Supply chain security
- [ ] Access control
- [ ] Repositories

## Verification

- Stills of both files at 720 wide, on white and on `#0d1117`, without animation and at 2.2, 3.6 and 11.4 s: nothing overlaps at rest, every label reads, and each still shows what the table says for its time.
- The files hold none of the forbidden patterns.

## Handoff

- The first drawing is made and is in the README. Not seen yet: the file moving on GitHub, where the proof is; a narrow screen, where 720 becomes the screen's width and the type is small.
- The three others are not started. Each is one mechanism of its group, about 12 s.
