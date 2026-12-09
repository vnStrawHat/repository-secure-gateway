# 035: Proxy error reasons and npm commands

Status: Done · Updated: 2026-12-03

## Context

Phase 6 of [005](../005-implementation-plan/spec.md).
- A proxy that cannot reach its upstream, and has no cached copy, answers a bare `502 upstream unavailable`. The admin cannot tell a refused connection from an upstream 503 or an open circuit without reading the server log.
- Hosted npm repositories support `publish`, `install` and `whoami` only ([012](../012-m7-npm/spec.md)). Teams also use `unpublish`, `deprecate`, `dist-tag`, `search`, `ping`, `login`/`logout` and `audit`.

## Goals / Non-goals

Goals:
- A 502 from a proxy (or a group whose members all failed) says why, per member.
- The npm commands above work with the real `npm` client.

Non-goals:
- `npm owner`, `npm access`, `npm team`, `npm token`, `npm profile`: the gateway's own roles and tokens cover them.
- Web login (`/-/v1/login`); the `/-/all` endpoint.
- Search on upstream registries: search covers what the gateway holds.

## Design

### Error reasons (#13)

A stale cached copy is still served when the upstream fails (010). Without one, the answer is 502 with a reason per failing proxy:

```json
{"error": "upstream unavailable: npm-proxy: upstream answered 503; npm-proxy-2: circuit open after repeated failures, next try in 1m40s"}
```

| Cause | Reason text |
|---|---|
| Non-200/404/410 status | `upstream answered <status>` |
| Connection timeout or deadline | `upstream timed out` |
| DNS failure | `upstream host not found` |
| Connection refused or reset | `connection refused` / `connection reset` |
| TLS or certificate error | `TLS handshake failed` |
| Outbound proxy error | `outbound proxy failed` |
| Body stalls | `upstream sent no data for 1m0s` |
| Body cut | `connection lost while downloading` |
| Checksum mismatch | `content does not match its checksum` |
| Breaker open | `circuit open after repeated failures, next try in <d>` |
| Anything else | `connection failed` |

- The reason never names the upstream URL or host: anonymous clients can see it. The full error, host included, stays in the server log.
- `upstream.Unavailable` carries the repository, the reason and the cause. It matches `ErrUnavailable` through `errors.Is`. Modules keep the joined errors of all failing members instead of a flag, and `WriteError` prints every reason.
- Docker answers in its own error envelope: code `UNAVAILABLE` with the same message.

### npm commands (#2)

Hosted repositories only, unless the table says otherwise. Writes need the action shown, are checked against the content scope of the package path, refuse read-only repositories (write policy `deny`), and are audited. `allow_once` does not stop unpublish: deleting needs `delete`, as it does in the UI.

| Command | Request | Action | Behavior |
|---|---|---|---|
| `npm unpublish pkg@v` | `GET /pkg?write=true`, `PUT /pkg/-rev/<rev>` (packument without v), `DELETE …/pkg/-/pkg-v.tgz/-rev/<rev>` | delete | The PUT removes the dropped versions' tarballs, components and packument entries and repairs dist-tags (as cleanup reindex does). The tarball DELETE then answers 200 even when already gone. |
| `npm unpublish pkg --force` | `DELETE /pkg/-rev/<rev>` | delete | All tarballs, components and the packument go. |
| `npm deprecate pkg@range msg` | `PUT /pkg` with the full packument, no attachments | edit | Only the `deprecated` field of existing versions is taken from the body; an empty message removes it. |
| `npm dist-tag add/rm/ls` | `PUT/DELETE /-/package/<pkg>/dist-tags/<tag>`, `GET /-/package/<pkg>/dist-tags` | edit (read for ls) | The tag must name an existing version; `latest` cannot be removed. `ls` works on every repository type, from the served (filtered) packument. |
| `npm search text` | `GET /-/v1/search?text=&size=&from=` | read | All types. Searches names the repository holds (hosted and cached), as the Search screen does (022), newest version per name, sorted by name. |
| `npm ping` | `GET /-/ping` | read | All types: `{}`. |
| `npm login` (`--auth-type=legacy`) | `PUT /-/user/org.couchdb.user:<name>` with name and password | none | Verifies the password (local or LDAP) and creates a user token named `npm login <date time>`; answers `{"ok": true, "token": …}`. Audited as `token.create`. Wrong password: 401. |
| `npm logout` | `DELETE /-/user/token/<token>` | none | Revokes that token if it belongs to the caller. |
| `npm audit` | `POST /-/npm/v1/security/advisories/bulk` (`{name: [versions]}`, gzip allowed) | read | All types. Answered from the gateway's intel (017), not an upstream: per name, each advisory affecting any listed version, with `vulnerable_versions` built from the OSV ranges. |

- Write paths may also arrive as `/repo/<repo>/<pkg>/-/<file>/-rev/<rev>`: the client builds the tarball DELETE from the tarball URL's path. The module strips that prefix when it names the requested repository.
- `_rev` is served on packuments (`1-<first 32 hex of the body's sha256>`) because the client copies it into write URLs. It is not checked: writes are serialized by the per-package lock.
- Severity for audit: `LOW→low`, `MEDIUM→moderate`, `HIGH→high`, `CRITICAL→critical`, malicious → `critical`, unknown → `moderate`. `id` is a stable 31-bit FNV hash of the advisory id; `url` is `https://osv.dev/vulnerability/<id>`.
- `vulnerable_versions`: each OSV range becomes `>=introduced <fixed` (or `<=last_affected`), ranges joined with `||`; listed versions are added as exact versions; `introduced: 0` drops the lower bound.

## Tasks

- [x] `upstream.Unavailable`, reasons, breaker retry time; modules keep joined errors; `WriteError` and the Docker envelope print reasons
- [x] npm: `_rev`, unpublish (version, all), deprecate, dist-tag, search, ping, login/logout, audit
- [x] Tests: unit per command and reason; e2e with the real `npm` client
- [x] Docs: 010, 012, 002 §3.1, 005 decisions

## Verification

1. `scripts/test.sh -count=1` passes.
   - `upstream` tests check each reason and that no reason contains the upstream host.
   - npm module tests cover each command, including permission and write-policy refusals.
2. `scripts/e2e.sh` passes. Case "D3 registry commands" runs the real `npm` client:
   - `unpublish` (one version, then `--force`), `deprecate`, `dist-tag add/ls/rm`, `search`, `ping`;
   - `whoami` and `logout` with a token from the login request;
   - `audit --package-lock-only` on a lockfile with a version under a loaded advisory.

## Handoff

- Done: unit tests and `scripts/e2e.sh -run TestNpm` pass.
- `npm login` prompts cannot be fed from a pipe on Windows ("Exit handler never called"). The e2e case therefore sends the login request npm sends (`PUT /-/user/org.couchdb.user:<name>`), then uses the token with the real client. The unit test covers a wrong password and the token's revocation.
- Arguments with spaces break `npm.cmd` under Go's `exec` (it goes through `cmd.exe`): e2e arguments avoid spaces.
- The login request skips the access checks through the router's `opener` interface. It is the only request that does.
- Next: nothing open.
