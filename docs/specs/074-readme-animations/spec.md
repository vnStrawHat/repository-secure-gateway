# 074: Animated drawings in the README

Status: Done · Updated: 2026-12-10

## Context

The README ([073](../073-logo-readme/spec.md)) says what the gateway does in tables. A visitor reads a table only after deciding to stay; what the gateway does to a package on its way to a build is a sequence, and a sequence is seen faster than it is read.

## Goals / Non-goals

Goals: drawings that move, in the README, that show how the gateway works and, for each of the three groups of use cases, one mechanism of that group.

Non-goals: recordings of the web UI (heavy, small type, redone with every change of a screen); anything that needs a script, a font file or a player.

## Design

| # | Decision | Why |
|---|---|---|
| 1 | Four drawings: how the gateway works, under the README's introduction, and one under the heading of each group of use cases (supply chain security, access control, repositories), each of one mechanism of its group, where order matters | A table says what; a sequence is seen faster than it is read |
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

### Supply chain security (`supply-chain`, 1164 by 440, a loop of 13 s)

The README's row "Let builds keep working when a version is blocked". At the left the registry's index with three versions; the gateway with its check and the advisory "omega 3.2 malicious"; at the right the index the build reads.

| At | What |
|---|---|
| 0.4 s | The three versions leave the registry's index for the check |
| 2.6 s | `omega 3.2` is struck through and stays; a cross on the check |
| 2.9, 3.2 s | A tick for `omega 3.1`, then for `omega 3.0` |
| 3.5 to 5.0 s | The two go on into the index the build reads, whose first line stays empty |
| 5.4 s | A pointer at `omega 3.1` |
| 6.2 s | `200`, "your build installs omega 3.1" |
| 7.6 s | `403`, "a direct download of omega 3.2" |
| 12.2 s | Everything that appeared fades |

### Access control (`access-control`, 1164 by 380, a loop of 12 s)

The README's row "Give a team only its part of a repository". A head: user `alice` holds role `team-a`, which grants the privilege `read, add` (two of a repository privilege's actions), limited to the content scope `/com/team-a/**`, on the repository `releases`. Under each a pencil line that a request crosses in turn.

| At | What |
|---|---|
| 0.3 s | "GET /com/team-a/app-1.0.jar"; a dot leaves the user, stops at the role and at the privilege |
| 3.3 s | At the scope: a tick; the dot goes on to the repository |
| 4.9 s | `200`, `app-1.0.jar` |
| 5.8 s | "GET /com/team-b/lib-2.0.jar"; a second dot, the same way |
| 8.8 s | At the scope: a cross and a bar; the dot stays |
| 9.3 s | `403`, "outside the scope" |
| 11.2 s | Everything that appeared fades |

### Repositories (`repositories`, 1164 by 430, a loop of 17 s)

The README's rows "Host your own, cache the public ones, serve both at one address" and "Builds that survive an upstream outage". The build at the left; the group with its two members in order, "1 · Hosted" holding `acme-app 2.1` and "2 · Proxy" with an empty cache; the public registry at the right. A request is a dot and is not part of the finished drawing.

| At | What |
|---|---|
| 0.3 s | `acme-app 2.1` is asked for; a dot goes to the hosted member |
| 1.9 s | A tick over the hosted member; at 2.5 s `200` |
| 3.4 s | `alpha 1.4` is asked for; a dot goes to the hosted member |
| 5.0 s | "not here"; the dot goes down to the proxy member, then out to the registry |
| 7.3 to 9.0 s | The package comes back into the proxy member's cache, and is named there |
| 9.7 s | `200` |
| 10.4 s | A cross on the registry: "not answering" |
| 11.0 s | `alpha 1.4` is asked for again; a dot goes to the hosted member, then down to the proxy member, and no further |
| 13.5 s | A tick under the proxy member: "from the cache"; at 14.1 s `200` |
| 16.2 s | Everything that appeared fades |

Files: `docs/assets/how-it-works-light.svg`, `supply-chain-light.svg`, `access-control-light.svg`, `repositories-light.svg` and the `-dark` file of each; `README.md`.

## Tasks

- [x] Spec
- [x] How the gateway works, in two inks; in the README
- [x] Supply chain security
- [x] Access control
- [x] Repositories
- [x] Seen on GitHub: they move, and they follow the theme

## Verification

- Stills of the eight files at 720 wide, on white and on `#0d1117`, without animation and at four to six times of each loop: nothing overlaps at rest, every label reads, and each still shows what its table says for its time.
- The files hold none of the forbidden patterns.
- On the repository's page on GitHub, in a browser at 1280 wide: the five pictures of the README are shown 720 wide; two screenshots of a drawing five seconds apart differ; with the colour scheme set to dark the page asks for the five `-dark` files, with light for the `-light` ones.

## Handoff

- Done. The four drawings are in the README and move on GitHub, in both inks. The repositories drawing was redrawn after that, to show a request answered from the cache, and seen again on GitHub in the dark ink: two screenshots seven seconds apart differ. Not seen: GitHub's own mobile app; a reader who asked for reduced motion (the rule is in each file; stills without animation were looked at).
- On a narrow screen 720 becomes the screen's width and the type is small: at 360 the shapes read, the words hardly.
