# 036: Cleanup criteria and Docker cleanup

Status: Done · Updated: 2026-12-03

## Context

Phase 6 of [005](../005-implementation-plan/spec.md).
- Cleanup policies ([023](../023-cleanup/spec.md)) match on last download, publish date and a path regex.
- Teams also need two more things:
  - removing pre-releases (or only releases);
  - keeping the newest N versions of each package.
- Docker repositories have no cleanup. `docker-gc` removes only layers no stored manifest references, so old tags and their images stay forever.

## Goals / Non-goals

Goals:
- Policy fields `release_type`, `retain` and `keep_regex`.
- Docker as a cleanup format, on hosted and proxy repositories. Removing a tag frees its image once nothing else references it.
- The preview shows exactly what a run removes.

Non-goals:
- Ordering "newest" by version order: the store has no per-format version order in SQL, so N counts by stored date.
- Removing digest manifests that no cleanup touched (for example, the old image of a moved tag). Pinned digests keep working.

## Design

### Schema (migration 00018)

```sql
ALTER TABLE cleanup_policy
  ADD COLUMN release_type TEXT NULL CHECK (release_type IN ('prerelease', 'release')),
  ADD COLUMN retain INT NULL,       -- 1..1000
  ADD COLUMN keep_regex TEXT NULL;  -- validated by compiling it in PostgreSQL
```

### Criteria

All set criteria must hold, as before. A policy needs at least one of `last_downloaded_days`, `published_days`, `path_regex`, `release_type` or `retain`.

| Field | Matches a component when |
|---|---|
| `release_type: prerelease` | its version is a pre-release (table below) |
| `release_type: release` | its version is not a pre-release |
| `retain: N` | at least N newer versions of the same name are stored in the repository. Newer means later `created_at`, ties broken by id. `retain` alone removes everything but the newest N. |
| `keep_regex` | (exclusion, not a criterion) no asset path of the component matches: e.g. `/manifests/(latest|stable)$` keeps those Docker tags |

| Format | Pre-release |
|---|---|
| maven | version ends in `-SNAPSHOT` |
| npm, go | semver with a pre-release part (`1.0.0-rc.1`; Go pseudo-versions) |
| pypi | PEP 440 pre or dev release (`1.0a1`, `1.0rc2`, `1.0.dev3`) |
| docker | not available (refused on save) |

- Last download of a component now also counts downloads of any asset in the same repository with the same content (sha256). This is what makes a Docker tag's age right when its image is pulled by digest.

### Docker

- Components are tags: name = image, version = tag, one asset `/<image>/manifests/<tag>`.
- `published_days` is the date the tag was first stored. A tag that moves keeps that date, so exclude moving tags with `keep_regex`.
- `path_regex` and `keep_regex` see `/<image>/manifests/<tag>`.
- After a run removes tags, the Docker release step deletes, per removed tag:
  - the digest manifest it pointed to;
  - for an index, the child manifests too.

  It skips any of these that a remaining tag of the image still reaches, directly or through an index.
- The run collects the removed tags' digests before deleting them. Reindexers now get a `Removed{Names, SHA256s}`.
- The release step runs for hosted and proxy repositories. The other formats' reindexers still act on hosted only.
- `docker-gc` now sweeps unreferenced layers in proxy repositories too, not only hosted. It already removed the scans of manifests no longer stored. Layers are removed one day after they were stored, as before.

### API and UI

- The policy JSON gains `release_type`, `retain` and `keep_regex`. OpenAPI is updated.
- Policy dialog:
  - Docker is selectable as a format;
  - "Release type" (Any / Pre-releases / Releases) is hidden for Docker;
  - "Keep the newest N versions" and "Always keep paths matching" are added;
  - the criteria text describes each.
- The Docker repository detail gets the Cleanup tab.

## Tasks

- [x] Migration, store, matches, preview, run: `Removed`, reindexers for all types
- [x] Docker release step, `docker-gc` on proxies
- [x] API, OpenAPI; UI dialog, criteria text, Docker Cleanup tab
- [x] Tests: criteria per format, retain, keep regex, Docker tag removal frees the manifest and then the layers, pinned digest of a kept tag still pulls
- [x] Docs: 002, 016, 023, 005; Handoff

## Verification

1. `scripts/test.sh -count=1` passes; UI typecheck, tests and build pass.
2. Unit tests:
   - Pre-release and release matching for each format.
   - `retain: 2` keeps the two newest versions of each name.
   - `keep_regex` keeps what it matches.
   - The preview count equals what a run removes.
   - Docker:
     - after a run removes tag `1`, its manifest is gone, and `docker-gc` removes its layers;
     - tag `2`, which shares a layer with `1`, still pulls by tag and by digest;
     - a multi-arch tag's child manifests go with it.
3. `scripts/e2e.sh` passes. Case "O6 cleanup of old tags" in `TestDocker` pushes `e2e/clean:1`, `2` and `latest`, then runs a policy with `retain: 1` and `keep_regex` for `latest`. Afterwards `wslc pull` of 1 and 2 fails, while `latest` and another image still pull.

## Handoff

- Done: unit tests, UI checks and the Docker e2e pass.
- Gotchas:
  - The last-download join on the same sha256 is limited to Docker. For the other formats, identical files under two components would otherwise share downloads.
  - Migration 00018 replaces two check constraints of 00012: the format list, and "one criterion".
  - `docker-gc` counts tag manifests as references, because a proxy may hold a single-arch manifest only under its tag.
- Next: nothing open.
