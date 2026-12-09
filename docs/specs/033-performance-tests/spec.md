# 033: Performance tests

Status: Done · Updated: 2026-12-03

## Context

The gateway is mostly I/O:
- it streams artifacts between clients, upstreams, the blob store and temp files;
- it caches upstream content.

Its performance risks are not raw speed but behaviour under load:
- many clients missing the same artifact at once;
- memory that grows with artifact size;
- leaked goroutines, handles or temp files;
- a database pool that becomes the bottleneck on every download (the download log writes one row per download).

This spec measures those risks on the real binary, with the harness and fault-injecting upstream of [032](../032-usecase-tests/spec.md).

## Goals / Non-goals

Goals:
- **Gates are invariants and ratios, not milliseconds.** Dev machines differ, so:
  - a scenario fails only on a broken invariant;
  - absolute numbers (req/s, MB/s, p50/p95/p99, RSS) are recorded as a baseline in the Handoff and in `.tmp/perf/<date>.md`, for comparison run to run.
- **Every scenario reads the gateway's own `/metrics`:**
  - `process_resident_memory_bytes`;
  - `go_goroutines`;
  - `process_open_fds` (open handles on Windows) and `go_threads`.

  It also reads the fault proxy's request counter and the data dir's `tmp/`. Latency is measured at the client.

