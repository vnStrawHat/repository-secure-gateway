# 045: Listen address and OS package listing

Status: Done · Updated: 2026-12-03

## Context

Two follow-ups the user asked for after Phase 6:
- The listen address defaulted to every interface (`:8080`). On developer and test machines a binary listening beyond loopback triggers the host firewall.
- 044 dropped blocked packages from some apk, apt and yum indexes and not others: apt and yum proxies serve the upstream's signed index unchanged, so they could not be filtered. The behaviour differed by repository type.

## Goals / Non-goals

Goals:
- Default listen address `127.0.0.1:8080`; host and port settable separately by environment.
- apk, apt and yum: every index (hosted, proxy, group) lists every package; a blocked package is refused only on download.

Non-goals:
- Metadata filtering of the other formats (npm, PyPI, Maven, Go, Helm) is unchanged (confirmed by the user): their clients resolve version ranges, so hiding blocked versions lets them pick an allowed one.

## Design

### Listen address

| Setting | Env | Default |
|---|---|---|
| `listen` (host:port) | `RSG_LISTEN` | `127.0.0.1:8080` |
| host part | `RSG_HOST` | from `listen` |
| port part | `RSG_PORT` | from `listen` |

- Order: file, then `RSG_LISTEN`, then `RSG_HOST` and `RSG_PORT` replace their part. `RSG_HOST=0.0.0.0` listens on every interface.
- The port must be a number from 1 to 65535. A `listen` value without a port is an error.
- The container image and the Helm chart keep `RSG_LISTEN=:8080`: a pod must accept traffic from its Service.

### OS package listing

- apk, apt and yum indexes are rendered without asking the policy, in every repository type. Download of a blocked package answers 403 with the reasons, as before.
- A client that resolves to a blocked build fails the install and names the file; the user pins an allowed version (`apk add name=1.0-r0`, `apt-get install name=1.0-1`, `dnf install name-1.0-1`).
- Index caches no longer depend on the policy, and index requests no longer evaluate every package (044 measured about 0.5 s per request for a 63 000 package Debian member).

## Tasks

- [x] Config: default, `RSG_HOST`, `RSG_PORT` + tests
- [x] apk, apt, yum: remove index filtering; tests assert listed and 403
- [x] e2e: the real `apk` client fails on the blocked build and installs the pinned one
- [x] Docs: 002, 005, 006, 044, example config

## Verification

1. `scripts/test.sh -count=1` passes.
2. Config tests: default, host only, port only, both, `RSG_LISTEN` with a port override, invalid ports.
3. `scripts/e2e.sh` passes.

## Handoff

- Done. The dev gateway (`scripts/run.sh`) uses `rsg.dev.yaml`, which already sets `127.0.0.1:8080`.
