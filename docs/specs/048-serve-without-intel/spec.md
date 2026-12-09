# 048: Serve without waiting for intel

Status: Done · Updated: 2026-12-03

## Context

- Proxy repositories answered 503 until their ecosystem's intel had loaded once (spec 017), and groups skipped them. Naming Ubuntu on a repository held it back for the download (900 MB) plus about 2 minutes of loading.
- The user's rule: a repository serves its users as soon as it is created. Rules run as configured; each check uses the intel data present at the moment it runs. This holds for every repository type and for image scans.

## Goals / Non-goals

Goals:
- No repository waits for intel data: proxy, hosted and group serve from creation.
- Every download check reads the data loaded at that moment: before the first load nothing matches; after a load the next download is checked against it, with no restart.

Non-goals:
- Image pulls: already served while the image's scan is pending or has no scanner database (spec 030); a pull is checked against the image's latest scan, and a new scanner database queues a rescan of every image (spec 031). Unchanged.

## Design

- The router's intel readiness check and `format.Services.IntelReady` are removed; `Leaves` no longer skips proxies of an ecosystem without data.
- `intel.Service` keeps which ecosystems are loaded (`loaded`), used only to decide whether a first load must be queued (046, 047).
- An ecosystem with no data shows on the Intel screen and the Overview as "never loaded: its packages are served unchecked" (the existing alert).
- Stored components are re-evaluated after each load (spec 019), so findings follow the new data too.

## Tasks

- [x] Remove the gate, rename readiness to loaded + tests
- [x] e2e: a proxy serves before any intel and blocks after an import
- [x] UI and Overview wording; docs 001, 002, 004, 005, 017, 046, 047

## Verification

1. `scripts/test.sh -count=1` passes; UI typecheck, tests and build pass.
2. `scripts/e2e.sh` passes, `TestServeWithoutIntel` included: a Maven proxy with no intel loaded serves a jar (200); after a Maven import marking it malicious the same download answers 403.

## Handoff

- Done.
- `TestYum` failed now and then: the container's clock runs about 1.7 s behind the host's, and its GnuPG skips a key created "in the future", so a publisher key made seconds before the run was not imported. The test key is now backdated an hour and `rpmtest` signs at the key's creation time; a key made a minute ahead reproduced the failure.
