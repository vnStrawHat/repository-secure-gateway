# 001: Product scope (v1)

Status: Approved (living document: update when another spec changes scope) · Updated: 2026-12-02

Tech stack: **Go**. Architecture: [002-architecture](../002-architecture/spec.md).

## 1. Format scope

| Format | Hosted | Proxy | Group | Notes |
|---|---|---|---|---|
| maven | ✔ | ✔ | ✔ | Release/Snapshot policy; groups merge `maven-metadata.xml` and regenerate its checksums |
| Docker | ✔ | ✔ | ✔ | Registry API v2 (OCI), layer sharing (dedup) |
| npm | ✔ | ✔ | ✔ | packument, dist-tags |
| PyPI | ✔ | ✔ | ✔ | Simple API (PEP 503/691) |
| Go | — | ✔ | ✔ | GOPROXY protocol |
| Helm | ✔ | ✔ | ✔ | Chart repositories (`index.yaml`); charts can also be pushed to Docker repositories as OCI artifacts ([040](../040-helm/spec.md)) |
| Debian (apt) | ✔ | ✔ | ✔ | `apt` repositories with a `Release` signed by a gateway OpenPGP key; proxies verify the upstream `InRelease` and every index and package against it; policy and advisories of the Debian or Ubuntu release the repository names ([042](../042-apt/spec.md), [044](../044-os-intel/spec.md)) |
| RPM (yum) | ✔ | ✔ | ✔ | `yum` repositories with a `repomd.xml` signed by a gateway OpenPGP key; proxies verify the upstream signed `repomd.xml`, or each package's signature for upstreams that sign only packages; policy and advisories of the AlmaLinux, Rocky Linux or Red Hat Enterprise Linux release the repository names ([043](../043-yum/spec.md), [044](../044-os-intel/spec.md)) |
| Alpine (apk) | ✔ | ✔ | ✔ | `apk` repositories with an index signed by a gateway key; proxies verify the upstream signature first; policy and advisories of the Alpine release the repository names ([041](../041-signing-apk/spec.md), [044](../044-os-intel/spec.md)) |
| raw | ✔ | ✔ | ✔ | Any file tree over plain HTTP (`PUT`, `GET`, `DELETE`); no policy ([039](../039-raw/spec.md)) |

### 1.1 Format module: extension contract

