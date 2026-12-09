# 017: M12 Intel

Status: Done · Updated: 2026-12-02

## Context

Twelfth milestone of [005](../005-implementation-plan/spec.md), first of Phase 3 (supply chain). Loads vulnerability and malware data (OSV format) per ecosystem, matches versions, and gates proxy repositories until data exists (002 §8.1, §8.2). The policy evaluator that uses it is M13.

## Goals / Non-goals

Goals:
- Intel sources: one built-in OSV source; per ecosystem (`Maven`, `npm`, `PyPI`, `Go`) online sync through the outbound proxy (daily task) or air-gapped import of `all.zip` through the API/UI; one loader for both.
- Normalization: kind (`malicious` for `MAL-*`), package key per format, severity from CVSS v3 base score or the record's own severity, fix availability.
- Version matching: Maven, semver (npm, Go), PEP 440 (PyPI); OSV `versions` lists and `SEMVER`/`ECOSYSTEM` ranges (`GIT` ignored).
- Lookup with an in-memory cache keyed by intel generation.
- Repositories never wait for intel: a check uses the data loaded at that moment ([048](../048-serve-without-intel/spec.md)).
- API and the Intel sources screen (004 S12).

Non-goals: other source types, CVSS v4 base score computation (v4-only records use the record's severity or `UNKNOWN`), re-evaluation and findings (M14), using the data in policy decisions (M13), Docker (no ecosystem).

## Design

### Schema (migration 00008)

```sql
intel_source(id, name UNIQUE, type 'osv', mode 'online'|'import', config JSONB /* base_url */)  -- schedule: task row 'intel-sync:<name>'
intel_snapshot(id, source_id, ecosystem, loaded_at, file_sha256, record_count, added_count, updated_count, removed_count, status 'ok'|'failed', error)
advisory(source_id, ecosystem, id, kind, aliases TEXT[], summary, severity, cvss_score NUMERIC(3,1) NULL, published, modified, PRIMARY KEY (source_id, ecosystem, id))
advisory_affected(source_id, ecosystem, advisory_id, package TEXT, versions TEXT[], ranges JSONB, has_fix BOOL)  INDEX (ecosystem, package); no FK, replaced with advisory
```
Seed: source `osv`, mode `online`, `base_url` `https://storage.googleapis.com/osv-vulnerabilities`, and its task (`0 4 * * *`, first run 5 minutes after the first start). Import mode disables the task. A failed load writes a `failed` snapshot row (counts 0, error) and keeps the old data.

### Packages

| Package | Owns | Built by |
|---|---|---|
| `internal/supplychain/version` `pep440.go` | `ComparePEP440(a, b) int` | teammate |
| `internal/supplychain/intel` `osv.go`, `cvss.go`, `match.go`, `ecosystem.go` | OSV record → `Advisory`; CVSS v3.x base score; `Affects(ecosystem, version, Affected)`; ecosystem and package key per format | teammate |
| `internal/supplychain/intel` `store.go`, `loader.go`, `lookup.go`, `sync.go` | DB, load, cache, online sync | lead |
| `internal/api` `intel.go` | API | lead |
| `web/src/features/intel/` | Intel sources screen | teammate (UI) |

### Pure contract

```go
// ecosystem.go
func Ecosystem(format string) string // maven→"Maven", npm→"npm", pypi→"PyPI", go→"Go", else ""
func PackageKey(format string, c asset.Coord) string // maven "g:a"; npm "@scope/name" or "name"; pypi PEP 503 normalized; go module path
func NormalizeKey(ecosystem, name string) string // OSV package name → the same key (PyPI normalized, others as is)

// osv.go
type Affected struct {
    Package  string          // key (NormalizeKey)
    Versions []string
    Ranges   []Range
    HasFix   bool            // any "fixed" event
}
type Range struct {
    Type   string            // "SEMVER" | "ECOSYSTEM" (GIT dropped at parse time)
    Events []Event
}
type Event struct{ Introduced, Fixed, LastAffected, Limit string }
type Advisory struct {
    ID, Kind, Summary, Severity string // Kind "malicious"|"vulnerability"; Severity LOW|MEDIUM|HIGH|CRITICAL|UNKNOWN
    Aliases   []string
    CVSS      *float64
    Published, Modified time.Time
    Affected  []Affected    // only entries whose package.ecosystem matches the file's ecosystem
}
func ParseOSV(ecosystem string, b []byte) (*Advisory, error) // nil, nil for withdrawn records

// cvss.go
func CVSS3BaseScore(vector string) (float64, error) // "CVSS:3.0/..." or "CVSS:3.1/..."
func SeverityFromScore(s float64) string             // 0.0–3.9 LOW, 4.0–6.9 MEDIUM, 7.0–8.9 HIGH, 9.0–10.0 CRITICAL

// match.go
func Affects(ecosystem, version string, a Affected) bool
```
Severity order: the highest CVSS v3 base score among `severity[]` entries; else `database_specific.severity` (`LOW`, `MODERATE`→`MEDIUM`, `HIGH`, `CRITICAL`); else `UNKNOWN`. Ranges follow the OSV evaluation rules: events sorted by version, `introduced: "0"` means from the start, `fixed` excludes, `last_affected` includes, `limit` caps.

### Loader

`Load(ctx, sourceID, ecosystem, zipPath)`: open the zip, parse every `*.json` (skip withdrawn and unparseable records, counted in the log), then in one transaction (advisory lock per source and ecosystem): count added/updated/removed against the current `(id, modified)` (modified truncated to microseconds, the database precision), delete the ecosystem's rows, `COPY` the new ones, insert the snapshot, commit; then bump the in-process intel generation and mark the ecosystem ready. Peak memory is one ecosystem's parsed records.

### Lookup

`Lookup(ctx, ecosystem, key, version) []Match` (advisory ID, kind, severity, CVSS, has fix, aliases, summary). Advisories of a package are loaded once per `(generation, ecosystem, key)` into an LRU of 10 000 packages; version matching is in memory.

### Online sync

Task `intel-sync` (per source schedule, only when mode is `online`): for each ecosystem, `GET <base_url>/<Ecosystem>/all.zip` through the outbound settings (proxy, CA) into `<data_dir>/tmp`, then `Load`. Unchanged files (same sha256 as the last ok snapshot) are skipped.

### API (`system:intel:read` / `edit`; `intel` added to `/me` system areas)

| Route | Detail |
|---|---|
| `GET /api/v1/intel/sources` | `[{name, type, mode, schedule, base_url, ecosystems: [{ecosystem, status: fresh|stale|failed|never, loaded_at, records, added, updated, removed, error}]}]`; stale = last ok load older than 24 h (001 §6.1) |
| `PUT /api/v1/intel/sources/{name}` | `{mode, schedule, base_url}`; audited |
| `POST /api/v1/intel/sources/{name}/sync` | `{ecosystem?}` → 202, runs the sync job now |
| `POST /api/v1/intel/sources/{name}/import?ecosystem=X` | body: the zip (≤ 2 GiB), streamed to a temp file, loaded synchronously → 200 with the snapshot; audited |
| `GET /api/v1/intel/lookup?format=&namespace=&name=&version=` | matches for one coordinate (repo read not needed; `system:intel:read`) |

## Tasks

- [x] Spec
- [x] pure parts (PEP 440, OSV, CVSS, matching, keys) + tests (teammate)
- [x] migration, loader, lookup, sync, API + tests
- [x] Intel sources screen (teammate, UI)
- [x] wiring; air-gapped import of the real files; 002/004/005 updates, Handoff

## Verification

1. `scripts/test.sh -count=1` passes; UI typecheck, tests and build pass.
2. Fresh database: `POST .../import?ecosystem=X` of each real `all.zip` (downloaded beforehand into `.tmp/`) loads with plausible counts; `lookup` returns known advisories for a known vulnerable version and none for a fixed one; a second import of the same file reports 0 added/updated/removed.

## Handoff

- Done. Verified on the dev database with the real files (`.tmp/osv/<Ecosystem>.zip`): imports through the API: Maven 7 153 records (1 s), npm 232 719 (15 s, about 0.5 GB peak), PyPI 26 501 (3 s), Go 9 904 (2 s); a second import of npm reported 0 added/updated/removed. Lookups: npm minimist 1.2.5 → GHSA-xvch-5gv4-984h (CRITICAL), 1.2.8 → none; Maven log4j-core 2.14.1 → 8 advisories; PyPI `Requests` 2.19.0 (name normalized) → 10; Go golang.org/x/text v0.3.7 → 4; a `MAL-` npm record → kind malicious. Online sync of Go through the outbound proxy succeeded as a job. The Intel sources screen rendered in headless Chrome (dark and light) with the four ecosystems fresh.
- Per-process state: the lookup cache; other nodes see a load after a restart (ponytail note in `lookup.go`).
- Next: M13 (Policy), spec 018.
