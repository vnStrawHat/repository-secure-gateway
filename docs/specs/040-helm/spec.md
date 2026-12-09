# 040: Helm charts

Status: Done · Updated: 2026-12-03

## Context

Phase 6 of [005](../005-implementation-plan/spec.md).
- Teams deploy to Kubernetes with Helm charts. Some charts come from public chart repositories, others are built in house.
- A chart repository is plain HTTP:
  - an `index.yaml` lists every chart version with its download URLs and digest;
  - the client downloads `.tgz` archives from those URLs.
- Follows the format checklist of [039](../039-raw/spec.md).

## Goals / Non-goals

Goals:
- `helm` repositories, hosted, proxy and group, usable with `helm repo add`, `helm pull`, `helm template` and `helm install`. `helm install` was not run (it needs a cluster).
- Hosted: upload a packaged chart with one `PUT`; the gateway reads `Chart.yaml` and maintains the index.
- Proxy: the upstream index is filtered by policy and rewritten so every download goes through the gateway.
- Group: one index merged from the members, each filtered by its own policy.
- Policy: rules, exceptions and the whitelist work on chart name and version, as for Docker. There is no intel source for charts.

Non-goals:
- `helm push` to a chart repository: stock Helm pushes only to OCI registries. Charts are pushed to a Docker repository instead (`helm push chart.tgz oci://<gateway>/<docker repo>/charts`), which works and is tested.
- Provenance files (`.prov`).
- Chart signing.

## Design

### URLs

| Path | Meaning |
|---|---|
| `/index.yaml` | the repository index |
| `/charts/<name>/<name>-<version>.tgz` | one chart archive |
| `PUT /<file>.tgz` (hosted) | upload: `curl -T demo-1.0.0.tgz <repo URL>` |

- The index is written as JSON, which is valid YAML, so every value keeps its exact text. An unquoted `appVersion: 1.10` in an upstream index becomes the string `"1.10"`, never the number `1.1`.
- YAML aliases in an index or a `Chart.yaml` are refused: generated indexes have none, and expanding them can multiply the work. Nesting is limited to 64 levels.
- Index URLs are relative (`charts/<name>/<name>-<version>.tgz`), so the client sends its gateway credentials with every download.
- Components:
  - namespace `""`, name = chart name, version = chart version;
  - asset kind `artifact` for archives, `metadata` for indexes.

### Hosted

- An upload is at most 32 MiB.
- The gateway reads `Chart.yaml` from the archive's top directory. It stops after at most 256 MiB of uncompressed data and rejects a `Chart.yaml` over 1 MiB.
- It requires:
  - `apiVersion`;
  - `name`: letters, digits, `.`, `_` and `-`, at most 100 characters;
  - `version`: SemVer 2.
- It stores the archive at the canonical path.
  - `allow_once` answers 409 for an existing version, `deny` 403.
  - `add` is needed for a new path, `edit` to overwrite.
- It then rewrites the stored index (`/index.yaml`, JSON).
  - The entry holds the `Chart.yaml` fields plus `urls`, `digest` (sha256) and `created`.
  - Uploads and deletes of one repository take one lock, so concurrent uploads never lose an entry.
- `DELETE /charts/<name>/<name>-<version>.tgz` removes the archive and its index entry.
- After a cleanup run, the index drops entries whose archive is gone (reindexer).
- Audited as `content.upload` and `content.delete`.

### Proxy

- The upstream `<url>/index.yaml` is cached with the metadata TTL. Indexes over 128 MiB are refused.
- The parsed index is kept in memory per proxy, keyed by the stored copy's sha256, as for the PyPI root ([034](../034-confirm-gaps/spec.md)).
- Entries without a URL or with a version that is not SemVer are dropped.
- Downloading a chart:
  1. Look up its entry in the upstream index.
  2. Resolve the first URL against the index URL. It may be on another host; upstream credentials go only to the proxy URL's host.
  3. Fetch it through the outbound settings and check it against the entry's `digest` before storing it.

### Group and policy

- Each leaf's entries are filtered by that leaf's policy. The group merges them, and the first member wins for a name and version.
- Versions are sorted newest first (SemVer).
- A blocked version is dropped from the index, and its archive answers 403 (payload block, audited).
- Content scopes:
  - Reading the index needs `/index.yaml` in scope.
  - The index then lists only charts whose archive path is in scope. Example patterns: `/index.yaml` and `/charts/acme-*/**`.
- Policy formats gain `helm`, with SemVer ordering. Cleanup gains `helm`; pre-releases are SemVer pre-releases.

## Tasks

- [x] Migration, format lists, policy formats; module `helm` (index model, hosted upload/delete, proxy, group, reindexer) + tests
- [x] OpenAPI enums; UI: format, snippet, path examples, version check placeholder, policy format
- [x] e2e with the real `helm` client: `repo add`, `pull`, `template` through hosted, proxy and group; a blocked version missing from the index; `helm push` to a Docker repository
- [x] Docs: 001, 002, 005; Handoff

## Verification

1. `scripts/test.sh -count=1` passes; UI typecheck, tests and build pass.
2. Unit tests:
   - Upload, then the index lists the chart with digest and a relative URL.
   - `allow_once` answers 409; a bad `Chart.yaml` (missing, bad name, bad version, too large) answers 400.
   - Delete removes the entry.
   - Proxy: an upstream index with an absolute URL on another host serves the chart, and a digest mismatch is refused. `appVersion: 1.10` and unknown fields survive.
   - A blocked version is absent from the index and answers 403.
   - The group merges indexes.
   - A scoped user sees only charts in scope.
3. `scripts/e2e.sh` passes with `TestHelm`.
   - `helm package` builds the test charts.
   - Upload goes through `PUT`.
   - `helm repo add`, `helm pull` and `helm template` run against hosted, proxy and group.
   - A version outside the proxy's whitelist is not offered: `helm pull --version` of it fails, and its archive answers 403.
   - `helm push` to `oci://<gateway>/docker-hosted/charts` and `helm pull` back.

## Handoff

- Done: unit tests (`format/helm`), UI checks and `TestHelm` pass.
- The e2e uses `.cache/bin/helm.exe` (falls back to PATH, skips when neither has it).
- Next: nothing open.
