# 011: M6 Maven

Status: Done · Updated: 2026-12-02

## Context

Sixth milestone of [005](../005-implementation-plan/spec.md) and the first format module (002 §3, §3.1). Builds on M5 ([010](../010-m5-upstream/spec.md)). Establishes the shared content services every later format reuses.

## Goals / Non-goals

Goals:
- Shared content services in `internal/repository/format`: locate content in hosted / proxy / group repositories, serve an asset (Range, ETag, HEAD, download log), store an upload.
- Maven hosted (deploy with write and version policies), proxy (through the fetcher), group (merged `maven-metadata.xml` with regenerated checksums, artifacts from the first member that has them).
- Policy calls at the right places (allow-all until M13): `Check` on payload downloads, `Filter` on metadata versions.

Non-goals: directory listing pages; search/browse API; Maven index files (`.index/`); generating `maven-metadata.xml` for hosted repos (clients upload it); snapshot cleanup (cleanup policies, Phase 4).

## Design

### Packages

| Package | Owns | Built by |
|---|---|---|
| `internal/supplychain/version` | `CompareMaven(a, b string) int` | teammate |
| `internal/repository/format/maven` `path.go`, `metadata.go` | path parsing, metadata model / filter / merge, checksums | teammate |
| `internal/repository/format` `services.go`, `content.go` | `Services`, `Locate`, `ServeAsset`, `Store` | lead |
| `internal/repository/format/maven` `module.go`, `hosted.go`, `proxy.go`, `group.go` | the protocol | lead |

### Shared content services (`internal/repository/format`)

```go
type Services struct {
    Log *slog.Logger; Repos *repo.Store; Assets *asset.Store; Blobs *blob.Manager
    Fetcher *upstream.Fetcher; Policy policy.Evaluator
}
// RequestContext gains Svc *Services.
var ErrNotFound = errors.New("not found")
// Locate finds path in r: hosted → stored asset; proxy → Fetcher (kind decides the TTL);
// group → members in order, recursively, first hit. Returns the asset and the
// (member) repository that holds it.
func (s *Services) Locate(ctx, r *repo.Repository, path, kind string, coord *asset.Coord) (*asset.Asset, *repo.Repository, error)
// ServeAsset writes a with http.ServeContent (Range, HEAD, If-None-Match on
// ETag = "sha256"), Content-Type from the asset, and records a download for artifacts.
func (s *Services) ServeAsset(w http.ResponseWriter, r *http.Request, rc *RequestContext, holder *repo.Repository, a *asset.Asset)
// Store streams body into the hosted repo's blob store and writes the asset.
func (s *Services) Store(ctx, r *repo.Repository, path, kind, contentType string, coord *asset.Coord, body io.Reader) (*asset.Asset, error)
```

Upstream errors map to responses: `ErrNotFound` → 404, `ErrBlocked` → 404, `ErrUnavailable` → 502.

### Maven paths (`maven/path.go`)

```go
type Path struct {
    Kind      string       // "artifact" | "metadata" | "checksum" | "signature"
    Coord     *asset.Coord // Namespace = groupId (dots), Name = artifactId, Version; nil for metadata above version level
    Target    string       // checksum/signature: the path it covers
    Algo      string       // checksum: md5 | sha1 | sha256 | sha512
    Payload   bool         // jar, war, aar, ear, zip, tar.gz, ... (not pom, module, xml)
    Snapshot  bool         // version ends with -SNAPSHOT
}
func ParsePath(p string) (Path, error) // p starts with "/"
```

- `…/maven-metadata.xml` → metadata (artifact level `g/a/`, version level `g/a/v/` for snapshots, group level `g/`). Coordinates: the last segments before the file are `artifactId/version`; for metadata, `artifactId` only (version-level metadata has a version ending in `-SNAPSHOT`).
- Snapshot files may use a timestamped name (`a-1.0-20261202.101500-3.jar`); the version is the directory name.
- Kinds for storage: metadata and checksums/signatures of metadata are `metadata`; everything else `artifact`.

### Metadata (`maven/metadata.go`)

