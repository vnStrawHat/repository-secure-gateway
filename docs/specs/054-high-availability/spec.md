# 054: High availability (active-standby)

Status: Done

## Decisions (confirmed)

| # | Decision | Recommendation | Alternative |
|---|---|---|---|
| D1 | Model | **Active-standby**: one replica (the leader) does all the work; one or more standbys take over when it dies | Active-active: every replica serves and runs jobs (see "Active-active, not chosen") |
| D2 | Leadership | **Lease row** in Postgres, timed by the database clock, with **self-fencing**: a leader that cannot renew in time exits | Session advisory lock: breaks on half-open connections and behind a transaction-mode pooler |
| D3 | Routing | **The standby forwards** every request to the leader, so any load balancer and a normal rolling update work. `GET /leaderz` lets a load balancer that can health-check per target skip the extra hop | Standby reports not ready: deadlocks a rolling update (the new pod never becomes ready while the old leader lives) |
| D4 | Storage | **S3-compatible blob store** (recommended) or a file store on a shared mount at the same path on every replica. `data_dir` stays local to each replica | Shared `data_dir`: one replica's startup would wipe the others' upload sessions; the initial admin file would race |
| D5 | Timing | Lease 15 s, renewed every 5 s, standby polls every 2 s: **unplanned failover about 20–30 s; planned about 2 s after the leader's in-flight requests finish** (drain, at most 30 s). Constants, not settings | Shorter leases fence a healthy leader on a brief database hiccup |
| D6 | Opt-in | `cluster.enabled` (default off). Off keeps today's single-node behaviour exactly; the Helm chart turns it on when `replicaCount > 1` | Always on: a single node would exit on every database outage longer than 10 s |
| D7 | Scope | **Postgres HA is assumed, not provided** (managed service or operator). rsg reconnects; a leader that loses the database fences itself and a replica takes over when it is back | |

Why active-standby: one node has ample headroom (measured about 3,700 small downloads/s on the development machine against a peak of about 200/s for the target load), so HA is about surviving a node loss, not scale. The code holds about 40 single-process assumptions (in-memory caches of DB state, in-process locks for `allow_once` and index rewrites, job recovery, Docker upload sessions, registry tokens). With one active process all of them stay correct unchanged; active-active would have to fix every one, several of them security-relevant.

## Design

### Lease and fencing

- Table `cluster_leader(id int PRIMARY KEY CHECK (id = 1), holder, address, epoch, expires_at)`, one row. `cluster.Setup` creates it under a transaction-level advisory lock, outside the migrations: the lease decides who runs them.
- **Acquire** (single statement, so it works through any pooler):
  `UPDATE cluster_leader SET holder = $me, address = $addr, epoch = epoch + 1, expires_at = now() + 15 s WHERE id = 1 AND expires_at < now() RETURNING epoch`.
  `$me` is the node name (`cluster.node_name`, default hostname) plus a per-process random suffix: two replicas misconfigured with the same name still never share the lease. A lone replica restarted after a crash therefore waits for its old lease to expire (up to 15 s).
- **Renew** every 5 s: `UPDATE cluster_leader SET expires_at = now() + 15 s WHERE id = 1 AND holder = $me AND epoch = $epoch`. A failed attempt is retried every 0.5 s, each bounded by 1.5 s, so a dropped connection or a short stall costs nothing. The lease has its own two connections (`application_name` `rsg-lease`), so renewals never queue behind requests or jobs.
- **Fence:** the leader records the monotonic time each successful renewal *started*. The database sets `expires_at` after that moment, so the lease cannot expire before start + 15 s. If no renewal has succeeded by start + 10 s, or a renewal updates 0 rows, the process calls `os.Exit(1)` at once: no drain, no further writes. The orchestrator restarts it as a standby.
- Leadership is decided only by the database clock (`now()`); the 5 s margin covers network delay and clock-rate drift, not wall-clock skew, which plays no part.
- **Limit:** a leader process frozen for longer than the margin (a paused VM, a stopped container) cannot fence itself while frozen; when it resumes, it may finish requests already in flight before its timer fires, after a standby took over. Avoid VM pause/live-migration settings that freeze for seconds.
- **Planned shutdown** (SIGTERM): stop the job runner and accepting requests, drain (up to 30 s), then `UPDATE cluster_leader SET expires_at = '-infinity' WHERE holder = $me AND epoch = $epoch`. A standby takes over on its next poll (measured: 2 s).

