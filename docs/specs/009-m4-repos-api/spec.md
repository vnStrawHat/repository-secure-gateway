# 009: M4 Repositories and API

Status: Done · Updated: 2026-12-02

## Context

Fourth milestone of [005](../005-implementation-plan/spec.md). Repositories, the content store (components, assets, download log), the policy seam, and the REST API with its OpenAPI document. Builds on M3 ([008](../008-m3-security/spec.md)). Format modules arrive from M6; this milestone gives them everything they call.

## Goals / Non-goals

Goals:
- Repository model (hosted, proxy, group; five formats) with validation, group members, secrets sealed, an in-process cache.
- Asset store: write an asset from a `TempWriter` in one transaction (blob row, component, asset), read it, delete it, record downloads.
- Policy seam: `policy.Evaluator` with an allow-all implementation (replaced in M13).
- REST `/api/v1`: one error model, blob store and repository CRUD, OpenAPI 3.1 document, every change audited in its transaction.
- `/repo/{repo}/{path...}` routing to format modules (none registered yet → 501).

Non-goals: format protocols (M6+), upstream fetching (M5), user/role admin API and UI screens (Phase 4 / M8), blob store update or move (Phase 4), cleanup policies, path filters.

## Design

### Packages

| Package | Owns | Built by |
|---|---|---|
| `internal/repository/repo` | `Repository`, validation, CRUD with audit, cache | teammate |
| `internal/storage/asset` | components, assets, download log | teammate |
| `internal/supplychain/policy` | `Evaluator`, `Decision`, `AllowAll` | teammate (with asset) |
| `internal/platform/httpjson` | `Write`, `Error`, `Decode`: the error model, shared by `auth` and `api` | lead |
| `internal/api` | `/api/v1` routes for blob stores and repositories, OpenAPI document | lead |
| `internal/repository/format` | `Module` interface, registry, `/repo/{repo}/{path...}` handler | lead |

### Schema

`00006_repository.sql`:
- `repository(id, name UNIQUE CHECK ^[a-z0-9][a-z0-9._-]{0,63}$, format CHECK maven|npm|pypi|go|docker, type CHECK hosted|proxy|group, blob_store_id NULL REFERENCES blob_store RESTRICT, status CHECK active|offline|moving|circuit_open DEFAULT active, config JSONB, created_at, updated_at)`, with `CHECK ((type = 'group') = (blob_store_id IS NULL))`: groups store nothing.
- `group_member(group_id REFERENCES repository CASCADE, member_id REFERENCES repository RESTRICT, position, PRIMARY KEY (group_id, member_id))`: a repo that is a group member cannot be deleted.

`00007_content.sql`:
- `component(id, repo_id CASCADE, namespace DEFAULT '', name, version, created_at, UNIQUE (repo_id, namespace, name, version))`
- `asset(id, repo_id CASCADE, path, component_id NULL CASCADE, kind CHECK metadata|artifact, store_id, sha256, size, content_type, created_at, last_verified, last_downloaded, UNIQUE (repo_id, path), FOREIGN KEY (store_id, sha256) REFERENCES blob ON DELETE RESTRICT)`, index on `(store_id, sha256)` so GC's foreign-key check is an index lookup.
- `download_log(ts, repo_id, component_id, asset_id, user_id, client_ip)`, partitioned by month like `audit_log`, no foreign keys (history outlives content). `db.Migrate` ensures its partitions too.

### `internal/repository/repo` contract