Each format is a separate module that handles its own HTTP protocol and calls the shared core services (authorization, policy, blob store, upstream, metadata). Adding a new format, e.g. NuGet or Helm, only requires writing one more module, with no core changes. Module contract details: [002-architecture §3](../002-architecture/spec.md#3-format-module-contract).

## 2. Repository types and policies
- Hosted, proxy and group per the table in section 1.
- Overwrite policy: allow / deny / read-only.
- Group: lookup in member order, metadata merge.

## 3. Proxy and caching
- Upstream URL and authentication to upstream (basic, bearer).
- Artifact TTL, metadata TTL, negative cache (404) with TTL.
- Circuit breaker on upstream errors, with a health check to close it automatically.
- **Outbound HTTP/HTTPS proxy** (global config): host, port, authentication (basic), non-proxy hosts list. Shared by **proxy repos** and the **CVE/malicious data sync job** (6.1).
- Timeout, retry, dedicated truststore (including the corporate proxy CA if the proxy does TLS inspection).
- Upstream path filter: allow/block by path.

## 4. Storage
- **Blob store:** Local filesystem and S3 (including S3-compatible stores such as MinIO).
- **Content-addressed:** a blob is identified by `(blob store, sha256)`. The `asset(repo, path) → blob` table lives in Postgres.
  - As a result, Docker layers (and any assets with identical content) are automatically shared across repos on the same blob store.
- **Moving a repo to another blob store:**
  - Runs as a background task: copy the blobs the target blob store does not yet have, then point assets to the target blob store.
  - Shared blobs are **copied**, not moved.
  - The repo stays usable during the move: new content goes to the target store at once.
- **Garbage collection / compact:** periodic task deletes blobs no longer referenced by any asset, after a grace period.
- **Database:** PostgreSQL.

## 5. Authentication and authorization
- **RBAC:** user, role (nested), privilege.
- **Privilege:** `repo` (actions browse/read/add/edit/delete on a repo name/pattern + format, with an optional content scope), `repo-admin`, `system`, `wildcard`.
- **Content scope:** path patterns on request paths (`*` within a segment, `**` across segments), e.g. `/com/team-a/**`, `/@team-a/**` ([024](../024-content-scopes/spec.md)):
  - written on a `repo` privilege;
  - or kept in a named shared scope that several privileges reference, so that editing it changes all of them ([037](../037-shared-scopes/spec.md)).
- **Authentication sources:** Local, LDAP/AD (group → role mapping), SSO OIDC/OAuth2, SAML 2.0.
- **User token:** CLIs (docker, mvn, pip, npm, go) cannot log in via SSO, so the user token is the bridge:
  - Used as the password in Basic auth.
  - Used in the Docker token auth flow (`/auth/token`).
  - Has an expiry, is revocable, can be scope-limited.
- **Anonymous:** per repository: a repository with anonymous access on can be browsed and read without credentials.
- **TLS:** terminate directly, or run behind a reverse proxy (trust `X-Forwarded-*` from a list of trusted proxies).

## 6. Supply chain security

### 6.1 Threat intel sources: extensible adapters
| Source | Content | Ecosystem |
|---|---|---|
| **OSV.dev** (default) | CVE/GHSA and per-ecosystem advisories; malicious packages (ID `MAL-*`, from OpenSSF malicious-packages) | Maven, npm, PyPI, Go; Alpine, Debian, Ubuntu, AlmaLinux, Rocky Linux, Red Hat for apk, apt and yum ([044](../044-os-intel/spec.md), [046](../046-ubuntu-rhel-intel/spec.md)) |
| Internal feed / other sources | OSV-format zip file (same load path as OSV) | The same ecosystems |
| **Docker image** ([030](../030-image-scan/spec.md), [031](../031-trivy-scanner/spec.md)) | The Trivy CLI run offline on each stored image (OS and language packages), with its vulnerability databases downloaded by a periodic gateway job (no file import) | Docker |

- **Fully offline checks:** when handling a request, the gateway only queries the internal DB, never calls external sources.
- **Loading data into Postgres** in one of two modes, configured per source:
  - **Online:** periodic sync job (configurable schedule) downloads the bulk export (OSV: `all.zip` per ecosystem), connecting directly or via the outbound HTTP proxy (section 3).
  - **Air-gapped:** admin downloads the file on an Internet-connected machine, then imports it via UI/API. The file format is identical to the source's published file (OSV `all.zip`); no dedicated packaging tool needed.
- **No waiting for data:** a repository serves as soon as it is created; each check uses the intel loaded at that moment, so before the first load nothing is matched.
- Each sync is recorded: timestamp, status, number of records added/updated/removed. If a sync fails or data is older than a configured threshold (default 24h), raise an alert on the dashboard and in metrics.
- A sync with new data triggers re-evaluation (6.6).
- Docker **cannot** be looked up by coordinates like the other formats, so each stored image is scanned in the background and its pulls are checked against the scan's findings (030, 031).

### 6.2 Whitelist
- Configured per repo (mainly proxy repos). When enabled, **default deny**: only what is in the whitelist is allowed.
- Whitelist entry forms: package (all versions), or package + version range. Supports namespace wildcards, e.g. `org.springframework.*`.

### 6.3 Policy rule
- Conditions: has `MAL-*`; CVE severity ≥ threshold (or CVSS ≥ x); fix available or not.
- Actions: `block`, `warn` (allow but record).
- Rules assigned per repo, or global default.
- **Exception:** for a specific component, with expiry, approver and audit.

### 6.4 Evaluation order
1. **Malicious** → always blocked. Whitelist **cannot** override; only an exception allows it through.
2. Whitelist (if enabled on the repo) → block if not listed.
3. CVE rules → block or warn, unless an exception applies.

### 6.5 Enforcement
- **Metadata level:** remove blocked versions from the index (npm packument, PyPI simple, `maven-metadata.xml`, Go `@v/list`), so the resolver picks a valid version on its own.
- **Payload level:** return 403 with a reason (rule, CVE/MAL ID) when the client downloads a payload file (jar, tgz, wheel/sdist, Go `.zip`). Descriptors (`.pom`, Go `.mod`/`.info`) are still served so dependency tree resolution does not break.

### 6.6 Re-evaluation over time
- Periodic task re-evaluates cached or hosted components when new advisories arrive.
- Components newly flagged malicious are quarantined (download blocked), and an alert is raised.

### 6.7 Dashboard
- **Repository risk overview:** per repo: number of components with CVEs by severity, number of malicious, top risky components.
- **Malware exposure report:** malicious packages that were ever pulled: who downloaded, when, from which repo (requires download log).

## 7. Lifecycle and cleanup
- Cleanup policy by last download / publish date / regex.
- Blob GC task.

## 8. Search and browse
- Browse UI; search by name/version/checksum.

## 9. API and audit
- Full REST API (OpenAPI).
- Audit log for configuration changes, security changes and block decisions.
- Notifications ([038](../038-notifications/spec.md)): signed webhooks and e-mail for audit events, malicious alerts and failed tasks, with retries and a delivery log.

## 10. Operations
- Prometheus metrics, health endpoint.
- Runs as a Docker image or Helm chart.