### Startup order

Today everything below runs before the listener starts. With `cluster.enabled` it moves behind the lease, in this order, unchanged otherwise:

1. Load config, open the pool **without** migrating, start the listener in standby mode (forwarding, below).
2. Poll for the lease every 2 s.
3. On acquiring it: start the renew/fence loop, then the **schema check**: if the database's migration version is newer than the newest migration in this binary, release the lease, log an error and stay a standby (an old binary never runs on a newer schema).
4. `db.Migrate` and `EnsurePartitions` (`cmd/rsg/services.go` `migrate`).
5. `newServices`: blob manager and the default store row, `EnsureInitialAdmin`, the circuit reset (`UPDATE repository SET status = 'active' WHERE status = 'circuit_open'`), `newUploads` (wipes `data_dir/uploads/docker`, local to this replica).
6. `newJobs`: `jobs.Recover` marks every `running` job `interrupted` (correct: the old leader fenced itself before its lease expired), then `ResumeScans`, `mover.Resume`, `EnsureTask`. Recover used to run inside `jobs.Run`, after the resume steps, so an interrupted move or scan was resumed only at the next start; now it runs first in every mode.
7. The scanner catch-up below, then `jobs.Run` and `notify.Run`.
8. Swap the HTTP handler from the forwarder to the real one.

### Standby

- Without `cluster.enabled` none of this runs: same order, no lease, no standby phase.
- Runs only: the listener, `/healthz`, `/readyz` (ready when a leader address is known), `/leaderz` (503), `/metrics` (`rsg_leader 0`), and the lease poll. No caches, jobs, scheduler, notifications or migrations.
- Every other request is forwarded to the leader's `address` (read from the lease row on each poll) with `httputil.ReverseProxy`, streaming bodies both ways.
- **Forwarded headers:** the standby runs its own trusted-proxy middleware first, so forwarded headers from untrusted peers are stripped before forwarding. It keeps the resolved `Host`, sets `X-Forwarded-Host`, sets `X-Forwarded-Proto: https` when the standby terminated TLS (or keeps the value a trusted proxy sent), and appends its peer to `X-Forwarded-For`.
- `trusted_proxies` on every replica must include the replicas' own network (in Kubernetes, the pod CIDR); then the leader's right-to-left walk yields the real client IP, and `BaseURL` builds the same absolute URLs as on a direct request.
- No leader known, or the leader unreachable: 503 with `Retry-After: 5`.
- Config `cluster.advertise_url`: how other replicas reach this one (Kubernetes: `http://$(POD_IP):8080`). With TLS on the listener it is `https://` and the forwarder verifies the certificate normally.

### Storage

- `secret_key` identical on every replica (sealed credentials, OIDC state cookies).
- Blob store: S3-compatible, or a file store whose path is the same shared mount on every replica. The file store writes its temporary files under its own root (`<root>/.tmp`) instead of `data_dir/tmp`, so the final rename never crosses filesystems; `blob-gc` cleans that directory too.
- `data_dir` is per replica (temporary files, Docker upload sessions, the Trivy cache). Helm: an `emptyDir` or local volume for `data_dir`, the shared volume mounted at the file store path.
- **Trivy databases** live in each replica's `data_dir/scanner`; each database directory records the layer digest it came from (`rsg-digest`). On taking the lease, if the local databases are missing or differ from the digests recorded in the `scanner.sync` setting, the leader queues `scanner-db-sync`. The sync downloads what this node lacks; a digest equal to the recorded one is no change, so it does not rescan every image. After a sync without a change, scans that found no database (`no-data`) are queued again. Existing installs download the databases once after the upgrade (no `rsg-digest` yet).
- `initial-admin-password` is written to the `data_dir` of the replica that first leads.

### From one replica to several

The single-node process holds no lease, so it must be stopped before replicas start; otherwise both serve.

1. `kubectl scale deployment/<release>-rsg --replicas=0`.
2. Copy `/data/blobs` from the old data PVC to the shared ReadWriteMany claim, or move every repository to an S3 blob store beforehand (while still on one replica).
3. `helm upgrade` with `replicaCount: 2`, `ha.podCIDR` and `ha.sharedBlobsClaim` (or `ha.s3Only: true`). The chart refuses `replicaCount > 1` without one of the two.
4. The old data PVC is kept (`helm.sh/resource-policy: keep`); delete it once the new pods serve every repository.

### Rolling update

