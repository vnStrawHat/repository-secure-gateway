# 021: Operations screens

Status: Done · Updated: 2026-12-02

## Context

Phase 4 item of [005](../005-implementation-plan/spec.md): the administrator screens for what already runs without a UI. Tasks and jobs (002 §10, spec [007](../007-m2-blob-jobs/spec.md)), the audit log (spec [008](../008-m3-security/spec.md)), blob stores (spec [009](../009-m4-repos-api/spec.md) API) and the OpenAPI document. 004 screens S16 (without the repository move, a later spec), S17, S18, S20.

## Goals / Non-goals

Goals:
- Tasks: list scheduled tasks with schedule, next run and last job; run a task now; job history per task or overall, with status, duration, error and log.
- Audit log: newest first, filtered by actor, action, target and time range, paged by cursor.
- Blob stores: list with usage (blob count, bytes, repositories), create file or S3 store, delete an unused store.
- API reference: the OpenAPI document rendered as a browsable list of operations.

Non-goals: exporting the audit log; moving a repository between stores (own spec); an interactive "try it" API console.

## Design

### API

| Route | Permission | Detail |
|---|---|---|
| `GET /api/v1/tasks` | tasks:read | `[{name, type, schedule, enabled, next_run_at, last: {id, status, finished_at}?}]` |
| `POST /api/v1/tasks/{name}/run` | tasks:edit | queues a job with the task's type and config → 202 `{id}`; 409 when a job of that task is already queued or running; audited `task.run` |
| `GET /api/v1/jobs?task=&status=&q=&before=&limit=` | tasks:read | newest first, `q` = text looked for in the task name, the type and the error, or a job id (059), `limit` ≤ 200 (default 50), `before` = job id cursor: `[{id, task, type, status, run_at, started_at, finished_at, error}]` |
| `GET /api/v1/jobs/{id}` | tasks:read | the list item plus `log` |
| `GET /api/v1/audit?actor=&action=&target=&from=&to=&before=&limit=` | audit:read | `action` is a prefix (`user.` matches `user.create`), `target` matches `target_id` exactly; `before` = entry id cursor; `[{id, ts, actor, client_ip, action, target_type, target_id, details}]` |
| `GET /api/v1/audit/actions` | audit:read | The distinct actions the log holds, sorted: `["auth.login", …]` ([066](../066-list-foot/spec.md)) |
| `GET /api/v1/blob-stores` | blobstores:read | existing; each item gains `usage: {blobs, bytes, repositories}` |

### UI

- `/tasks`: tasks table (name, schedule in plain words next to the cron text, next run, last status badge, Run now) and a job history table below (filter by task and status, newer/older paging); clicking a job opens a side sheet with times, error and log in monospace.
- `/audit`: filter bar (actor, action picked from the log's actions, target, from, to), table (time, actor, IP, action, target, details collapsed as JSON), "Older" button.
- `/blob-stores`: table (name, type, location, blobs, size, repositories), create dialog (file: path; S3: endpoint, region, bucket, prefix, access key, secret key write-only, path style), delete confirm (refused while repositories use it).
- `/api-reference`: operations grouped by tag, method badge, path, summary; expanding shows parameters and request/response schema names. Rendered from `/api/v1/openapi.json` with no new dependency.
- Sidebar group Administration gains Tasks, Audit log, Blob stores, API reference, each behind its read permission (API reference: any signed-in user).

### Schedules and cancel (spec 034)

- Task schedules (cron and enabled) are editable on the Tasks screen and through `PUT /api/v1/tasks/{name}`. Intel sync tasks keep their schedule on the intel source (409 here). Startup no longer resets an edited schedule.
- Queued and running jobs can be cancelled from the job dialog (`POST /api/v1/jobs/{id}/cancel`). A running job stops at its handler's next context check and ends `cancelled`. Blob store moves cannot be cancelled.

## Tasks

- [x] Spec
- [x] API (tasks, jobs, audit, blob store usage) + tests, OpenAPI
- [x] UI: Tasks, Audit log, Blob stores, API reference
- [x] dev check; 004/005 updates, Handoff

## Verification

1. `scripts/test.sh -count=1` passes; UI typecheck, tests and build pass.
2. On the dev gateway: Run now on `blob-gc` creates a job that succeeds and shows its log; a second Run now while it is queued answers 409; the audit screen filtered by `task.` shows the run; blob store usage matches `SELECT count(*), sum(size) FROM blob`; a new file store can be created and deleted; API reference lists every route in `api.go`.

## Handoff

- Verification 2 passed on the dev gateway (`.tmp/p4ops.sh`, gitignored): Run now on `blob-gc` queued job 7, a second Run now answered 409, the job succeeded with its log; the audit filter `task.` lists the runs; blob store usage matched `SELECT count(*), sum(size) FROM blob` (864 blobs); a file store was created and deleted; every route in `api.go` has an operation in `openapi.json`. Screens checked in headless Chrome, no console errors.
- UI: the job detail is a dialog (no side panel component); jobs and audit page with Newer/Older (no totals); the API reference groups operations by the first path segment (the document has no tags) and has a filter box; audit filters refetch on each keystroke.
