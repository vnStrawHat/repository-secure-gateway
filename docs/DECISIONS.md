# Decisions

Why the gateway is built as it is, and what it leaves out on purpose. Only what the code cannot say for itself is here. Read it before changing a design; add a line when a decision is made; delete a line that no longer holds.

The specs these lines came from are in git: `git ls-tree --name-only f9cc09e docs/specs/` lists them, `git show f9cc09e:docs/specs/<NNN-slug>/spec.md` prints one.

## Shape

- One binary; state lives only in Postgres and the blob store. No broker, no Redis: the job queue, schedules and locks are Postgres rows (`FOR UPDATE SKIP LOCKED`), so there is one thing to run and to back up.
- One active process: the in-memory caches, the scheduler and Docker upload sessions rely on it. Several replicas are one leader and standbys that forward to it, never active-active.
- `net/http` only, no web framework. A format is a Go package registered at compile time; no runtime plugins.
- A format module owns its HTTP handler and calls the core services; the core calls no hooks in a module. Docker forces this: uploads in several requests, `/v2/`, a bearer token flow.
- No global `WriteTimeout`: it would cut large downloads off.

## Proxy and storage

- A proxy miss is not streamed: every client, the first too, waits until the whole upstream body is downloaded and verified, then is served from the cache. No client ever receives a body that fails its checksum. The cost is time to first byte on a cold large file; an ingress in front needs a read timeout above the longest cold download.
- A checksum mismatch is answered 502 and nothing is stored, with no override.
- The upstream's original metadata is cached and filtered on each response, so a change of policy or intel applies at once, with no purge.
- Blob GC keeps no reference count: the foreign key from asset to blob (`ON DELETE RESTRICT`) is the reference check, and a writer upserts the blob row before it commits.
- Moving a repository to another blob store copies shared blobs, never moves them: other repositories still read them.

## Supply chain

- Checks are offline: a request reads the gateway's database only, never an external source. An air-gapped import takes the source's own published file; no packaging tool.
- A repository serves before any intel is loaded; each check uses what is loaded at that moment.
- Order of a decision: malicious is always blocked, and the whitelist cannot override it, only an exception can; then the whitelist; then the rules.
- Payloads are blocked, descriptors are not (`.pom`, Go `.mod` and `.info`): dependency resolution fetches descriptors of versions it never uses, and must not break.
- npm, PyPI, Maven, Go, Helm: a blocked version is hidden from metadata, so a client resolving a range picks an allowed one. apk, apt, yum: the index lists every package and a blocked one is refused on download (the user's choice).
- A group has no policy of its own: each member's content passes that member's policy, so a group cannot bypass it.
- A Docker image has no package coordinates: it is checked by an offline scan of the stored image, the manifest is the gate (not the blobs), and a pull is not held until a scan finishes.
- Raw files have no coordinates and no intel: no policy applies to them.
- Formats call `Policy.Check` on payloads and `Policy.Filter` on metadata. Change the evaluator, not the call sites.

## Access

- A CLI cannot sign in through SSO, so a user token is the bridge. A token is 32 random bytes; its sha256 is stored, with no slow hash, because it already has high entropy.
- The last active local administrator cannot be disabled, demoted or deleted by any path: an identity provider's outage must not lock the gateway out.
- Every change of access is audited and drops cached sign-ins, so it holds on the next request.
- A secret is write-only: the API never returns one, and a token is shown once.
- Anonymous access is a switch per repository: read only, the whole repository.
- A content scope is a list of path patterns, not an expression language: stored paths are request paths, so patterns cover every format.

## UI

- A status is never shown by colour alone: a dot and a label.
- Never load everything: the target is hundreds of repositories and millions of components.
- Every block says what it is and gives the next step.
- Example and mock data use `example.com` and made-up IDs.

## Left out on purpose

- Hosted Go repositories; the gateway never runs `git`.
- Docker: `_catalog`, deleting manifests or tags over the registry API, signatures and SBOM attestations.
- PyPI: the legacy JSON API and PEP 658 metadata files.
- npm: `owner`, `access`, `team`, `token`, `profile` and web login (the gateway's roles and tokens cover them); search on upstream registries (search covers what the gateway holds).
- `helm push` to a chart repository: Helm pushes only to OCI registries, so a chart is pushed to a Docker repository.
- Signing packages: the gateway signs the indexes it generates; proxied packages keep their upstream signatures.
- Retention of the audit log: a security record, kept until asked otherwise. Retention per repository.
- Notifications: digests, templates, per-user subscriptions; a receiver adapts the JSON.
- Cleanup: a schedule per policy.
- Directory listings over a repository's URL: Browse lists files.
- Self-registration; managing another user's tokens.
- OIDC: refresh tokens, single logout. SAML: IdP-initiated sign-in, encrypted assertions, single logout.

## Rules no test holds yet

Each is true of the code today, and nothing fails when it breaks. Write the test, then delete the line.

- A group cannot bypass a member's policy.
- A descriptor answers 200 under a blocking rule, in every format that has one.
- A sealed secret never appears in a response of the API.
- A 502 never names the upstream host.
