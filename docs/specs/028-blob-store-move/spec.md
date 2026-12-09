# 028: Move a repository to another blob store

Status: Done · Updated: 2026-12-02

## Context

Phase 4 item of [005](../005-implementation-plan/spec.md); 001 §4 and 002 §6 ("Moving a repo to another blob store"). Blob stores and GC are spec [007](../007-m2-blob-jobs/spec.md); the Blob stores screen is spec [021](../021-operations/spec.md).

## Goals / Non-goals

Goals:
- An administrator moves a hosted or proxy repository (any format) to another blob store; a background job copies the content; progress is visible; an interrupted move resumes.
- Shared blobs (same content in other repositories of the source store) are copied, never taken away.
- Nothing is lost on failure: an asset points to its old copy until its new copy is committed.

Non-goals: moving several repositories in one request, throttling, deleting the source copies directly (blob-gc does it once they are unreferenced), moving between gateways.

## Design

- `Start` (one transaction): lock the repository; refuse groups, the current store, and a different target while moving; set `blob_store_id` = target and `status = moving`; queue job `repo-move-blobstore` with `{repository}`; audit `repository.move`. Starting again with the same target while moving queues a new job unless one is queued or running (resume after a failed job).
- From then on every new write (upload, cache fill, Docker push) goes to the target, since writes use the repository's store; reads follow each asset's own `store_id`. The repository therefore stays writable: the old design's read-only phase is not needed. Admin offline/online is refused while moving (existing rule).
- The job loops over `(store_id, sha256)` pairs of the repository's assets not on the target, 100 at a time:
  - If the target already has the blob (row locked first so GC skips it, then the object checked), repoint the assets.
  - Else stream the object from the source into a target temp write, check that its sha256 matches, then in one transaction upsert the target blob row, commit the object and repoint the assets (`UPDATE asset … WHERE store_id = source AND sha256 = …`, so an asset rewritten meanwhile is left alone).
  - When nothing is left: `status = active`.
- At startup, every repository still moving without a queued job gets one (a job running when the process stopped is marked interrupted by the runner).
- Old copies are removed by `blob-gc` once no asset references them.

| Route | Permission | Detail |
|---|---|---|
| `POST /api/v1/repositories/{name}/move` | repositories:edit | `{blob_store}` → progress; 404 unknown repository or store; 409 group, same store, or moving elsewhere |
| `GET /api/v1/repositories/{name}/move` | repositories:read | `{moving, blob_store, remaining_files, remaining_bytes, job: {id, status, error}}` (latest move job) |

UI: on the repository Settings tab, a "Move to another blob store" action (store picker, confirmation) and, while moving, a progress line (remaining files and size, refreshed) with a link to the job in Tasks.

## Tasks

- [x] Spec
- [x] start, job, resume, progress API + tests, OpenAPI
- [x] UI: move action and progress
- [x] dev check (file store → S3 store on SeaweedFS); 002/004/005 updates, Handoff

## Verification

1. `scripts/test.sh -count=1` passes: refusals (group, same store, unknown store, other target while moving), resume while moving, reads and writes while moving, shared blob copied (the other repository keeps its copy), second run is a no-op, audit.
2. On the dev gateway: `maven-hosted` (file store) moves to an S3 store on `rsg-s3` and back; progress reaches 0; every file still downloads with the same sha256.

## Handoff

- Verification 2 passed (`.tmp/p4move.sh`, gitignored): 9 assets of `maven-hosted` to `s3-move` (bucket `rsg-move` created with `weed shell`), paths and sha256 unchanged, 9 downloads match; then back to `file-default`, 0 mismatches. Old copies wait for `blob-gc` (grace period).
- UI: Settings tab → Storage section (hosted and proxy) with "Move to another blob store" (`repositories:edit`), and while moving a progress line refreshed every 3 s, a Tasks link and Resume. The status badge reads "Moving" (the repository stays writable). Starting or finishing a move reloads the repository (unsaved Settings edits are dropped).
