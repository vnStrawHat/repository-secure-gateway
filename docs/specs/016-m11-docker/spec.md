# 016: M11 Docker

Status: Done · Updated: 2026-12-02

## Context

Eleventh milestone of [005](../005-implementation-plan/spec.md); fifth and last format module. Docker owns its HTTP routes (002 §3, §4, §5.4): `/v2/` and `/auth/token`, path-based repositories (`host/<repo>/<image>:<tag>`).

## Goals / Non-goals

Goals:
- Registry API v2 (OCI distribution): ping, manifests (GET/HEAD/PUT), blobs (GET/HEAD), uploads (POST, PATCH, PUT, GET, DELETE; monolithic and chunked; cross-repo mount), tags list.
- Token auth: `/auth/token` (GET with Basic, POST password grant) issues short JWTs scoped to `repository:<repo>/<image>:pull,push`.
- Hosted (push/pull), proxy (pull; upstream bearer-token handshake; `library/` for single-segment names on the public hub), group (pull from the first member).
- `docker-gc` task: expired upload sessions and layers no manifest references.

Non-goals: `_catalog`, DELETE of manifests/blobs/tags, referrers API, schema 1 manifests, foreign layers, image scanning (Phase 5), registry webhooks.

## Design

### Packages

| Package | Owns | Built by |
|---|---|---|
| `internal/repository/format/docker` `path.go`, `manifest.go`, `errors.go`, `token.go` | registry path parsing, manifest parsing and references, registry error model, JWT issue/verify + scope parsing | teammate |
| `internal/repository/format/docker` `routes.go`, `auth.go`, `pull.go`, `push.go`, `uploads.go`, `proxy.go`, `gc.go` | protocol, sessions, proxy, GC | lead |
| `internal/repository/upstream` | `Request.Accept`; upstream bearer-token handshake (401 `Bearer realm=...` → token → retry, tokens cached per repo and scope until expiry) | lead |

### Storage layout (asset paths inside the repo)

| Path | Kind | Coord |
|---|---|---|
| `/<image>/manifests/sha256:<hex>` | artifact | none |
| `/<image>/manifests/<tag>` | metadata | `Name` = image, `Version` = tag |
| `/<image>/blobs/sha256:<hex>` | artifact | none |
| `/<image>/tags/list` (proxy only) | metadata | none |

A tag is an asset whose bytes are the manifest it points to; blob dedup makes it a pointer at no storage cost. Only `sha256` digests are accepted; the asset's sha256 must equal the digest (checked on upload, and on proxy fetch before the store (spec 032); mismatch → not stored, 502 / 400 `DIGEST_INVALID`).

### Paths (`/v2/` + `<repo>/<image>/...`, image may have several segments)

| Request | Handler |
|---|---|
| `GET /v2/` | 200 `{}` with a valid token; else 401 `WWW-Authenticate: Bearer realm="<base>/auth/token",service="rsg"` |
| `GET/HEAD /v2/<repo>/<image>/manifests/<tag or digest>` | pull; headers `Docker-Content-Digest`, `Content-Type` (stored media type) |
| `PUT /v2/<repo>/<image>/manifests/<ref>` | push manifest (hosted) |
| `GET/HEAD /v2/<repo>/<image>/blobs/<digest>` | pull blob |
| `POST /v2/<repo>/<image>/blobs/uploads/` (`?digest=` monolithic, `?mount=&from=` mount) | push |
| `PATCH/PUT/GET/DELETE /v2/<repo>/<image>/blobs/uploads/<uuid>` | push |
| `GET /v2/<repo>/<image>/tags/list` (`n`, `last`) | tags |

Errors use the registry model `{"errors":[{"code","message","detail"}]}` with its codes (`NAME_UNKNOWN`, `MANIFEST_UNKNOWN`, `BLOB_UNKNOWN`, `BLOB_UPLOAD_UNKNOWN`, `DIGEST_INVALID`, `MANIFEST_INVALID`, `MANIFEST_BLOB_UNKNOWN`, `UNAUTHORIZED`, `DENIED`, `UNSUPPORTED`, `TOOMANYREQUESTS`).

### Token auth