```go
type Metadata struct { /* encoding/xml model of maven-metadata.xml incl. versioning, snapshot, snapshotVersions, plugins */ }
func ParseMetadata(b []byte) (*Metadata, error)
func (m *Metadata) Bytes() []byte                        // UTF-8 XML with header
func (m *Metadata) Versions() []string
func (m *Metadata) Filter(keep func(version string) bool) bool // removes versions, recomputes latest/release; reports change
func Merge(ms []*Metadata) *Metadata                     // union of versions (sorted by CompareMaven), latest/release = highest, lastUpdated = max, plugins union; snapshot data from the first
func Checksum(algo string, b []byte) (string, error)     // hex
```

`release` = highest non-SNAPSHOT version; `latest` = highest version.

### Module behaviour

| Request | hosted | proxy | group |
|---|---|---|---|
| GET/HEAD artifact | stored asset | `Fetcher` (kind artifact) | first member that has it |
| GET/HEAD `maven-metadata.xml` | stored, filtered by policy | fetched (kind metadata), filtered | each member's copy filtered by that member's policy, then merged |
| GET/HEAD checksum of metadata | computed from the bytes served above | same | same |
| GET/HEAD checksum/signature of an artifact | stored | fetched | first member |
| PUT | deploy (below) | 405 | 405 |

- **Policy:** before serving a payload artifact, `Policy.Check(target of the holder repo, coord)`; `block` → 403 with the reasons. Metadata versions pass through `Policy.Filter`.
- **Deploy (PUT):** needs `repo:maven:<repo>:add` (or `edit` when the path exists). Version policy: `release` rejects `-SNAPSHOT` versions, `snapshot` rejects others (400). Write policy for artifacts and their checksums/signatures: `allow` overwrites; `allow_once` rejects an existing path with 409, SNAPSHOT versions included (spec 034; unique snapshots deploy to new paths); `deny` rejects every write (403). `maven-metadata.xml` and its checksums are always writable (clients rewrite them on every deploy). Response 201. Audit row `content.upload` per artifact (not for metadata or checksums).
- **Download log:** each served artifact (not metadata, checksums or HEAD).
- Coordinates for components: `Namespace` = groupId, `Name` = artifactId, `Version`.

### Concurrent deploys (spec 032)

Release deploys of one artifact (group:artifact) in an `allow_once` repository are serialized (a per-process lock around the exists check and the store), so exactly one of several concurrent release deploys wins.

### Proxied artifact check (spec 032)

An artifact fetched from a proxy's upstream must match the upstream's `.sha1` (when it serves one), or it is not stored (502).

## Tasks

- [x] Spec
- [x] `version.CompareMaven` + `maven` path and metadata + tests (teammate)
- [x] `format` services (Locate, ServeAsset, Store) + tests
- [x] Maven module (hosted, proxy, group) + tests with httptest upstream
- [x] wiring; client check with `mvn`; 002/005 updates, Handoff

## Verification

1. `scripts/test.sh -count=1` passes.
2. With `rsg` running: repos `maven-hosted` (hosted, mixed), `maven-central` (proxy of the internal Maven registry or Maven Central through the outbound proxy), `maven-public` (group of both). A sample project in `.tmp/` with a project-local `settings.xml` (mirror `*` → `maven-public`, server credentials = a user token): `mvn deploy` to `maven-hosted` succeeds; a second project depending on the first resolves with `mvn -Dmaven.repo.local=.tmp/m2-clean dependency:resolve` through `maven-public` (its own artifact from hosted, third-party ones through the proxy).

## Handoff

- Done. `scripts/test.sh` passes. Client check: from empty local repositories, `mvn deploy` of `demo.rsg:lib-a:1.0.0` to `maven-hosted` (every plugin fetched through `maven-public` → `maven-central` → Maven Central via the outbound proxy), then `mvn dependency:resolve` of a project using `lib-a` and `commons-lang3` through `maven-public`. 726 proxied assets, 2 `content.upload` audit rows (pom, jar), ~900 download log rows.
- Path parsing decides the metadata level from the path alone (version level = parent directory ends in `-SNAPSHOT`); never create components from metadata coordinates. `CompareMaven` follows the classic item model; it may differ from the newest Maven releases when one qualifier is written with `.` and another with `-`.
- A single unfiltered metadata copy is served byte for byte; filtered or merged documents are re-serialized and their checksums computed from the served bytes.
- Local runs: `scripts/run.sh` builds `.cache/bin/rsg` and listens on `127.0.0.1:8080` so the Windows firewall does not prompt (a fresh `go run` binary on all interfaces did, on every run).
- Next: M7 (npm), new spec 012.
