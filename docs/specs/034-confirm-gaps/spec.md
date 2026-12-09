# 034: Gaps from the decision review

Status: Done · Updated: 2026-12-03

## Context

The user reviewed the "Decisions to confirm" list of [005](../005-implementation-plan/spec.md) and asked for four changes:

1. Docker pulls by digest must pass the policy (016, 018).
2. Content scopes must filter what users see, not only what they download (024, 022).
3. `allow_once` on Maven must refuse a redeploy of an existing SNAPSHOT path (011).
4. Close three gaps:
   - the PyPI root index `/simple/` (014);
   - editable task schedules and job cancel (021);
   - hosted indexes rewritten after cleanup (023).

## Goals / Non-goals

Goals: the six changes above, with tests, UI where a screen exists, and the specs they touch updated.

Non-goals:
- Policy on Docker blobs. Blobs are content-addressed and need a manifest to make an image; the manifest is the gate.
- Scope filtering of the dashboards (Overview, Risk, Malware exposure). They need the system permission `policy:read`, which is global by design.
- Per-policy cleanup schedules.

## Design

### 1. Docker manifests by digest

Today `getManifest` runs `Enforce` only for a tag. For Docker, `Enforce` has no advisories, so the check it skips for a digest is the repository whitelist (image pattern + tag glob). The image rules (`checkImage`) already run for digests.

