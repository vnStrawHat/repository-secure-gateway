# 047: Intel ecosystem switches

Status: Done · Updated: 2026-12-03

## Context

- The user asked to enable and disable intel sources, with nothing evaluated while off, and to delete what was evaluated before.
- Then: while off, old findings stay and rules keep following the old data; after the delete, rules follow what remains.
- There is one built-in source (`osv`) with an ecosystem per format and distribution. The Intel screen shows one row per source and ecosystem, so the switch is per ecosystem.
- Findings are recomputed by re-evaluation ([019](../019-m14-findings/spec.md)): it deletes the findings a lookup no longer returns.
- Re-evaluation skipped apk, apt and yum repositories, so 044's OS package findings were never stored; fixed here.

## Goals / Non-goals

Goals:
- An administrator switches an ecosystem off and on.
- Off freezes the ecosystem: no sync, no import, no re-evaluation. Findings already evaluated stay, and the download rules keep matching the loaded data.
- For an ecosystem that is off, delete what was evaluated (findings and alerts) together with its loaded data; from then on nothing of it matches.

Non-goals:
- Image scanning ([030](../030-image-scan/spec.md)): its findings come from the scanner, not from intel sources.
- Several sources with separate switches: there is one source; the switch applies to the ecosystem in every source.

## Design

- Table `intel_ecosystem_disabled (ecosystem, disabled_at, disabled_by)`; read at start and kept in memory.
- `PUT /api/v1/intel/ecosystems/{ecosystem}` `{"enabled": bool}` (`system:intel:edit`, audited `intel.ecosystem.disable` / `.enable`):
  - on: queues a re-evaluation, and with no data its sync from each online source (a distribution only when a repository names it).
- `DELETE /api/v1/intel/ecosystems/{ecosystem}/data` (`system:intel:edit`, audited `intel.ecosystem.purge`):
  - only while off, else 409: data of an ecosystem in use would come back at the next sync;
  - deletes its advisories, affected entries and load history;
  - deletes the findings and alerts of the repositories it covers (its package format, or the OS repositories that name it).
- While off:
  - lookups (the download check, the lookup API) keep matching the loaded data; after the delete they return nothing;
  - re-evaluation skips the repositories it covers, keeping their findings;
  - scheduled syncs skip it; a sync or import request answers 409;
  - the source status shows `disabled` with `enabled: false`, and the Overview raises no alert for it.
- A package ecosystem (Maven, npm, PyPI, Go) carries its malicious-package records in the same file: while off they are not updated, and the delete removes them.

### UI

- Intel screen, each row: an "In use" switch. Turning off asks for confirmation and says what stops.
- A row that is off shows "Delete data". The confirmation asks to type the ecosystem's name.

## Tasks

- [x] Migration, service switches, purge + tests
- [x] Sync, import, lookup, readiness, overview honour the switch + tests
- [x] API, OpenAPI + tests
- [x] UI: switch, delete with confirmation + model test
- [x] Re-evaluation covers apk, apt and yum + test
- [x] Docs: 005, README

## Verification

1. `scripts/test.sh -count=1` passes; UI typecheck, tests and build pass.
2. Unit tests: off keeps matching its loaded data, refuses import and sync, and keeps findings through re-evaluation; the switch survives a restart; delete is refused while on and removes rows, history, findings and alerts, after which nothing matches; on with no data queues a sync (not for an unnamed distribution); the Overview drops its alert; an apt repository naming Debian 12 gets findings.
3. `scripts/e2e.sh` passes.

## Handoff

- Done. Switches are kept in memory per process and read at start (single node, as the rest of intel).