```go
var Formats = []string{"maven", "npm", "pypi", "go", "docker"}
var ErrNotFound = errors.New("repository not found")

type Repository struct {
    ID          int64   `json:"-"`
    Name        string  `json:"name"`
    Format      string  `json:"format"`
    Type        string  `json:"type"`                 // hosted | proxy | group
    BlobStore   string  `json:"blob_store,omitempty"` // name; empty for groups
    BlobStoreID int64   `json:"-"`
    Status      string  `json:"status"`
    Members     []string `json:"members,omitempty"`  // group only, ordered
    Proxy       *Proxy  `json:"proxy,omitempty"`      // proxy only
    Hosted      *Hosted `json:"hosted,omitempty"`     // hosted only
    WhitelistEnabled bool `json:"whitelist_enabled"`
}
type Proxy struct {
    URL                string `json:"url"`                  // http(s), required
    ContentTTLMinutes  int    `json:"content_ttl_minutes"`  // default 1440; -1 = never recheck
    MetadataTTLMinutes int    `json:"metadata_ttl_minutes"` // default 30
    NegativeTTLMinutes int    `json:"negative_ttl_minutes"` // default 60
    Username           string `json:"username,omitempty"`
    Password           string `json:"password,omitempty"`   // write-only: sealed in DB, never returned
    PasswordSet        bool   `json:"password_set"`         // output only
}
type Hosted struct {
    WritePolicy   string `json:"write_policy"`             // allow | allow_once (default) | deny
    VersionPolicy string `json:"version_policy,omitempty"` // maven only: release (default) | snapshot | mixed
}
type ValidationError struct{ Fields map[string]string } // field path → message; Error() joins them

func NewStore(pool *pgxpool.Pool, box *secret.Box) *Store
func (s *Store) List(ctx) ([]*Repository, error)              // sorted by name
func (s *Store) Get(ctx, name string) (*Repository, error)    // ErrNotFound
func (s *Store) Create(ctx, r *Repository, ev audit.Entry) error
func (s *Store) Update(ctx, name string, r *Repository, ev audit.Entry) error // name, format, type immutable
func (s *Store) Delete(ctx, name string, ev audit.Entry) error  // ErrInUse if a group member
func (s *Store) UpstreamPassword(r *Repository) (string, error) // for M5
```

- Validation (all field errors at once): name pattern; format known; type known; `go` cannot be hosted; blob store exists for hosted/proxy and is absent for groups; members exist, have the group's format, are not the group itself, and no member is a group that (transitively) contains this group; proxy URL is absolute http(s); TTLs ≥ -1; policies from their lists; `version_policy` only for maven. Defaults are filled in before validation.
- `Update` with an empty proxy `password` keeps the stored one; `"password": null` cannot be expressed, so clearing is done by sending `username` empty (clears both).
- Each write runs in one transaction that also writes `ev` (with `TargetType: "repository"`, `TargetID: name`, details = the repository without secrets) via `audit.Write`. Returned/listed repositories never carry `Password`.
- Cache: name → `*Repository`, filled on first `List`/`Get`, dropped after every committed write (single node). Callers must not modify returned values.

### `internal/storage/asset` and `internal/supplychain/policy` contract

```go
type Coord struct{ Namespace, Name, Version string }
type Asset struct {
    ID, RepoID int64; Path string; ComponentID *int64; Kind string
    StoreID int64; SHA256 string; Size int64; ContentType string
    CreatedAt, LastVerified time.Time; LastDownloaded *time.Time
}
var ErrNotFound = errors.New("asset not found")

func NewStore(pool *pgxpool.Pool, blobs *blob.Manager) *Store
func (s *Store) Get(ctx, repoID int64, path string) (*Asset, error)
func (s *Store) Put(ctx, repoID, storeID int64, path, kind, contentType string, coord *Coord, tw blob.TempWriter) (*Asset, error)
func (s *Store) Delete(ctx, repoID int64, path string) error            // component row removed when its last asset goes
func (s *Store) MarkVerified(ctx, id int64) error                         // proxy TTL refresh
func (s *Store) Open(ctx, a *Asset) (io.ReadSeekCloser, error)            // through the asset's blob store
func (s *Store) RecordDownload(ctx, a *Asset, userID *int64, clientIP string) error // download_log + last_downloaded
```

`Put` is one transaction: `blobs.Commit` (blob row, then store commit), component upsert when `coord` is set, asset upsert on `(repo_id, path)` (an overwrite points the asset at the new blob, refreshes `last_verified`). On error the transaction rolls back and the temp copy is aborted.

```go
type Decision struct{ Action string; Reasons []string } // Allow | Warn | Block constants
type Target struct{ RepoID int64; RepoName, Format string } // keeps policy independent of repo
type Evaluator interface {
    Check(ctx context.Context, t Target, c asset.Coord) (Decision, error)
    Filter(ctx context.Context, t Target, namespace, name string, versions []string) (map[string]Decision, error)
}
type AllowAll struct{}
```

### REST API

