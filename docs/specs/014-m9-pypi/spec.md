# 014: M9 PyPI

Status: Done · Updated: 2026-12-02

## Context

Ninth milestone of [005](../005-implementation-plan/spec.md), first of Phase 2; third format module (002 §3.1). Same content services as M6/M7 ([011](../011-m6-maven/spec.md), [012](../012-m7-npm/spec.md)).

## Goals / Non-goals

Goals:
- PyPI hosted (`twine upload`, multipart streamed into the blob store), proxy (Simple API project pages fetched, filtered, file URLs rewritten to the gateway), group (project pages merged).
- Simple API: HTML (PEP 503) and JSON (PEP 691) by `Accept`; PEP 503 name normalization with a redirect to the normalized URL.
- Policy: `Check` on distribution files, `Filter` on the versions of a project page.

Non-goals: the legacy JSON API (`/pypi/<p>/json`), PEP 658/714 metadata files (the `core-metadata` / `data-dist-info-metadata` hints are removed, so installers download the distribution), deleting or yanking from the UI, `.egg` and other legacy upload types.

## Design

### Packages

| Package | Owns | Built by |
|---|---|---|
| `internal/repository/format/pypi` `name.go`, `filename.go`, `page.go`, `render.go` | normalization, file name parsing, project page model, HTML/JSON parse and render | teammate |
| `internal/repository/format/pypi` `module.go`, `read.go`, `upload.go` | protocol | lead |
| `internal/repository/upstream` | `Request.URL` (absolute upstream URL for files hosted elsewhere) | lead |

### Paths (inside the repo)

| Path | Meaning |
|---|---|
| `/simple/` | root index (spec 034): project names of hosted (stored pages), proxy (upstream root, parsed once per stored copy) and group (merged); HTML or JSON by `Accept`; not policy-filtered; `/simple` → 301 |
| `/simple/<project>/` | project page; `<project>` not normalized → 301 to the normalized path; missing trailing slash → 301 |
| `/packages/<normalized>/<filename>` | a distribution file (gateway layout for every repo type) |
| `POST /` (also `/legacy/`) | upload (`:action=file_upload`) |

Storage: project page at `/simple/<normalized>/` (kind metadata; hosted stores PEP 691 JSON, proxy stores the upstream body as fetched); files at `/packages/<normalized>/<filename>` (kind artifact).

### Pure helpers (teammate contract)

```go
func Normalize(name string) string // PEP 503: lowercase, runs of [-_.] → "-"
type Dist struct {
    Project string // normalized
    Version string
    Kind    string // "wheel" | "sdist"
}
func ParseFilename(filename string) (Dist, error) // wheel: name-ver(-build)?-py-abi-plat.whl; sdist: name-ver.tar.gz | name-ver.zip (name may contain "-": the version is the part after the last "-" that starts with a digit)
type File struct {
    Filename       string
    URL            string            // absolute or relative to the page URL as received
    Hashes         map[string]string // "sha256" → hex
    RequiresPython string
    Yanked         string            // "" = not yanked; reason (may be "true" for no reason) otherwise
    UploadTime     string            // RFC 3339, JSON only
    Size           int64             // JSON only, 0 unknown
}
type Page struct {
    Name  string // normalized project name
    Files []File
}
func ParseHTML(b []byte, name string) (*Page, error) // PEP 503 anchors: href (hash fragment → Hashes), data-requires-python (HTML-unescaped), data-yanked
func ParseJSON(b []byte) (*Page, error)              // PEP 691 v1
func Parse(contentType string, b []byte, name string) (*Page, error) // by content type / sniffing
func (p *Page) Versions() []string                   // distinct versions from file names (unparseable names skipped)
func (p *Page) Filter(keep func(version string) bool) bool
func Merge(pages []*Page) *Page                      // union by filename, first page wins
func (p *Page) Add(f File)                           // replace a file of the same name
func (p *Page) HTML(fileURL func(File) string) []byte  // PEP 503 page with #sha256= fragments, data-requires-python escaped, data-yanked; no metadata hints
func (p *Page) JSON(fileURL func(File) string) []byte  // PEP 691 v1: meta.api-version "1.1", name, files[{filename,url,hashes,requires-python,yanked,size,upload-time}], versions
```

### Module behaviour

| Request | hosted | proxy | group |
|---|---|---|---|
| GET project page | stored page | fetched (kind metadata), parsed | each leaf's page, filtered by that leaf's policy, merged |
| GET file | stored | URL taken from the leaf's project page, fetched with `Request.URL` (kind artifact) | first leaf whose page lists the file |
| POST upload | yes | 405 | 405 |

- Every page served is filtered by the holding repository's policy, then rendered with file URLs `<base>/repo/<repo>/packages/<normalized>/<filename>#sha256=<hex>` (base as in M7).
- `Accept` containing `application/vnd.pypi.simple.v1+json` → JSON (that content type); otherwise HTML `text/html` (`application/vnd.pypi.simple.v1+html` when asked for).
- **Upload:** `r.MultipartReader()`, fields read in order; `content` must be the last part and is streamed into `Store`. Required: `:action=file_upload`, `name`, `version`, `content`; `sha256_digest` checked against the stored blob when present (mismatch → 400, asset deleted). The file name must parse and match `name`/`version` (normalized). Permissions `add` / `edit` as in M6. Write policy: `deny` → 403, `allow_once` and the file exists → 409 ("file already exists"), `allow` replaces. The hosted project page is read, the file added (`requires_python` field kept), and written back under a per-project lock. Audit `content.upload`. Response 200.
- **Fetcher `Request.URL`:** when set, it is fetched instead of proxy URL + path (must be `http`/`https`); upstream credentials are sent only when its host equals the proxy URL's host. Cache key stays `Path`.

## Tasks

- [x] Spec
- [x] pure helpers + tests (teammate)
- [x] fetcher `Request.URL`; module (hosted, proxy, group) + tests
- [x] wiring; client check with `twine` and `pip`; 002/005 updates, Handoff

## Verification

1. `scripts/test.sh -count=1` passes.
2. With `rsg` running: `pypi-hosted`, `pypi-proxy` (public index through the outbound proxy), `pypi-public` (group). In `.tmp/pypi/` (a venv inside the project): build a tiny package, `twine upload --repository-url <hosted>/` with a token, then `pip install --no-cache-dir --index-url <group>/simple/` of that package and `six` succeeds.

## Handoff

- Done. `scripts/test.sh` passes. Client check (twine 7, pip 24, venv in `.tmp/pyvenv`): `twine upload` of a wheel and sdist to `pypi-hosted` (a second upload → 409), then `pip install --no-cache-dir --index-url <pypi-public>/simple/ rsg-demo-lib six` with the token in the URL; `six` came from the public index through the outbound proxy.
- Proxied files are checked against the sha256 their project page declares before they are stored (`Check.Want`, spec 032); a mismatch is not stored and answered 502.
- `Filter` drops files whose names do not parse (no version to check). JSON `yanked` is `true` when no reason is given.
- `formattest` clients no longer follow redirects.
- Next: M10 (Go), spec 015.
