# 052: Content check during rebuild metadata

Status: Done

## Goal

A rebuild of a hosted repository can also check that every stored artifact still has its content (blob), and drop index entries of those that lost it (a restore from mismatched backups), without blocking uploads on a large repository.

Non-goals: proxies (a stale copy whose content is gone is downloaded again, spec 051); deleting the asset rows of lost content (they are kept; the log names what to upload again); listing whole blob stores (a store is shared by many repositories, so it costs more than checking the repository's own files).

## Design

- Request: `POST /api/v1/repositories/{name}/rebuild-metadata` with optional body `{"check_content": true}`, hosted only (409 otherwise). Job payload `{repository, check_content}`. While a rebuild is queued or running for the repository, its job is returned as before (with its own `check_content`).
- Check, outside the index lock: the repository's artifact assets are read in pages; `Exists` is asked of their blob store by `maintenance.content_check_workers` workers (bootstrap config, env `RSG_CONTENT_CHECK_WORKERS`, default 5, 1–64); one check per distinct blob. A storage error fails the job; nothing is changed. The job can be cancelled.
- Log (written when the job ends): files and blobs checked, time taken, workers, files with content missing, each such path (first 100, then a count).
- Then the format's rebuilder runs with `RebuildOptions.Missing`: an artifact whose path is in the set counts as not stored, so its index entry is dropped and it is not added. `Missing` runs under the index lock: a path unchanged since the check (same `last_verified`) costs one row read; one written since is asked of the store again, so content uploaded meanwhile is kept.
- An index document left with no entry is removed as a rebuild already does (maven artifact- or version-level metadata, an npm packument, a PyPI page).
- Per format, "counts as not stored": maven (a version listed only while one of its artifacts has content), npm (a version whose tarball lost content), pypi (a file), helm (a chart), apk, apt, yum (a package).
- Upload again: a write policy check (`allow_once`) counts an asset whose content is gone as not stored (`Services.Stored`, every hosted format), so the file the log names can be uploaded again; a later rebuild lists it.
- UI: "Also check stored content" switch in the Rebuild metadata dialog, hosted only, off by default; when a rebuild without the check was already queued, the UI says so.

## Tasks

- [x] `format.RebuildOptions`, signatures
- [x] Content check job (workers, log), config, API, OpenAPI + tests
- [x] Formats apply `Missing` + tests (maven, npm, pypi, helm, apk, apt, yum)
- [x] UI switch
- [x] e2e (`TestMaintenance`: a jar's blob file removed, the checked rebuild drops its version and names it, the jar uploads again and is listed; every real-client test ends with a checked rebuild: 0 missing, no index changed); docs 002 (config), 005, 050, 051, README, Helm chart value `config.contentCheckWorkers`

## Handoff

- Done. Code: `maintain/content.go` (check, `stillMissing`), `format.RebuildOptions`, each format's `rebuild.go`.
- Maven: a version stays while one of its files has content; `Reindex`'s per-artifact step (`reindexArtifact`) takes the versions found gone. A SNAPSHOT file is asked twice per run (versions, then version-level metadata).
- Limits: the whole repository's artifact paths are held in memory during the check (a few MB per 100k files); the log is written when the job ends (no live progress).
