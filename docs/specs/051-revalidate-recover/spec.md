# 051: Conditional revalidation, rebuild metadata, recover more

Status: Done

## Goal

1. A proxy asks upstream "changed?" instead of downloading again when a cached file goes stale (TTL or invalidation), and invalidation then covers artifacts too.
2. The repository action that repairs format metadata (spec 050) is called "Rebuild metadata", for what it does.
3. A rebuild recovers more of what a lost index held, from the stored package files, and recreates an index whose content is lost.

Non-goals: a scheduled "rebuild all" task (a rebuild is a repair; on a healthy repository it changes nothing); storing client-only data outside the index.

## Design

### Conditional revalidation

- `asset.upstream_etag`, `asset.upstream_modified` (text, `''` = none): the `ETag` and `Last-Modified` of the upstream answer the asset was stored from.
- When a cached asset is stale, has a validator and its stored content is still there, the upstream GET carries `If-None-Match` / `If-Modified-Since`. `304`: the copy is unchanged; `last_verified = now()` and validators updated from the answer; no download. `200`: stored as before, validators replaced.
- Invalidation (050) marks stale: metadata, every file of a raw proxy, and artifacts that have a validator (their revalidation is one request each). Artifacts without a validator keep their TTL: the only way to check them would be to download them again, and an artifact by version or digest does not change.

### Rebuild metadata

- API `POST /api/v1/repositories/{name}/rebuild-metadata`, job `repo-rebuild-metadata`, audit `repository.rebuild-metadata`, UI button "Rebuild metadata" (spec 050 holds the rules).

### Recover more

- PyPI: an added entry takes `requires-python` from the file's metadata (wheel `*.dist-info/METADATA`, sdist `PKG-INFO`).
- Maven: version-level metadata of a SNAPSHOT is merged with its stored timestamped files (created when missing; entries without a file dropped; latest timestamp and build number recomputed when they change).
- npm: the job log names each recreated packument and each re-added version: their dist-tags other than `latest` and deprecations cannot be recovered (`npm dist-tag add`, `npm deprecate`). A packument holds no readme (publish does not keep it), so none is lost.
- Every format: an index whose blob is missing, or that does not parse, is recreated from the stored files and logged. Other storage errors fail the job (nothing is overwritten).
- A package whose own content is missing (row without blob, a restore from mismatched backups) is not added to the index and is logged ("its stored content is missing; not listed"); the rest is listed. npm, helm, apk, apt, yum; PyPI lists the file without `requires-python` (its checksum and size are on the row). Entries already in the index are checked against their blobs only by a content check (spec 052).

## Tasks

- [x] Validators column, conditional GET, 304 handling, invalidation of artifacts + tests
- [x] Rename to rebuild metadata (API, job, audit, UI, OpenAPI, docs)
- [x] PyPI requires-python, Maven SNAPSHOT metadata, npm log + tests
- [x] Unreadable index recreated (maven, npm, pypi, helm, apk, apt, yum) + tests
- [x] e2e (`TestRevalidate`: 304 downloads nothing, a change is fetched); docs 002, 005, 010, 050, README

## Handoff

- Done.
- Served assets and generated metadata carry `Last-Modified` = `last_verified` (it moves with every overwrite; `created_at` did not, so `If-Modified-Since` alone could confirm replaced content). A 304 counts as `miss` in `rsg_proxy_cache_requests_total`; `rsg_upstream_bytes_total` shows what was saved.
- Maven SNAPSHOT: one `snapshotVersion` per classifier and extension, at its newest build (latest timestamp, then build number); `updated`/`lastUpdated` from the file name's timestamp, as Maven writes them. SNAPSHOTs with plain `-SNAPSHOT` file names are left as they are. A metadata document with nothing to rebuild it from is logged and left as is.
- apk, apt: an entry whose file path is not valid UTF-8 or holds a NUL byte is junk and dropped (no stored file can have it); other text, Latin-1 control fields included, is kept as uploaded.
- PyPI: `requires-python` read from `.whl`, `.zip`, `.tar.gz`, `.tgz`, `.tar.bz2`; a file whose blob is missing is listed without it.
- Limits:
  - Maven: a file with a dotted classifier no entry names yet is split at the first dot.
  - PyPI: a read error inside an archive gives no `requires-python`, kept by later runs.
