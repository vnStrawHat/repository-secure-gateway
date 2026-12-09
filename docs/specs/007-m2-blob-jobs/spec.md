# 007: M2 Blob stores and jobs

Status: Done · Updated: 2026-12-02

## Context

Second milestone of [005](../005-implementation-plan/spec.md). Content-addressed storage (002 §6) and the Postgres job system (002 §10) that every later milestone uses. Builds on M1 ([006](../006-m1-skeleton/spec.md)).

## Goals / Non-goals

Goals:
- File and S3 blob stores behind one interface, deduplicated by sha256.
- Blob rows in Postgres with the write order from 002 §6, and a GC that can never delete a blob an asset points to.
- Task scheduler + worker pool on Postgres; `blob-gc` as the first task.
- Blob store configuration in the DB, secrets encrypted with `secret_key`.

Non-goals: assets, repositories, REST API for blob stores (M4); moving a repo between stores (Phase 4); UI.

## Design

### Packages

| Package | Owner of | Notes |
|---|---|---|
| `internal/storage/blob` | `Store`, `TempWriter`, `Manager`, GC task | interfaces in `blob.go` (fixed below) |
| `internal/storage/blob/filestore` | File store | |
| `internal/storage/blob/s3store` | S3 store | `aws-sdk-go-v2` (`service/s3`, `feature/s3/transfermanager`: the older `manager` package is deprecated) |
| `internal/storage/blob/blobtest` | conformance suite `Run(t, store, tmpDir)` | every Store implementation runs the same cases |
| `internal/storage/blob/stores` | `Opener(box, tmpDir)`: blob_store row → Store | keeps `blob` free of an import cycle |
| `internal/platform/task` | scheduler, worker pool, job log | cron parsing: `robfig/cron/v3` |
| `internal/security/secret` | AES-256-GCM `Seal` / `Open` with `secret_key` | used for S3 keys now, all secrets later (002 §7.3) |

### Store contract (`internal/storage/blob/blob.go`)

```go
type Store interface {
    Create(ctx context.Context) (TempWriter, error)                        // temp file under data_dir/tmp, sha256 computed while writing
    Open(ctx context.Context, sha256 string) (io.ReadSeekCloser, int64, error) // ErrNotFound if missing
    Exists(ctx context.Context, sha256 string) (bool, error)
    Delete(ctx context.Context, sha256 string) error                        // missing object is not an error
    Check(ctx context.Context) error                                        // readiness: root writable / bucket reachable
}

type TempWriter interface {
    io.Writer
    Sum() (sha256 string, size int64)   // valid after the last Write
    Commit(ctx context.Context) error   // move to the final key; if it exists already, drop the temp copy
    Abort() error                       // safe after Commit (no-op)
}
```

**One temp design for both stores:** the temp copy is always a local file under `<data_dir>/tmp`, hashed while written.
- File: `Commit` renames it to `<root>/blobs/ab/cd/<sha256>` (`ab`, `cd` = first two byte pairs). If the target exists, the temp file is removed. Rename into an existing path is not relied on (Windows).
- S3: `Commit` does `HeadObject` on `<prefix>blobs/ab/cd/<sha256>`; if absent, uploads with the multipart uploader; then removes the temp file. No S3 temp keys, no `CopyObject`, and an already stored blob costs no upload.
- S3 `Open` returns a seeker that issues ranged `GetObject` calls lazily (needed for `http.ServeContent` / Range).

This replaces the S3 temp-key design in 002 §6 (update it in this milestone).

### Blob manager and write order

Tables (migration `00002_blob.sql`):
```sql
blob_store(id BIGSERIAL PK, name TEXT UNIQUE NOT NULL, type TEXT NOT NULL CHECK (type IN ('file','s3')),
           config JSONB NOT NULL, created_at TIMESTAMPTZ NOT NULL DEFAULT now())
blob(store_id BIGINT REFERENCES blob_store, sha256 TEXT, size BIGINT NOT NULL,
     created_at, last_touched TIMESTAMPTZ NOT NULL DEFAULT now(), PRIMARY KEY (store_id, sha256))
```
- `Manager` loads stores from `blob_store` at startup (`Store(id)`, `ByName(name)`), and creates `file-default` at `<data_dir>/blobs` when the table is empty.
- `Manager.Commit(ctx, tx pgx.Tx, storeID, tw)` performs 002 §6 steps 2–3 inside the caller's transaction: `INSERT … ON CONFLICT DO UPDATE SET last_touched = now()` (row lock), then `tw.Commit`. The caller writes the asset (step 4) in the same `tx` and commits. If `tw.Commit` fails, the caller rolls back.
- Assets (M4) reference `blob` with a foreign key `ON DELETE RESTRICT`. That FK **is** the "still referenced" check.

**GC (`blob-gc` task):** for each `blob` with `last_touched < now() - grace` (default 1 h), one transaction:
1. `SELECT … FOR UPDATE SKIP LOCKED` the row.
2. `DELETE` the row. A foreign-key violation means it is referenced: roll back, skip.
3. `Store.Delete` the object; on error roll back.
4. Commit.

A writer that reuses the blob must upsert the row first, so it either waits on GC's lock (and then inserts a fresh row and re-creates the object) or makes GC skip it. A commit failure after step 3 leaves an unreferenced row without an object; the next writer of that content re-creates the object, so no asset ever points to a missing object.

GC also removes `<data_dir>/tmp` files older than the grace period.

### S3 store config

