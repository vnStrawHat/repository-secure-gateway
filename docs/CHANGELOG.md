# Changelog

One section per release, newest first. Versions follow [Semantic Versioning](https://semver.org/); what a release holds and how it is built: [072](specs/072-release/spec.md).

## 0.1.1 - 2026-12-10

### Added

- start a settings tab with its line, without the title (web)
- drop the tab heads of access, exceptions and tasks (web)
- ship the licences with the image and the release (release)

## 0.1.0 - 2026-12-10

The first release: a repository manager that checks what it serves. Clients fetch and publish packages through it; before a file leaves, the gateway decides from advisories it holds whether that version may be served.

### Repositories

- Formats: Maven, npm, PyPI, Go (proxy and group), Docker (registry API v2, OCI), Helm, Debian (apt), RPM (yum), Alpine (apk) and raw files.
- Types: hosted, proxy and group; a group answers from its members in order and merges their metadata.
- Proxies: upstream authentication (basic, bearer), TTLs for artifacts, metadata and missing paths, conditional revalidation, a circuit breaker with a health check, path filters, and one outbound HTTP proxy with its own trust store.
- apt, yum and apk repositories are signed with a key of the gateway; their proxies verify the upstream's signature first.
- Storage is content-addressed on a local directory or S3: equal files are stored once in a blob store. A repository moves to another blob store while it stays in use; unreferenced blobs are collected.
- Cleanup policies by last download, publish date, name pattern, pre-release and number of versions kept, with a preview; Docker tags have their own criteria.
- Rebuild of a repository's metadata with an optional check of stored content; cache invalidation.

### Supply chain security

- Advisories and malicious-package records from OSV, per ecosystem, loaded online on a schedule or imported from the published zip in an air-gapped network. Requests are checked against the gateway's own database only.
- A decision per version, in a fixed order: a malicious package is always blocked; a repository's whitelist, when on, denies what it does not list; policy rules block or warn by severity, CVSS and whether a fix exists. Exceptions have a reason, an approver and an expiry.
- Enforcement in metadata (a blocked version is not listed, so a resolver picks another) and on the file (403 with the reason).
- Docker images are scanned in the background by the bundled scanner, and a pull is checked against the scan.
- Stored components are evaluated again when advisories change; a newly malicious one is quarantined and raises an alert.
- A risk overview per repository and a report of malicious packages that were downloaded, by whom and when.

### Access

- Users, nested roles and privileges per repository, format and action, with content scopes on paths; shared scopes.
- Sign-in with local accounts, LDAP or Active Directory with group mapping, OpenID Connect and SAML 2.0.
- User tokens for command-line clients, with an expiry and an optional scope; anonymous read per repository.

### Web UI and API

- Overview, search, a browse tree with a component's versions, files, decisions and advisories, repositories, policy rules, exceptions, intel sources, access, settings, tasks, the audit log, blob stores and cleanup policies.
- A REST API for everything the UI does, described in OpenAPI.
- An audit log of configuration changes, security changes and block decisions; notifications by signed webhook and e-mail.

### Operations

- One static binary with the UI embedded; a container image that runs as a non-root user; a Helm chart.
- PostgreSQL is the only required service. Migrations are applied at start.
- Several replicas as one leader and standbys that forward to it and take over.
- Prometheus metrics, `/healthz` and `/readyz`, JSON logs. `rsg -version` and the first log line name the release.

### Known limits

- The container image is linux/amd64 only.
- Go has no hosted repositories; raw repositories have no policy.
- The chart was linted and rendered, not installed on a cluster.
- The schema only moves forward: the way back from an upgrade is the database backup taken before it.