- `/auth/token`: `GET` with optional Basic (password or user token); `POST` form `grant_type=password` (username, password). Scopes `repository:<repo>/<image>:<actions>`; each requested action is granted when the principal holds `repo:docker:<repo>:read` (pull) or `:add` (push; also needs read). Unknown repos and other scope types grant nothing. Anonymous (when enabled) gets pull only. Wrong credentials → 401.
- JWT HS256, 5 minutes, claims `iss` `rsg`, `aud` `rsg`, `sub` username, `uid`, `gen` (security generation), `iat`, `exp`, `access` `[{type,name,actions}]`. Key: HMAC-SHA256 of the configured secret key with a per-process random nonce, so tokens die with the process; a token whose `gen` differs from the current generation is rejected (revocation takes effect at the client's next token request).
- Response `{"token","access_token","expires_in":300,"issued_at"}`.
- `/v2/` requests: Bearer JWT required (anonymous pull also goes through a token). The action needed (pull for GET/HEAD, push for the rest) must be in `access` for `<repo>/<image>`; else 401 with a challenge carrying the needed scope.

### Push

- Upload sessions live in memory (single node) with their data in `<data_dir>/uploads/docker/<uuid>`; the directory is emptied at startup. A session belongs to one repo, image and user.
- `PUT ?digest=`: the temp file is streamed into the repo's blob store (`Store`), the sha256 compared with the digest (mismatch → asset deleted, `DIGEST_INVALID`).
- Mount: when the user may pull `from` and the source repo is on the same blob store and holds the blob → the asset is created from the existing blob (201); otherwise a normal session starts (202).
- Manifest PUT: body ≤ 4 MiB; parsed (OCI image manifest, OCI index, Docker v2 schema 2 manifest and list); every referenced blob (config, layers) or child manifest must exist in this repo and image (`MANIFEST_BLOB_UNKNOWN`). Stored by digest; when `<ref>` is a tag the tag asset is written too. Write policy: `deny` → `DENIED`; `allow_once` → an existing tag pointing elsewhere cannot move (`DENIED`, "tag is immutable"); `allow` moves it. Audit `content.upload` per tag push.

### Proxy and group

- Upstream URL `<proxy URL>/v2/<upstream image>/...`; upstream image = `library/<image>` when the image has one segment and the proxy URL host is the public hub (`registry-1.docker.io`). Manifests are requested with `Accept` for the four manifest media types.
- Manifests by tag: kind metadata (metadata TTL); by digest: artifact. Blobs: artifact; redirects followed (credentials never follow to another host).
- Group: first member that has it; `tags/list` merges members' lists.
- Policy: `Check(holder, {Name: image, Version: tag})` on manifest GET by tag. A manifest by digest passes when the digest itself passes, or when a tag of the image that passes points at it, directly or through its index (spec 034). Blobs are not checked: the manifest is the gate.

### `docker-gc` (daily, `30 2 * * *`)

Removes upload sessions idle for more than 1 hour, and in hosted and proxy repositories blob assets older than 24 hours that no stored manifest of the same image references, by tag or by digest (`blob-gc` then reclaims the bytes). Untagged manifests stay, so pinned digests keep working; cleanup policies remove tags and the images only they reached ([036](../036-cleanup-criteria-docker/spec.md)).

## Tasks

- [x] Spec
- [x] pure parts (path, manifest, errors, token) + tests (teammate)
- [x] fetcher `Accept` + bearer handshake
- [x] routes, auth, pull, push, uploads, proxy, group, gc + tests
- [x] wiring; client check with `wslc`; 002/005 updates, Handoff

## Verification

1. `scripts/test.sh -count=1` passes.
2. With `rsg` running: `docker-hosted`, `docker-hub` (proxy of the public hub through the outbound proxy), `docker-public` (group). `wslc login`, `wslc pull <host>/docker-public/alpine:3.20` (official image through the proxy), tag and `wslc push <host>/docker-hosted/demo/alpine:1`, remove local images, pull it back through the group.

## Handoff

- Done. `scripts/test.sh` passes. Client check with `wslc` (WSL container CLI) against `rsg` on 127.0.0.1:8080: `wslc login` (token flow), `wslc pull <host>/docker-public/alpine:3.20` (group → proxy of the public hub through the outbound proxy; `library/` added, upstream bearer handshake), tag and `wslc push <host>/docker-hosted/demo/alpine:1` (HEAD 404 → POST/PATCH/PUT upload → PUT manifest; a second push of the same digest is accepted under `allow_once`), local images removed, pulled back through `docker-public` and run (`/etc/alpine-release` = 3.20.10). In Git Bash, `wslc run` arguments that look like paths need `MSYS_NO_PATHCONV=1`.
- Mounts from a group are refused (the source must be hosted or proxy on the same blob store); clients then upload normally.
- Error codes beyond the spec list used by the handlers: `NAME_INVALID`, `BLOB_UPLOAD_INVALID`, `UNAVAILABLE`, `UNKNOWN`.
- Next: Phase 3, M12 (Intel), spec 017.