- **Error model** (`internal/platform/httpjson`): `{"error": {"code": "<code>", "message": "<text>", "fields": {"<field>": "<message>"}}}`; codes `bad_request`, `validation_failed` (422), `unauthorized`, `forbidden`, `not_found`, `conflict`, `internal`. `auth` switches to it.
- **Authz:** every `/api/v1` route except `POST /session` and `GET /openapi.json` needs a principal. Blob stores: `system:blobstores:read|edit`. Repositories: list shows repos the principal can `browse` (repo) or `read` (repo-admin); get needs one of those; create and delete need `system:repositories:edit`; update needs `repo-admin:<format>:<name>:edit`.
- **Routes:**

| Route | Does |
|---|---|
| `GET /api/v1/openapi.json` | the OpenAPI 3.1 document (embedded file) |
| `GET /api/v1/blob-stores`, `POST`, `GET /{name}`, `DELETE /{name}` | file or S3 store; S3 secret write-only (sealed); the new store is opened and checked before it is saved; delete → 409 while a repository or blob uses it |
| `GET /api/v1/repositories`, `POST`, `GET /{name}`, `PUT /{name}`, `DELETE /{name}` | as above; delete → 409 while a group lists it |

- `blob.Manager` gains `Add(ctx, name, type, config) (*Info, error)` and `Remove(ctx, name) error`, each in a transaction with its audit row.
- **OpenAPI:** `internal/api/openapi.json`, hand-written, embedded. A test walks the mux patterns registered under `/api/v1` and fails if any route is missing from the document (and vice versa).

### Repository content routing (`internal/repository/format`)

`Module{Name() string; Serve(rc *RequestContext, w, r)}`, `RequestContext{Repo *repo.Repository; Principal *auth.Principal; Path string}`. Handler for `/repo/{repo}/{path...}`: authn middleware with challenge; unknown repo → 404; repo `offline` → 503; principal lacks `repo:<format>:<repo>:browse` and `read` → 401 for no principal (with challenge), 403 otherwise; no module for the format → 501. The module does action-specific checks (read vs add). Shared services are added to `RequestContext` when a module first needs them.

## Tasks

- [x] Spec, migrations 00006 and 00007
- [x] `internal/repository/repo` + tests (teammate)
- [x] `internal/storage/asset`, `internal/supplychain/policy` + tests (teammate)
- [x] `internal/platform/httpjson`, `auth` on the error model
- [x] `blob.Manager.Add/Remove`, `internal/api` (blob stores, repositories), OpenAPI document + coverage test
- [x] `internal/repository/format` routing + tests
- [x] wiring, 002/005 updates, Handoff

## Verification

1. `scripts/test.sh -count=1` passes.
2. Manual with curl as admin: create an S3 blob store on the dev SeaweedFS, a maven hosted and a maven proxy repo on it, a maven group of both; update the proxy TTL; deleting the hosted repo → 409 (group member); delete the group, then the hosted repo; `GET /api/v1/openapi.json` → 200; `audit_log` has one row per change; `GET /repo/<name>/x` → 501.

## Handoff

- Done. `scripts/test.sh` passes (15 packages). Manual run: S3 store on the dev SeaweedFS, maven hosted + proxy + group, proxy TTL update, deletes blocked with 409 while a group lists the repo or a repo uses the store, `/repo/maven-central/...` → 501, `openapi.json` → 200, one audit row per change, no secret in audit details.
- `repo` choices: name, format, type and blob store are fixed after create (moving stores is Phase 4); TTL 0 means "default"; a `proxy`/`hosted`/`members` block on the wrong type is a field error; group writes lock `group_member` so concurrent updates cannot form a cycle; Create/Update leave the plaintext password in the caller's struct, so always respond with `Get(name)`.
- `asset` limits: a `Put` that fails after `blobs.Commit` (e.g. a foreign-key error on the asset) leaves the object in the store without a blob row, so GC never removes it; overwriting a path with another coord leaves the old component if it was its last asset; `Put` and `Delete` on the same path at once can deadlock (Postgres aborts one). Revisit when format modules write real traffic (M6).
- Package layout regrouped by domain in this milestone (002 §2); files split by concern.
- Next: M5 (upstream fetcher), new spec 010.
