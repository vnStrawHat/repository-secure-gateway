# 053: Download history retention

Status: Done

## Goal

`download_log` (one row per artifact download, about 190 bytes with indexes) stops growing without bound: at 20 million downloads a month it adds about 3.7 GB a month. Old months are dropped after a configurable retention.

Non-goals: retention of `audit_log` (security record; kept until asked otherwise); per-repository retention; archiving dropped rows.

## Design

- Setting `retention` (table `setting`): `{"download_log_months": N}`, default 6 (180 days, as planned in 002); 0 keeps everything; 0–120. `GET /api/v1/settings/retention` (settings:read), `PUT` (settings:edit, audited `settings.retention.update`).
- Whole monthly partitions are dropped (`DROP TABLE`, instant, no bloat): a partition whose range ends on or before the first day of the current month minus N months. So at least N full months and the current month are kept.
- The daily `db-maintenance` task drops them after creating the coming partitions, and logs each dropped partition.
- What history covers afterwards: download counts in browse (total, 30 days, last download), "who downloaded" in the findings report (malware exposure) reach back N months. `asset.last_downloaded` (cleanup policies) is a column of the asset and is not affected.
- UI: Settings → General → "Download history": months to keep, with that explanation.

## Tasks

- [x] Setting, validation, partition drop, db-maintenance + tests
- [x] API, OpenAPI + test
- [x] UI section
- [x] Docs 002, 005, README

## Handoff

- Done. `internal/platform/retention` (settings + `Prune`), called by `db-maintenance` in `cmd/rsg/jobs.go`; API in `internal/api/settings.go`; UI `web/src/features/settings/RetentionSection.tsx`. Tests: `retention_test.go`, `api` `TestRetentionSettings`.
