# 050: Rebuild metadata and invalidate cache

Status: Done · Updated: 2026-12-04

## Context

- The user asked for two repository actions: proxy → both, hosted → rebuild metadata, group → invalidate cache.
- Hosted indexes are stored assets changed one entry at a time on upload and delete; cleanup's reindexers (034) only drop entries of removed components. Nothing re-adds an entry or recreates a missing index.
- Proxies store upstream bytes as they arrive (`asset.last_verified`, TTLs on the proxy); not-found answers are remembered in memory. Signed or parsed indexes of apk, apt, yum, helm and the PyPI root are derived in memory from the stored copies.
- Groups store nothing: their merged indexes are derived per request (or in memory) from their members.

## Definitions

- **Invalidate cache:** stop trusting what was fetched from upstream; the next request for it goes upstream.
- **Rebuild metadata:** make the indexes the gateway derives match the artifacts it already stores, with no upstream contact.

## Goals / Non-goals

Goals:
- Proxy: invalidate cache and rebuild metadata. Hosted: rebuild metadata. Group: invalidate cache, applied to every proxy behind it (nested groups and offline members included).
- Hosted rebuild merges: entries for stored artifacts missing from the index are added, entries without an artifact are dropped, a missing index is created. What only the client knew (npm dist-tags, times, deprecations; PyPI requires-python, yanked; Maven metadata the client wrote) is kept from the existing index.

Non-goals:
- Deleting cached files: invalidation marks stale (it deletes nothing): metadata, not-found answers, every file of a raw proxy (no metadata, files can change), and artifacts with an upstream validator, checked with one conditional request each (spec 051). Artifacts without a validator keep their TTL (by version or digest they do not change).
- Raw and Docker hosted repositories, and Go: no index. The action is not offered.

## Design

### Invalidate cache (synchronous)

- Column `repository.cache_invalidated_at`. `POST /api/v1/repositories/{name}/invalidate-cache` (repo-admin edit on the repository) sets it to now on the repository (proxy) or on every proxy behind it (group); audited `repository.invalidate-cache` with the proxies in the details. Hosted: 409.
- `Fetcher.fresh`: an asset invalidation covers (above) verified before `cache_invalidated_at` is stale, ahead of the TTL (a TTL of -1 included). Stale copies are not deleted: when upstream is unavailable they are still served.
- Not-found answers: the repository write gives every repository a new in-memory record, which the not-found cache is keyed by, so they are forgotten.

### Rebuild metadata (background job)

- `POST /api/v1/repositories/{name}/rebuild-metadata` (repo-admin edit) queues job `repo-rebuild-metadata` and audits `repository.rebuild-metadata` in one transaction; one queued or running job per repository; 202 with the job's id (the one already queued, if any). Group: 409; a format without an index: 409.
- `format.Rebuilder` per format, registered like the cleanup reindexers. Hosted: the merge above, under the lock uploads take, using the asset's stored time where the index records one (a second run writes the same bytes). Proxy: drops the indexes derived in memory from the stored copies, so the next request derives them again; formats that derive none have nothing to do and the job says so.
- A hosted rebuild can also check stored content (`{"check_content": true}`, spec 052).

### UI

- Repository detail header: "Invalidate cache" (proxy, group) and "Rebuild metadata" (proxy, hosted with an index), behind repo-admin edit, each with a confirmation. Rebuild links to its job.

## Tasks

- [x] Column, Fetcher check, invalidate API + tests (proxy, group, a cached 404, TTL -1)
- [x] Rebuilder type, job, API + tests
- [x] Hosted rebuilders: maven, npm, pypi, helm, apk, apt, yum + tests (an entry removed from the index comes back, a second run writes nothing)
- [x] Proxy rebuild: drop derived in-memory indexes (apk, apt, yum, helm, pypi)
- [x] UI actions + tests
- [x] e2e; docs 005, README

## Verification

1. `scripts/test.sh -count=1` passes; UI typecheck, tests and build pass.
2. `scripts/e2e.sh` passes.

## Handoff

- Done. Per format (`<fmt>/rebuild.go`):
  - maven: versions from the stored artifacts merged into `maven-metadata.xml` (latest, release, lastUpdated recomputed when they change; existing checksum files rewritten); group-level plugin metadata left alone.
  - npm: versions read from `package/package.json` in each stored tarball, times from the asset; dist-tags, deprecations and other fields kept.
  - pypi: files listed from the stored packages, upload time from the asset; requires-python and yanked kept on existing entries.
  - helm, apk, apt, yum: entries built as upload builds them, time from the asset.
- Limits:
  - What only the client sent is lost when the whole index was deleted: npm dist-tags other than `latest`, deprecations, publish times; PyPI requires-python and yanked of added entries.
  - Maven metadata elements outside the model are dropped when a document is rewritten (as cleanup already did); a new document gets no stored checksum files (served checksums are computed).
  - npm unpublish is two requests; a rebuild between them re-adds the version.
  - The upload locks of maven, npm and pypi became package-level so rebuild and upload share them; a Maven client's metadata PUT now takes its artifact's lock too.
- Checked by e2e: rebuilding the hosted repositories real clients (mvn, npm, pip, helm, apk, apt, dnf) published to changes no stored index.
  - apk proxy rebuild also forgets which packages were verified for every repository (keyed by digest, not repository).
