# 023: Cleanup policies

Status: Done · Updated: 2026-12-02

## Context

Phase 4 item of [005](../005-implementation-plan/spec.md); 001 §7 asks for cleanup by last download, publish date and regex. Removing a component deletes its assets; the blobs they referenced become unreferenced and `blob-gc` deletes them later (spec [007](../007-m2-blob-jobs/spec.md)), so cleanup never touches blob stores directly.

## Goals / Non-goals

Goals:
- Named cleanup policies with criteria, each attached to any number of hosted or proxy repositories of its format.
- Daily task `cleanup` removes, per repository, the components matched by any attached policy; job log and one audit entry per repository with counts.
- Preview (dry run) of a policy on one repository: count, bytes, the first 20 components.
- UI: Cleanup policies screen; Cleanup tab on hosted and proxy repository detail (attached policies, preview, last run).

Non-goals: per-policy schedules.

## Design

### Schema (migration 00012)

```sql
cleanup_policy(id, name TEXT UNIQUE, format TEXT /* maven|npm|pypi|go */, description TEXT,
               last_downloaded_days INT NULL, published_days INT NULL, path_regex TEXT NULL,
               created_at, updated_at)
cleanup_policy_repo(policy_id → cleanup_policy ON DELETE CASCADE, repo_id → repository ON DELETE CASCADE,
                    PRIMARY KEY (policy_id, repo_id))
```

### Criteria

A policy needs at least one criterion; all set criteria must hold:
- `last_downloaded_days = N`: no download in the last N days (a never-downloaded component counts from its creation).
- `published_days = N`: stored more than N days ago (`component.created_at`: upload for hosted, first cache for proxy).
- `path_regex`: a POSIX regular expression (Postgres `~`) that at least one of the component's asset paths matches; paths start with `/` (`/is-odd/-/is-odd-1.0.0.tgz`). Validated by compiling it in Postgres on save.

N is 1..3650. A component matched by any attached policy is removed, except one with a malicious finding: it stays as evidence for Malware exposure (it is blocked on download anyway).

### Run

Task `cleanup` (daily 01:30, Run now from the Tasks screen): for each repository with attached policies, delete matching components in batches of 500 (`DELETE FROM component … RETURNING`), log counts and bytes, write audit `cleanup.run` (actor `system`, target the repository, details `{components, bytes, policies}`). Proxies refetch a removed version on the next request; hosted repositories lose it.

### API

| Route | Permission | Detail |
|---|---|---|
| `GET /api/v1/cleanup-policies` | repositories:read | `[{name, format, description, last_downloaded_days, published_days, path_regex, repositories}]` |
| `POST /api/v1/cleanup-policies` | repositories:edit | 201; 422 field errors; 409 duplicate name |
| `GET/PUT/DELETE /api/v1/cleanup-policies/{name}` | repositories:read / edit | PUT changes everything but name and format; `repositories` must be hosted or proxy of the policy's format |
| `GET /api/v1/cleanup-policies/{name}/preview?repository=` | repositories:read | `{components, bytes, sample: [{namespace, name, version, created_at, last_downloaded}]}` |

All writes audited (`cleanup_policy.create|update|delete`).

### UI

- `/cleanup`: table (name, format, criteria in words, repositories), create/edit dialog (name, format, description, the three criteria each with a checkbox, repositories multi-select filtered by format), delete confirm, Preview per repository.
- Repository detail, hosted and proxy: Cleanup tab listing the attached policies with their criteria, Preview, and the last `cleanup` job (status, finished, link to the Tasks screen). Attaching is done on the policy.
- Sidebar Administration gains Cleanup policies (`repositories:read`).

### More criteria and Docker (spec 036)

`release_type` (pre-releases or releases only), `retain` (keep the newest N versions of each name) and `keep_regex` (always keep matching paths). Docker tags are cleaned too, and the images only they reached go with them: see [036](../036-cleanup-criteria-docker/spec.md).

### Hosted indexes after a run (spec 034)

After removing from a hosted repository, the run rewrites the indexes of the names it touched, keeping what is still stored:
- Maven `maven-metadata.xml`, with latest and release recomputed and the stored checksums rewritten;
- the npm packument, with dist-tags repaired;
- the PyPI project page.

An index with nothing left is deleted, along with the version-level metadata of removed SNAPSHOTs. A failed rewrite is logged in the job and repaired by the next run.

## Tasks

- [x] Spec
- [x] migration, policies, preview, run task + tests, OpenAPI
- [x] UI: Cleanup policies, repository Cleanup tab
- [x] dev check; 002/004/005 updates, Handoff

## Verification

1. `scripts/test.sh -count=1` passes; UI typecheck, tests and build pass.
2. On the dev gateway: a policy `old-npm` (npm, path regex `^/is-number/`) attached to `npm-proxy` previews 1 component; Run now on `cleanup` removes it, the audit log shows `cleanup.run`, Browse no longer lists it, and the tarball through `npm-public` is fetched again.

## Handoff

- Verification 2 passed on the dev gateway (`.tmp/p4clean.sh`, gitignored): preview 1, job log `npm-proxy: removed 1 components, 3730 bytes`, preview 0 afterwards, refetch 200.
- UI: `/cleanup` (Administration, `repositories:read`; edit with `repositories:edit`), per-repository Preview, and a Cleanup tab on hosted and proxy non-Docker repositories showing attached policies and the last global run (needs `tasks:read`). A new policy starts with "not downloaded for 90 days". No regex check in the browser (Postgres and JavaScript regex differ); the server answers 422.