Non-goals:
- multi-node or cluster tests;
- S3 blob stores (file store only; S3 latency is the provider's);
- comparing with other products;
- CI.

## Design

### Layout and run

| Item | Detail |
|---|---|
| `internal/perf/` | package `perf`, build tag `perf`; uses the 032 harness `internal/e2e/harness` |
| `load_test.go` | the synthetic origin, the load generator (`harness.NewClient(512)`: keep-alive, so Windows ephemeral ports do not limit the client; latencies kept and sorted; sha256 of bodies checked), the `/metrics` sampler, the report, and `TestInstrument` (the fault proxy's delay and bandwidth do what they say) |
| `scenarios_test.go` | one test per scenario; `-perf.scale` (counts and sizes) and `-perf.soak` (P10, default 2 m) flags. A full run takes about 5 minutes |
| `scripts/perf.sh` / `.cmd` | `go test -tags perf -count=1 -timeout 60m ./internal/perf/ "$@"`; writes `.tmp/perf/<date>.md` |

- **Database:** its own database on the dev Postgres, without the `pool_max_conns=4` cap that `dbtest.DSN` adds for unit tests. The gateway uses its normal pool.
- **Content:** deterministic incompressible bytes (ChaCha8 seeded by the path) at 4 KB to 1 GB, in Maven paths. Origin, uploader and checker derive the same bytes, so nothing is stored to compare.
- **Upstream:** a synthetic origin in the test process, not a gateway repository, so its cost stays out of the gateway's numbers. It serves registered paths, their `.sha1` and fixed documents (the npm packument), behind the 032 fault proxy with `delay` and `bandwidth` where stated.

### Scenarios

| ID | Scenario | Measured | Gate (invariant) |
|---|---|---|---|
| P1 | Cache hit, small (4 KB), concurrency 64, 30 s | req/s, p50/p95/p99 | 0 errors; 0 upstream requests; goroutines back to baseline ±10 after the run; download-log rows = requests |
| P2 | Cache hit, large (256 MB), 8 concurrent, 3 rounds | MB/s per client and total | RSS growth < 128 MB (vs 2 GB moved); every body's sha256 right |
| P3 | Stampede: 200 concurrent GETs of one uncached 50 MB artifact, upstream at 20 MB/s | time to first byte, total time, upstream time measured on a twin path | exactly 1 upstream request; all 200 bodies right; the whole run takes at most about one fetch (2 × the measured upstream time + 5 s), not one per client |
| P4 | Cold distinct: 2,000 different 1 MB artifacts, concurrency 32, upstream delay 50 ms | throughput, p99 | 0 errors; exactly 2 upstream requests per miss (artifact and `.sha1`, no retries); throughput at least a third of concurrency / (2 round trips × 50 ms), which catches serialization; no pool timeouts in the log |
| P5 | Metadata under load: an npm packument with 2,000 versions (20 blocked) through a 3-member group, concurrency 32, two 20 s phases | p50/p99 | blocked versions are never present; the second phase makes 0 upstream packument requests (TTL) |
| P6 | Group miss fan-out: an artifact only in the 3rd member of a group | upstream requests per member | in the second round, members 1 and 2 get 0 requests (negative cache) |
| P7 | Uploads: 4 concurrent 100 MB Maven deploys, and one 1 GB Docker layer pushed in 64 MB chunks | MB/s | RSS growth < 128 MB; `tmp/` empty afterwards; digests right |
| P8 | Client aborts: 100 clients each cancel a 256 MB uncached download at a random point within 3 s; two rounds | — | the artifact is served complete afterwards; in the second round goroutines and handles come back (the first round sets the thread ceiling); `tmp/` empty |
| P9 | Cache benefit: one artifact, upstream delay 100 ms, cold vs warm, 200 requests each | p50 cold / p50 warm | warm p50 < cold p50 / 5 |
| P10 | Soak: hits (90%), 256 KB misses (8%) and 1 MB uploads (2%), 32 clients, 2 minutes (`-perf.soak`) | RSS, goroutines, handles and threads every 30 s | the last sample is within +10% RSS and +50 goroutines of the second; handles do not grow beyond 9 per new OS thread (+30); no 5xx; `tmp/` empty |

### Findings

A scenario whose invariant breaks is a product finding. It is fixed under the spec that owns the behaviour (fetcher 010, blob store 007, download log 019). Known suspects to measure first:
- the per-download goroutine and database write of the download log under P1/P10;
- whether a stampede streams to the waiting clients or makes them wait for the full fetch (P3);
- the cache hit/miss and upstream byte metrics that 002 §12 lists but `/metrics` did not expose.

## Tasks

- [x] Spec
- [x] load generator, metrics sampler, report file, `scripts/perf.sh` / `.cmd`
- [x] P1–P10
- [x] fix the findings under their specs; baseline in the Handoff; 002/005 updates

## Verification

1. `scripts/perf.sh` passes every gate and writes `.tmp/perf/<date>.md`.
2. The Handoff holds the baseline table (machine, CPU, disk, numbers per scenario).

## Handoff

- Run: `scripts/perf.sh [-run P3] [-v] [-perf.scale=0.25] [-perf.soak=10m]`; it needs `scripts/dev-services.sh up`. Each scenario starts its own gateway. The report is appended to `.tmp/perf/<date>.md`.
- Findings:
  - **Proxy metrics missing:** `/metrics` had no cache hit/miss, upstream bytes or policy decisions, though 002 §12 listed them. Added `rsg_proxy_cache_requests_total{repository, result}`, `rsg_upstream_bytes_total{repository}` (010) and `rsg_policy_decisions_total{format, action}` (018); 002 §12 lists what exists.
  - **No streaming on a miss (P3, kept):** every client of a miss, the first too, gets its first byte after the whole upstream body is downloaded and verified (verify before store, 032). A 50 MB file at 20 MB/s: upstream 3.4 s (measured), first byte 3.7 s for one client and 4.2–4.4 s for 200. Without a limit the gateway adds 0.2 s at 50 MB and 0.7 s at 256 MB (hashing and storing). Decision in 005.
- Measured, not findings:
  - Handles (`process_open_fds`) follow the OS threads of the Go runtime, about 9 per thread. The runtime adds threads for concurrent blocking file I/O and never frees them, so handles rise to a ceiling set by concurrency (12 → 51 threads at 50 concurrent large reads) and stay. P8 and P10 gate on growth beyond that.
  - The database pool is not the bottleneck: P4 gives the same throughput with the default pool (20) and with 64.
  - P4 varies between runs on the same machine (127 to 203 req/s). Every miss makes exactly 2 upstream requests, so retries are not the cause; the p99 tail (0.7–1.8 s) is not explained yet.
  - The fault proxy's bandwidth limit runs slower than set at 20 MB/s (3.4 s for a nominal 2.5 s), so P3 measures the upstream time instead of computing it. `TestInstrument` checks it at 4 MB/s.
- Baseline, 2026-12-03: Windows 11, Intel i7-12700 (20 threads), 32 GB; Postgres in `wslc`; scale 1.

| Scenario | Result |
|---|---|
| P1 small hits | 2,833 req/s; p50 21 ms, p95 31 ms, p99 55 ms; peak RSS 74 MB; goroutines back to baseline; one download-log row per request |
| P2 large hits | 24 × 256 MB: 3,775 MB/s total (472 MB/s per client); RSS +2 MB |
| P3 stampede | 200 × 50 MB at 20 MB/s: 1 upstream request; upstream 3.4 s; first byte p50 4.2–4.4 s; all done in 6.0–6.2 s |
| P4 cold distinct | 2,000 × 1 MB, 32 clients: 127–203 req/s (ideal 320); p50 139–157 ms; p99 0.7–1.8 s |
| P5 metadata | 2,000-version packument through a 3-member group: 360 req/s; p50 87 ms, p99 138 ms; 1 upstream request, then 0 |
| P6 group fan-out | round 1 p50 100 ms (members 1 and 2: 50 requests each); round 2 p50 8 ms (0 requests) |
| P7 uploads | 4 × 100 MB: 880 MB/s; 1 GB layer in 64 MB chunks: 114–204 MB/s; RSS +0 MB |
| P8 client aborts | 1 upstream request per round; second round: handles +0, goroutines back |
| P9 cache benefit | 64 KB, upstream delay 100 ms: cold p50 214 ms, warm p50 1.6 ms (134×) |
| P10 soak | 2 m: 1,832 req/s, 0 errors; RSS 39–41 MB; goroutines 133–138; 5 m: handles 345 → 450 with threads 27 → 40 |