A manifest GET or HEAD by digest (not the scanner's internal token) passes when one of these holds:
- `Check(image, version = "sha256:…")` allows. This covers no whitelist, an image listed with tags `*` (or empty), and an entry whose tag glob matches the digest string.
- A tag of the same image in the holder that the policy allows has that digest as its manifest, or is an index (manifest list) that lists that digest. A multi-arch pull of an allowed tag fetches its platform manifests by digest, and these must pass.

Otherwise the request is answered 403 `DENIED` with the reasons of the digest check. It is audited and counted through `Enforce`, like a tag.

The tag scan reads only tags whose own check allows. It looks at the stored tag assets of `/<image>/manifests/` in the holder, and reads a tag's manifest only when it is an index. For a proxy, only tags pulled through the gateway are known. So under a tag-restricted whitelist, a digest that was never reached through an allowed tag is refused.

### 2. Content scopes filter search and browse

- `authz.PathRegex(pattern)` turns a scope pattern into an anchored regular expression that both Go (RE2) and PostgreSQL (ARE) accept, and that matches exactly what `PathMatch` matches:
  - `**` → `(?:/[^/]*)*`; `*` → `[^/]*`; `?` → `[^/]`;
  - classes become bracket expressions that never match `/`; `\x` is a literal.
  - A test runs one table of patterns and paths through `PathMatch`, Go's regexp and PostgreSQL `~`. It includes classes with `]`, `-` and `^`, and escaped letters.
- `authz.Scope(privs, perms…) (paths []string, all bool)` tells which paths the privileges that grant any of the perms (repository-level) limit them to:
  - `all` when one of them has no `paths` (or is a wildcard or `repo-admin` privilege);
  - the union of the patterns otherwise.
- The visibility perms are the ones `canSee` and the router use: `repo … browse`, `repo … read`, `repo-admin … read`.
- `browse.Scope{IDs []int64; Res []string}` lists the scoped leaf ids and, for each, one combined regex. Leaves not listed are unrestricted.
  - A component of a scoped leaf is visible when one of its assets' paths matches its regex.
  - A file (file detail) is visible when its own path matches.
  - Search (items, total, facets, sha256 lookup), the tree (all levels), the node detail and the component screen apply it in SQL.
- Which privileges count:
  - Search: a leaf's scope is the union over the repositories through which the caller sees it (itself, and each visible group holding it).
  - Tree, node and component screen: the scope of the repository being viewed.
  - Image scans: the request path `/<image>/manifests/<ref>` must be readable.
  - These are the same patterns the router applies to downloads. The stored asset path equals the request path the documented examples use in every format: Maven, npm tarballs, PyPI `/packages/…` and `/simple/…`, Go `/<module>/@v/…`, Docker `/<image>/…`. A test per format checks it.

### 3. Maven `allow_once` and SNAPSHOT

- `allow_once` refuses an existing artifact path with 409 for SNAPSHOT versions too.
- Unique (timestamped) snapshot deploys write new paths, so `mvn deploy` of a SNAPSHOT keeps working.
- `maven-metadata.xml` and its checksums stay writable.
- The per-artifact deploy lock (032) now applies to snapshots as well.

### 4a. PyPI root index

`GET /simple/` on hosted, proxy and group:
- Hosted: the normalized names of the stored project pages (`/simple/<name>/` assets).
- Proxy: the upstream `/simple/` fetched as metadata (metadata TTL), stored as fetched; names read from JSON (PEP 691) or HTML.
- Group: the union over the members. A member that is unavailable is skipped.
- Rendered as PEP 503 HTML (`<a href="<name>/">`) or PEP 691 JSON (`{"meta": {"api-version": "1.0"}, "projects": [{"name": …}]}`), by `Accept` as for project pages.
- The list is not filtered by the policy: a name says nothing about a version.
- A caller scoped to some projects gets 403 on `/simple/`, since the router checks the path.
- The upstream root of the public index is large (hundreds of thousands of names, tens of MB). Two caches in memory:
  - the parsed name list per proxy, keyed by the stored copy's sha256;
  - the rendered page per repository and content type, keyed by its leaves' state.
  With 500,000 names, building takes about 0.7 s and 440 MB of allocation once per upstream refresh; a cached request takes about 30 ms.

### 4b. Task schedules and job cancel

- `PUT /api/v1/tasks/{name}` with `{"schedule": "<cron>", "enabled": bool}`:
  - needs `tasks:edit`; audited `task.update`;
  - 422 for a bad cron;
  - 409 for `intel-sync:*` tasks, whose schedule belongs to the intel source (017).
- `EnsureTask` at startup creates a missing task and updates its type and config, but no longer resets the schedule of an existing task. A schedule edited by an administrator survives restarts. A changed default in code reaches new installs only.
- `POST /api/v1/jobs/{id}/cancel`:
  - needs `tasks:edit`; audited `job.cancel`;
  - 409 when the job is finished;
  - a queued job becomes `cancelled` at once.
- Cancelling a running job:
  - It is marked `cancel_requested_at`.
  - Each worker checks its running job every 2 s and cancels the job's context.
  - The job ends `cancelled` (with its log so far) once the handler returns.
  - Handlers stop at their next context check. A handler that finishes anyway still ends `cancelled`, since the result can be partial.
  - A process shutdown still ends running jobs as before (failed, "interrupted"), not `cancelled`.
- Not cancellable (409): `move` jobs. A move owns the repository's `moving` state and resumes at startup (028).
- A cancelled Docker scan leaves its image `pending`. It is queued again at the next start or the next scanner database update (031).
- Every status list knows `cancelled`: the jobs filter, the OpenAPI enum and the UI badge. The "already queued or running" checks are unchanged.
- Migration `00017_job_cancel.sql`: status `cancelled` in the check constraint, column `cancel_requested_at`.
- UI (Tasks screen):
  - an Edit action per task opens a dialog: cron, enabled, the readable form of the cron;
  - queued and running jobs get a Cancel action in the job dialog (not for moves);
  - `cancelled` has its own badge.

### 4c. Hosted indexes after cleanup

`cleanup.Store.Run` collects the names it removed from in each repository (`DELETE … RETURNING namespace, name`). It then calls the reindexer registered for the repository's format, for hosted repositories. A reindexer keeps what is still stored, rather than subtracting what was removed, which also repairs indexes left stale by earlier runs:
- **Maven:** for each group:artifact touched:
  - the artifact-level `maven-metadata.xml` keeps only versions that still have a component (`Metadata.Filter`, latest and release recomputed);
  - with no version left, it and its checksum files are deleted;
  - otherwise its existing `.md5`, `.sha1`, `.sha256` and `.sha512` are rewritten;
  - a SNAPSHOT version with no component left loses its version-level metadata and their checksums.
- **npm:** the packument keeps only versions that still have a component (`Packument.Filter`, dist-tags repaired). With none left, it is deleted.
- **PyPI:** the project page keeps only files whose `/packages/` asset is still stored. With none left, it is deleted.

A publish at the same moment can race the rewrite; the next publish writes the index again. A failed reindex is logged in the job and does not undo the removal.

## Tasks

- [x] Spec
- [x] 1 Docker digest check + tests
- [x] 2 `PathRegex`, `Scope`, browse/search/components/image-scans filtered + tests
- [x] 3 Maven `allow_once` SNAPSHOT + test
- [x] 4a PyPI root index + tests
- [x] 4b task update, job cancel (migration, runner, API, OpenAPI, UI) + tests
- [x] 4c cleanup reindex (Maven, npm, PyPI) + tests
- [x] e2e cases (032 suite); specs 004/005/007/011/014/016/018/021/022/023/024 updated; Handoff

## Verification

1. `scripts/test.sh -count=1` passes; UI typecheck, tests and build pass.
2. `scripts/e2e.sh` passes. New real-client cases: `wslc pull` by digest of an image outside the whitelist is refused while a listed tag's digest pulls; a scoped user's search and tree show only their packages; cleanup deletes the metadata of a removed Maven artifact; `mvn deploy` of a SNAPSHOT twice still works.
3. Unit tests cover the rest:
   - the multi-arch sequence (index by tag, platform manifests by digest) on hosted, proxy and group, and untagged digests (`docker/digest_test.go`);
   - the regex on Go and PostgreSQL;
   - a same-path SNAPSHOT 409;
   - the root index in HTML and JSON on hosted, proxy and group;
   - the Maven, npm (plain and scoped) and PyPI reindexers;
   - a 500,000-name upstream root through proxy and group (`TestRootIndexLarge`, skipped with `-short`);
   - cancelling a queued and a running job.

## Handoff

- Done:
  - `scripts/test.sh -count=1` passes; the UI typecheck, tests (84) and build pass.
  - `scripts/e2e.sh` passes (all 12 groups, about 6 minutes, without `E2E_PG_CONTAINER`).
  - Not run: the database outage case (`E2E_PG_CONTAINER`) and `scripts/perf.sh`.
  - The Tasks screen changes (Edit dialog, Cancel job) are typechecked, unit-tested and built, but have not been opened in a browser.
- Choices made while building:
  - **Docker digests:** under a whitelist that lists tags, a digest passes only while an allowed tag (or its index) points at it. A pinned digest therefore stops working once its tag moves on. An entry whose tag pattern matches the digest string (`sha256:…`) allows that digest.
  - **Scopes:** the policy "why" endpoint (`/policy/check`) stays unscoped: it answers for any name and shows no stored content. Dashboards stay unscoped.
  - **Job cancel:**
    - A cancelled Docker scan leaves its image `pending` until the next start or scanner database update.
    - Handlers that ignore their context finish their work, then end `cancelled`.
  - **Cleanup:**
    - Maven metadata checksums are rewritten only where the client stored them; the others are computed when served.
    - A publish racing the rewrite can be lost from the index until the next publish or run.
  - **Task schedules:** a new default schedule in code reaches new installs only.
- Next: nothing open in this spec.