Helm: `replicaCount > 1` requires `ha.podCIDR` (added to the trusted proxies) and renders `maxSurge: 1`, `maxUnavailable: 0`, readiness on `/readyz`, preferred pod anti-affinity, a PodDisruptionBudget of `minAvailable: 1`, `RSG_ADVERTISE_URL=http://$(POD_IP):8080`, the pod name as node name, an `emptyDir` for `/data` and `ha.sharedBlobsClaim` (ReadWriteMany) at `/data/blobs`. With one replica the chart is unchanged (PVC, `Recreate`).

1. A new pod starts as a standby and becomes ready by forwarding.
2. An old pod is terminated. If it is the standby, nothing changes. If it is the leader, it releases the lease, and a standby (new or old) takes over.
3. The first new-version replica to lead runs the migrations. From then on an old-version standby cannot lead (schema check) and keeps forwarding until it is replaced.

Downgrades remain unsupported.

### What clients see on failover

| | Planned (rolling update, drain) | Unplanned (node lost) |
|---|---|---|
| Time without a leader | the drain (in-flight requests, at most 30 s) plus about 2 s | about 20–30 s (15 s lease, 2 s poll, startup) |
| Requests in flight on the leader | drained (30 s) | cut; clients retry |
| Docker upload sessions | lost; the client restarts that blob upload | lost |
| Registry bearer tokens | invalid (per-process key); clients get 401 and re-authenticate on their own | same |
| SAML sign-in in progress | fails; the user signs in again | same |
| UI sessions, user tokens, OIDC | survive (database, sealed cookie) | survive |
| Running jobs | marked interrupted; scheduled tasks run on their next schedule; repository moves and pending image scans resume; a rebuild or intel sync started by hand must be started again | same |
| Caches, circuit breakers, metrics counters | start empty | same |

Postgres failover: the leader cannot renew, fences itself within 10 s and restarts as a standby; a replica leads again once the database is back. Downtime is the database failover plus about 15 s.

### Active-active, not chosen

What it would take, from the inventory of single-process assumptions:

- Cross-replica invalidation (LISTEN/NOTIFY plus a generation per cache) for the repository store, effective privileges, authentication caches, policy rules and exceptions, intel package keys and generation, blob store registry, outbound settings and signing keys.
- Postgres advisory locks replacing `format.Locks` at every `allow_once` check and hosted index rewrite (maven, npm, pypi, raw, docker tags, helm, apk, apt, yum, plus rebuild and cleanup).
- Job leases with owner and heartbeat instead of "mark every running job interrupted at startup"; `mover.Resume` checking running moves.
- Docker upload sessions in the database with data on shared storage; registry tokens keyed only by `secret_key`, with a shared generation; SAML pending requests in the database.
- Trivy databases on every replica; a migration lock; race-free startup (partitions, default store, initial admin); a deterministic date in the apt `Release` file.

Revisit only if one leader stops being enough.

## Tasks

- [x] `internal/platform/cluster`: `lease.go` (Setup, Wait, Hold with the fence, Release), `forward.go` (forwarder, `/leaderz`, `rsg_leader`); tests with a short TTL: fencing before takeover, dropped connections and a locked table do not fence, release, takeover detection, forwarded IP/Host/proto, header stripping, no or unreachable leader
- [x] `db.SchemaAhead` + test; `task.Runner.Recover` split out of `Run`
- [x] `cmd/rsg`: `main.go` (swappable handler, leader start, release after drain), `cluster.go` (standby, schema check, scanner catch-up); `TestClusterHandover` (planned handover in one process)
- [x] File store temp directory `<root>/.tmp`; `blob-gc` cleans it
- [x] Scanner: `rsg-digest`, `Stale`, sync on takeover, `no-data` scans queued again
- [x] Config `cluster.*` + env; `rsg.example.yaml`; Helm (values, deployment, PDB, NOTES, kept PVC, refuses `replicaCount > 1` without a shared claim or `ha.s3Only`), rendered and linted with a helm container
- [x] e2e `TestFailover`: write through the standby, realm URL with the standby's Host, kill the leader, takeover with data and `allow_once` intact, restart as standby, an old binary refuses a newer schema
- [x] Docs: 002, 005, README

## Handoff

- Done. Measured: unplanned failover 11.6–11.8 s in `TestFailover` (lease remainder plus startup), planned handover 1.9 s. Not tested here: a real Kubernetes rollout, Postgres failover, TLS between replicas (`advertise_url` https).
