# 039: Raw files

Status: Done · Updated: 2026-12-03

## Context

Phase 6 of [005](../005-implementation-plan/spec.md).
- Teams keep build tools, installers, test fixtures and other files that belong to no package format.
- Today they live on file shares or are downloaded from the Internet at build time.
- This spec is also the first format added after the five originals. Its Tasks list is the checklist for the formats that follow (040–043).

## Goals / Non-goals

Goals:
- `raw` repositories, hosted, proxy and group, for any file tree.
- `curl -T` / `PUT` to upload, `GET` / `HEAD` (with Range) to download, `DELETE` to remove.
- Search, browse, content scopes, cleanup and the download log work as for other formats.

Non-goals:
- Directory listings over the repository URL: the browse screen lists files.
- Policy: raw files have no package coordinates and no intel. No rules, exceptions or whitelist apply. The UI hides the Whitelist tab, the version check and the component screen's advisories and exception button.
- Multi-file upload forms.

## Design

### Paths and components

- Any path under `/repo/<name>/` that names a file. It may not end in `/`, and its segments may not be empty, `.` or `..`. The path is at most 1024 bytes.
- Each file is one component:
  - namespace = its directory without the leading `/` (`""` at the root);
  - name = the file name;
  - version = `-`: raw files have no versions, and the browse tree needs a non-empty version level.
- Asset kind `artifact`. The content type is guessed from the extension (`mime.TypeByExtension`), else `application/octet-stream`.
- Repositories share the web UI's origin. Every served file and generated index (all formats) therefore carries `X-Content-Type-Options: nosniff` and `Content-Security-Policy: sandbox`, so an uploaded `.html` or `.svg` never runs script in a viewer's session. Package clients ignore both headers.

### Hosted

- `PUT` stores the body. The write policy applies as for Maven: `allow`, `allow_once` (409 on an existing path) or `deny` (read-only).
- Permission `add` is needed for a new path, `edit` to overwrite. Each upload is audited as `content.upload`.
- `DELETE` needs `delete` and is audited as `content.delete`. It answers 204, or 404 for a missing path.
- Content scopes ([024](../024-content-scopes/spec.md), [037](../037-shared-scopes/spec.md)) see the request path, as for other formats.

### Proxy and group

- Proxy: `GET` fetches `<upstream URL><path>`, caches it with the content TTL and serves it. 404s are cached negatively ([010](../010-m5-upstream/spec.md)). No checksum check: raw upstreams publish none in a common form.
- Group: the first member that has the path wins.
- Proxy and group repositories answer 405 to `PUT` and `DELETE`.

### Cleanup

- Raw is a cleanup format. Last download, publish date, path regex, `retain` and `keep_regex` apply.
- `release_type` is refused, as for Docker. `retain` counts versions of a name, so with one version per file it keeps every file.

### Touch points (checklist for new formats)

| Place | Change |
|---|---|
| migration | `repository.format` and `cleanup_policy.format` checks |
| `repo.Formats`, `cleanup.Formats` | add the format |
| `cmd/rsg/services.go` | register the module; a cleanup reindexer if the format has indexes |
| `internal/repository/format/<fmt>` | the module |
| policy (`exceptions.go` formats map, `match.go`, `intel/ecosystem.go`) | only for formats with policy |
| OpenAPI | format enums |
| web `types.ts` `Format`, `repositories/model.ts` formats (`hasPolicy`), `snippets.ts`, access `pathExamples`, cleanup `hasReleases`, detail tabs | add the format |
| e2e `setup_test.go` `newEnv` | formats without policy get no origin exception |
| docs | 001 §1, 002 §3.1, 004 if screens change |

## Tasks

- [x] Migration, `repo.Formats`, `cleanup.Formats`, module `raw` (hosted, proxy, group) + tests
- [x] OpenAPI enums; UI: format list, snippet, path examples, cleanup format, no Whitelist tab for raw
- [x] e2e: `curl` upload, download (hosted, proxy, group), delete
- [x] Docs: 001, 002, 005; Handoff

## Verification

1. `scripts/test.sh -count=1` passes; UI typecheck, tests and build pass.
2. Unit tests:
   - Hosted: upload, download with Range and HEAD, `allow_once` refusing an overwrite, delete, content scope on upload, an `.html` file served inert.
   - Bad paths are refused.
   - Proxy fetches and caches.
   - The group answers from the first member that has the file.
   - Cleanup by path regex removes a raw file.
3. `scripts/e2e.sh` passes with `TestRaw`:
   - `curl -T` uploads to hosted;
   - `curl` downloads through the group and through a proxy of the hosted repository;
   - `curl -X DELETE` removes the file.

## Handoff

- Done: unit tests (`format/raw`), UI checks and `TestRaw` pass.
- Next: nothing open.
