# 019: M14 Findings and dashboards

Status: Done · Updated: 2026-12-02

## Context

Fourteenth milestone of [005](../005-implementation-plan/spec.md), last of Phase 3. Re-evaluates stored components whenever intel changes, records findings, raises alerts for newly malicious components and shows the security dashboards (001 §6.6–6.7, 002 §8.4, 004 S2, S8, S9).

## Goals / Non-goals

Goals:
- Job `intel-reevaluate`: queued after every successful intel load and daily; recomputes the findings of every stored component of hosted and proxy repositories.
- Findings: one row per repository, component and affecting advisory, with first seen time; rows of advisories that no longer apply are removed.
- Quarantine: nothing to store. The evaluator runs on every download, so a component flagged malicious is blocked on its next download; the dashboards show it as quarantined.
- Alerts: a new malicious finding raises an alert (stored, acknowledged by a security user). Intel alerts (failed or stale ecosystem) and open circuits are computed live.
- Metrics: `rsg_intel_data_age_seconds{ecosystem}`, `rsg_intel_load_failed{ecosystem}`, `rsg_findings{severity}`, `rsg_alerts_open`.
- API and screens: Overview (S2), Risk overview (S8), Malware exposure (S9).

Non-goals: e-mail or webhook notifications; Docker image findings (Phase 5); retention of `download_log` (already done by `db-maintenance`).

## Design

### Schema (migration 00010)

```sql
finding(repo_id → repository ON DELETE CASCADE, component_id → component ON DELETE CASCADE, advisory_id TEXT,
        kind TEXT, severity TEXT, cvss NUMERIC(3,1) NULL, has_fix BOOL, first_seen TIMESTAMPTZ,
        PRIMARY KEY (repo_id, component_id, advisory_id))  INDEX (kind), INDEX (repo_id, severity)
alert(id, kind 'malicious', key TEXT UNIQUE /* dedupe: repo:component:advisory */, title TEXT, details JSONB,
      created_at, acknowledged_at NULL, acknowledged_by NULL)
```

### Re-evaluation (`internal/supplychain/findings`)

`Reevaluate(ctx, logf)`: for each hosted or proxy repository whose format has an ecosystem, read its components grouped by package, look up each version (`intel.Lookup`, cached per package), and in one transaction per repository: upsert current findings (keeping `first_seen`), delete the others, and insert an alert for each malicious finding that is new. Runs after every successful load (`intel.Load` enqueues it) and daily at 05:00 (task `intel-reevaluate`).

### API

| Route | Perm | Detail |
|---|---|---|
| `GET /api/v1/overview` | `policy:read` | `{alerts: [{id?, kind, severity: critical|warning, title, details, created_at, link}], intel: [{ecosystem, status, loaded_at}], risk: {critical, high, medium, low, unknown, malicious, components}, recent_blocks: [{ts, actor, repository, component, reasons}]}` |
| `GET /api/v1/risk` | `policy:read` | per repository: `{repository, format, components, affected, critical, high, medium, low, unknown, malicious, top: [{namespace, name, version, severity, advisories}]}` (top 5 by worst severity, then count) |
| `GET /api/v1/malware-exposure` | `policy:read` | per malicious finding: `{advisory_id, summary, repository, format, namespace, name, version, first_seen, quarantined, downloads, last_download, downloaders: [{user, client_ip, ts}]}` (last 20 downloads each) |
| `POST /api/v1/alerts/{id}/ack` | `policy:edit` | acknowledge; audited |

### UI

Overview becomes the landing page for users with `policy:read` (others keep Repositories): alerts list with acknowledge, intel freshness per ecosystem, risk summary tiles, recent blocks. Risk overview: table per repository with severity counts, expandable top components linking to the component screen. Malware exposure: table per malicious component, quarantined badge, downloads, expandable downloader list. Sidebar Security group gains Overview, Risk overview, Malware exposure.

## Tasks

- [x] Spec
- [x] migration, re-evaluation job, alerts, metrics, API + tests
- [x] UI: Overview, Risk overview, Malware exposure
- [x] wiring; exit check; 002/004/005 updates, Handoff

## Verification

1. `scripts/test.sh -count=1` passes; UI typecheck, tests and build pass.
2. Exit check (005): a component cached and downloaded through a proxy, then an imported intel file with a new `MAL-` advisory for it: the re-evaluation job raises an alert, the next download answers 403, and Malware exposure lists it with its downloads and the downloading user.

## Handoff

- Exit check passed on the dev instance: `is-number@7.0.0`, cached and downloaded through `npm-proxy`, then an imported npm file with an added `MAL-` record (`.tmp/osv-test/`, gitignored): the re-evaluation job raised one alert per repository holding it, the next download answered 403, Malware exposure listed it as quarantined with its 3 downloads by `admin`, `rsg_alerts_open` rose. Re-importing the real file removed the record; the alerts were acknowledged.
- UI details: every route is lazy-loaded; intel alerts show no link to users without `intel:read`; recent blocks on a group repository link to the group; the expand control is hidden on rows with nothing to expand.
- Phase 3 is complete. Next: Phase 4, starting with [020](../020-access/spec.md) (access administration).