`blob_store.config` for `s3`: `endpoint` (empty = AWS), `region`, `bucket`, `prefix`, `path_style` (bool), `access_key`, `secret_key` (sealed with `internal/security/secret`, stored as `"sealed:<base64>"`). File config: `path`.

### Jobs (`internal/platform/task`)

Migration `00003_task.sql`:
```sql
task(id BIGSERIAL PK, type TEXT NOT NULL, name TEXT UNIQUE NOT NULL, schedule TEXT NOT NULL,  -- cron, 5 fields
     config JSONB NOT NULL DEFAULT '{}', enabled BOOL NOT NULL DEFAULT true, next_run_at TIMESTAMPTZ)
job(id BIGSERIAL PK, task_id BIGINT REFERENCES task ON DELETE SET NULL, type TEXT NOT NULL,
    payload JSONB NOT NULL DEFAULT '{}', status TEXT NOT NULL CHECK (status IN ('queued','running','succeeded','failed','cancelled')), -- cancelled, cancel_requested_at: spec 034
    run_at TIMESTAMPTZ NOT NULL DEFAULT now(), started_at, finished_at TIMESTAMPTZ, error TEXT, log TEXT NOT NULL DEFAULT '')
INDEX job (status, run_at)
```

API:
```go
type Handler func(ctx context.Context, j *Job) error // j.Logf appends to job.log (flushed at the end)
func New(pool *pgxpool.Pool, log *slog.Logger, workers int) *Runner
func (r *Runner) Register(jobType string, h Handler)
func (r *Runner) EnsureTask(ctx, jobType, name, schedule string, config json.RawMessage) error // creates with schedule; on an existing task updates type and config only (spec 034)
func (r *Runner) Enqueue(ctx, jobType string, payload any) (jobID int64, error)
func (r *Runner) Run(ctx context.Context) error // scheduler + workers until ctx is cancelled
```
- **Scheduler:** every 15 s, for enabled tasks with `next_run_at <= now()` (or NULL), in one transaction: insert a job, set `next_run_at` to the next cron time. `FOR UPDATE SKIP LOCKED` on `task`, so it stays correct even if two processes ever run.
- **Workers:** claim with `UPDATE job SET status='running', started_at=now() WHERE id = (SELECT id FROM job WHERE status='queued' AND run_at <= now() ORDER BY run_at, id FOR UPDATE SKIP LOCKED LIMIT 1) RETURNING …`; poll every 2 s when idle. A handler panic marks the job failed.
- **Startup:** jobs left `running` (process died) are marked `failed` with error `interrupted` (single node, 002 §0).
- **Shutdown:** stop claiming; give running handlers their ctx cancellation and wait up to the drain timeout.
- **Cancel (spec 034):** each worker polls its running job's `cancel_requested_at` every poll period and cancels the handler's context; the job ends `cancelled`. Shutdown still ends jobs as before.
- **Metrics:** `rsg_jobs_total{type,status}` (finished jobs), `rsg_job_duration_seconds{type}`.

Default task seeded at startup: `blob-gc`, schedule `30 3 * * *`.

### Wiring and readiness

- `cmd/rsg`: open the blob manager and the job runner after migrations; `/readyz` adds one check per blob store (`blobstore:<name>`).

## Tasks

- [x] Spec + `internal/storage/blob/blob.go` contract, shared `LocalTemp`
- [x] File store + tests (dedup, Open/Range, Delete missing, Abort, concurrent same-content commits) (teammate)
- [x] S3 store + tests on SeaweedFS (same cases + seeker ranges) (teammate)
- [x] `internal/platform/task` + tests (schedule → job, concurrent claim never runs a job twice, interrupted jobs, panic) (teammate)
- [x] `internal/security/secret` + tests
- [x] migrations, `Manager` (stores from DB, default store, Commit), GC task + concurrency test (GC vs writer, FK-protected blob survives)
- [x] wiring in `cmd/rsg`, readiness checks, seed `blob-gc`
- [x] update 002 §6 (temp design), §13 (cron lib), 005, this Handoff

## Verification

```bash
scripts/dev-services.sh up
scripts/test.sh -count=1        # all packages pass, including S3 tests against SeaweedFS
scripts/run.sh                  # logs blob store "file-default" ready and "job runner started"
curl -s --noproxy "*" localhost:8080/readyz          # 200; stopping S3 does not matter (no S3 store configured)
psql: SELECT name, schedule, next_run_at FROM task;  # blob-gc with a next_run_at
```

## Handoff

- Done. All packages pass `scripts/test.sh` (S3 tests run against the dev SeaweedFS); manual run: default store at `data/blobs`, forcing `blob-gc` due produced a succeeded job and `rsg_jobs_total`.
- `ON DELETE RESTRICT` raises SQLSTATE 23001, not 23503; GC treats both as "still referenced" (a test caught this).
- Choices made while building: `task.New` takes a `prometheus.Registerer` (the server shares one registry via `server.Options.Registry`); `EnsureTask` sets `next_run_at` to the next cron time, so a new install runs `blob-gc` at 03:30, not at boot; cron uses the process time zone; the startup sweep marks every `running` job interrupted (single node).
- S3 `Open` keeps the ctx of the call for later range GETs: pass the request ctx. Set Content-Type before `http.ServeContent`, or sniffing costs one extra GET.
- `go test -race` needs cgo, which this Windows toolchain lacks; concurrency tests were repeated with `-count` instead.
- `cmd/rsg` end-to-end test uses its own database (`dbtest.DSN`), never the dev DB.
- Next: M3 (security core), new spec per 005.
