# 005: Implementation plan

Status: Approved · Updated: 2026-12-02

## Context

Scope ([001](../001-product-scope/spec.md)), architecture ([002](../002-architecture/spec.md)) and the first UI pass ([004](../004-ui-ux-design/spec.md)) are done. This spec turns the roadmap in 002 §14 into ordered milestones, keeping its phase order. Each milestone gets its own spec (`NNN-mX-slug`) when it starts; this file only tracks order, scope and exit criteria.

## Goals / Non-goals

Goals:
- Small vertical milestones, each ending in a runnable binary verified with real clients.
- Format modules built before the supply-chain phase must not need rework when policy arrives.

Non-goals: dates and estimates; CI pipeline (later spec); HA or multi-node (002 §0).

## Design

### Working rules

- **One milestone = one spec.** Start a milestone only when the previous one passes its exit criteria.
- **Policy seam from day one:** format modules call `Policy.Check` on payloads and `Policy.Filter` on metadata from their first version (002 §3). Until M12–M14, the evaluator is an allow-all implementation, and the intel readiness gate is a no-op. The supply-chain phase replaces the implementations, not the call sites.
- **Tests:** unit tests next to the code; integration tests use the dev services (Postgres, S3) through the `RSG_TEST_*` env vars from [003](../003-dev-environment/spec.md). A missing dev service fails the test, it does not skip it.
- **Client verification:** every format milestone is verified with the real client (`mvn`, `npm`, `pip`, `go`, `wslc` for OCI) against a locally running `rsg`. Steps live in the milestone spec.
- **UI:** a milestone that needs a screen not yet in the 004 canvas designs it there first.
- **Scripts:** `scripts/*.sh` + `.cmd` twins (no `make` on the dev machine).
- **Git:** the project becomes a git repository at the start of M1; `scripts/check-leaks.sh` runs before every commit.
- **Go module path:** `rsg`.
- **Code layout:** packages grouped by domain under `internal/` (`platform`, `security`, `storage`, `repository`, `supplychain`, `api`; 002 §2). Inside a package, split code into files by concern (types, validation, store, handlers, routes); a file over ~250 lines is a sign to split.

### Milestones

| # | Milestone | Content | Exit criteria |
|---|---|---|---|
| **Phase 1** | **Foundation** | | |
| M1 | Skeleton | `go.mod`, `cmd/rsg`, config (`rsg.yaml` + env), `data_dir` layout, slog, HTTP server + middleware chain, `/healthz` `/readyz` `/metrics`, pgx pool, embedded goose migrations, graceful shutdown, run/test scripts | Spec [006](../006-m1-skeleton/spec.md) verification passes |
| M2 | Blob stores and jobs | `blob.Store` File + S3 (TempWriter, commit, dedup), `blob` table and write order (002 §6), task scheduler + worker pool (002 §10), `blob-gc` task | Same content written twice → 1 object; GC never deletes a referenced blob (concurrent test); works on file and SeaweedFS |
| M3 | Security core | users, argon2id, sessions, user tokens (`rsg_…`), roles (nested) and privileges (`repo`, `repo-admin`, `system`, `wildcard`), authz checker, `security_generation` caches, secrets encryption, initial admin, audit log | Token/password auth on a protected test route; revoking a token takes effect on the next request |
| M4 | Repositories and API | blob store, repository (hosted/proxy/group), group members, component/asset store, download log, allow-all policy seam; REST `/api/v1` with OpenAPI, error model, CSRF | CRUD through the API; OpenAPI document served; all changes audited |
| M5 | Upstream fetcher | per-repo client (outbound proxy, truststore, upstream auth), TTLs, negative cache, singleflight with tee, circuit breaker, path filter, stale-on-error | Fetch through the internal registry via the configured proxy; concurrent requests → 1 upstream call |
| M6 | Maven | hosted (deploy, overwrite and version policy), proxy, group (metadata merge, checksum regeneration) | `mvn deploy` to hosted, `mvn dependency:resolve` through group from a clean local repo |
| M7 | npm | hosted (publish, packument from DB), proxy (packument rewrite), group, Bearer auth | `npm publish`, `npm install` through group with a clean cache |
| M8 | UI shell | Vite + React + TS + Tailwind v4 + the component kit and tokens of 004, embedded build, sign-in, navigation, Repositories (list, detail, create), My tokens | A new admin creates a proxy repo in the UI and copies a working client snippet |
| **Phase 2** | **Remaining formats** | | |
| M9 | PyPI | hosted (twine, streamed multipart), proxy (simple HTML + JSON rewrite), group | `twine upload`, `pip install` through group |
| M10 | Go | proxy + group, `@v/list` / `@latest` handling, sumdb pass-through | `go mod download` with `GOPROXY` and `GOSUMDB` pointing at `rsg` |
| M11 | Docker | `/v2` API, token auth (`/auth/token`), push sessions, cross-repo mount, proxy with `library/`, group, `docker-gc` | push/pull with `wslc`; proxy pull of an official image |
| **Phase 3** | **Supply chain** | | |
| M12 | Intel | OSV loader (zip import + online sync via outbound proxy), normalization, version matching (maven, semver, PEP 440), Intel sources screen | Air-gapped import of a real `all.zip` per ecosystem |
| M13 | Policy | whitelist (incl. Docker name/tag), rules, exceptions, evaluator replacing allow-all, metadata filtering + payload 403 for all formats, Component detail screen | Every case of the 004 F1 flow reproduced with mvn, npm, pip and go; Docker whitelist enforced |
| M14 | Findings and dashboards | `intel-reevaluate`, findings, quarantine, alerts, risk overview, malware exposure, Overview screen | A newly loaded MAL advisory blocks a cached version and appears in Malware exposure with its downloads |
| **Phase 4** | **Enterprise** | LDAP, OIDC, SAML, content scopes, cleanup policies, blob store move, Search/Browse, audit UI, remaining 004 screens, Helm chart | One spec per item |
| **Phase 5** | **Docker image scanning** | 001 §6.1 | Own spec |
| **Phase 6** | **Breadth** | Decided 2026-12-03, one spec per row, in this order | |
| 035 | Proxy errors and npm commands | A 502 says why (upstream status, timeout, circuit open) without naming the upstream, or a stale copy is served; npm `unpublish`, `deprecate`, `dist-tag`, `search`, `ping`, `login`/`logout`, `audit` answered from the gateway's intel | Real `npm` client runs each command |
| 036 | Cleanup criteria and Docker cleanup | Pre-release criterion, keep the N newest versions; Docker tags by age, last pull and name, keeping the N newest tags per image and tags matching an exclude pattern; preview before run | Preview equals what a run removes; pulls of kept tags still work |
| 037 | Shared content scopes | A named scope holds path patterns; privileges reference it by name; in-use scopes cannot be deleted; patterns on a privilege still work | Editing a scope changes access at once |
| 038 | Notifications | Webhooks (signed, queued, retried, delivery log, test button) first; e-mail over SMTP next | A webhook receiver gets a signed event; e-mail checked against a fake SMTP server |
| 039 | Raw files | hosted, proxy, group for any file tree | `curl` upload and download |
| 040 | Helm charts | hosted (upload, generated `index.yaml`), proxy (rewritten and filtered index), group (merged index) | `helm repo add`, `helm pull`, `helm template`; `helm push` to a Docker repository (OCI) |
| 041 | Signing keys and Alpine packages | gateway-held signing keys (generated or imported, encrypted, public part downloadable); apk hosted, proxy, group; upstream index signature verified before re-signing | `apk add` in an Alpine container |
| 042 | Debian packages | apt hosted, proxy, group per distribution; signed `Release` | `apt-get install` in a Debian container |
| 043 | RPM packages | yum hosted, proxy, group; signed `repomd.xml` | `dnf install` in an RPM-based container |
| 044 | OS package intel | OSV distribution ecosystems, apk/dpkg/rpm version order, the release a repository serves; rules, exceptions and whitelists work as for other formats | A vulnerable OS package is blocked |

## Tasks

- [x] Milestone breakdown and exit criteria
- [x] Decisions: keep the 002 §14 phase order; module path `rsg`
- [x] M1 ([006](../006-m1-skeleton/spec.md))
- [x] M2 ([007](../007-m2-blob-jobs/spec.md))
- [x] M3: spec [008](../008-m3-security/spec.md)
- [x] M3 build
- [x] M4 ([009](../009-m4-repos-api/spec.md))
- [x] M5 ([010](../010-m5-upstream/spec.md))
- [x] M6 ([011](../011-m6-maven/spec.md))
- [x] M7 ([012](../012-m7-npm/spec.md))
- [x] M8 ([013](../013-m8-ui-shell/spec.md))
- [x] M9 ([014](../014-m9-pypi/spec.md))
- [x] M10 ([015](../015-m10-go/spec.md))
- [x] M11 ([016](../016-m11-docker/spec.md))
- [x] M12 ([017](../017-m12-intel/spec.md))
- [x] M13 ([018](../018-m13-policy/spec.md))
- [x] M14 ([019](../019-m14-findings/spec.md))
- [x] Phase 6: specs 035–044 (table above)

## Decisions to confirm

Choices made without asking while building M6 onward; the user reviews this list once all phases are done. Each line points at the spec that holds the detail.

- M6 Maven ([011](../011-m6-maven/spec.md)): `allow_once` refuses any existing path, SNAPSHOT versions included (034); `maven-metadata.xml` and its checksums are always writable on hosted repositories; the metadata level is inferred from the path alone.
- M7 npm ([012](../012-m7-npm/spec.md)): the full packument is always served (no abbreviated format); unpublish, deprecate, dist-tag commands, search and audit endpoints are not supported (audit → 404, clients carry on); `allow_once` answers a republish with 403 and the registry wording.
- M8 UI ([013](../013-m8-ui-shell/spec.md)): bun as package manager; fonts bundled (no CDN); `/me` reports a fixed list of system areas; repository online/offline is a separate audited endpoint, and the upstream breaker never overrides an admin's offline.
- M9 PyPI ([014](../014-m9-pypi/spec.md)): a root `/simple/` index (034), no legacy JSON API, no PEP 658 metadata files (installers download the distribution); proxied files are verified against the index hash; repeated upload under `allow_once` → 409.
- M10 Go ([015](../015-m10-go/spec.md)): `.info`/`.mod` of blocked versions stay readable (module graph resolution), only `.zip` is blocked; `@latest` falls back to the highest allowed version; checksum databases on an allowlist are fetched directly through the outbound proxy.
- M11 Docker ([016](../016-m11-docker/spec.md)): upload sessions in memory (a restart drops them); registry tokens last 5 minutes and die on restart or any security change; `allow_once` makes tags immutable (same digest may be pushed again); proxied content is verified against its digest; mounts from groups refused.
- M12 Intel ([017](../017-m12-intel/spec.md)): one built-in OSV source, public base URL by default, daily sync at 04:00 with the first run 5 minutes after the first start; repositories serve before their ecosystem has data (048); data older than 24 h shows as stale; CVSS v4-only records use the record's own severity or UNKNOWN; imports up to 2 GiB.
- M13 Policy ([018](../018-m13-policy/spec.md)): no rule seeded (only malicious packages blocked out of the box); whitelist exceptions are not possible (an exception passes malicious flags and rules, never the whitelist); version ranges are comma-separated comparators, Docker uses tag globs; payload blocks and warns are audited, metadata filtering is not; rule and exception scopes are hosted or proxy repositories; the whitelist on/off flag is the repository's own `whitelist_enabled` setting; Docker manifests by digest pass only when the digest itself or a tag that passes leads to it (034), so under a tag-restricted whitelist a pinned digest stops working once no allowed tag points at it.
- M14 Findings ([019](../019-m14-findings/spec.md)): quarantine is not a stored state (a malicious finding blocks on the next download because the evaluator runs on every download); alerts are raised only for new malicious findings, intel and circuit alerts are computed live and cannot be acknowledged; no e-mail or webhook notifications; Overview is the landing page for users with `policy:read`.
- Access ([020](../020-access/spec.md)): `users:edit` and `roles:edit` are admin-equivalent (an editor can grant any role, including to themself); at least one active user always holds `admin`; nobody can disable or delete themself; the built-in `admin` role cannot change; refused changes are not audited; anonymous may be given any role, the screen only advises read-only roles.
- Operations ([021](../021-operations/spec.md)): task schedules are editable (intel sync keeps its own) and jobs can be cancelled, except blob store moves (034); audit has no export; API reference is read-only (no "try it").
- Search and Browse ([022](../022-search-browse/spec.md)): `pg_trgm` is created by migration 00011, so the database user needs the right to create a trusted extension (the database owner has it); queries need 3 characters; members of visible groups are searched and shown as the group; download history in the detail pane needs `policy:read`; the tree is namespace → name → version → file (no per-segment Maven or Go levels); search and browse need a signed-in UI user.
- Cleanup ([023](../023-cleanup/spec.md)): Docker is excluded; components with a malicious finding are never removed; one daily run at 01:30 for all policies; hosted indexes (Maven metadata, npm packument, PyPI project page) are rewritten after removal (034).
- Content scopes ([024](../024-content-scopes/spec.md)): a scope is a list of path patterns on a `repo` privilege (no shared scope object); search, browse, the component screen and image scans are filtered by scope (034); the dashboards are not (they need the global `policy:read`).
- External identity ([025](../025-external-identity-ldap/spec.md), [026](../026-oidc/spec.md)): one account per identity at a provider (LDAP DN, OIDC subject); a name held by a local user, another provider or another identity is refused; mapped roles are managed and replaced at each sign-in and recheck; break-glass keeps at least one active local admin; `users:edit` and `roles:edit` are admin-equivalent (they can grant `admin`).
- LDAP: plain `ldap://` is accepted for any host (StartTLS or `ldaps://` recommended, not enforced); a refused password is not retried against the directory for 30 seconds; the hourly recheck disables users missing from the directory but changes nothing when every user is missing; deleting an external user does not stop re-provisioning at the next sign-in (disable instead).
- OIDC: http issuers only on loopback; discovery on every sign-in; no refresh tokens or logout propagation; an OIDC user's tokens keep working after the issuer removes them until an administrator disables the user (no lookup API to recheck).
- SAML ([027](../027-saml/spec.md)): `russellhaering/gosaml2` with `goxmldsig` for XML signatures; SP-initiated only, IdP metadata pasted (no URL fetch), no encrypted assertions, no signed AuthnRequests, no single logout; pending requests are kept in memory (a restart drops sign-ins in progress). New OIDC and SAML providers default to enabled, so their button shows on the sign-in page once saved.
- Blob store move ([028](../028-blob-store-move/spec.md)): the repository stays writable during a move (001 said read-only): new writes go to the target at once; one move job per repository at a time.
- Packaging ([029](../029-image-helm/spec.md)): one replica with `Recreate`, or several as leader plus standbys ([054](../054-high-availability/spec.md)); the image is built from a host-built static binary (no compile in the image build); no image or chart is published and nothing was installed on a cluster.
- Image scanning ([030](../030-image-scan/spec.md), [031](../031-trivy-scanner/spec.md)):
  - **Approach (user's choice):** the Trivy CLI as a separate binary, run offline only. A daily job downloads its vulnerability and Java databases through the outbound settings. Package repositories keep OSV.
  - **Java database:** synced as well (1.5 GB), because without it Trivy fails the whole scan of any image that holds jars.
  - **No file import:** air-gapped sites cannot load the scanner databases from a file; they point the database repositories at a reachable registry. 001 §6.1's air-gapped path covers OSV only.
  - **Defaults:** the databases come from `mirror.gcr.io/aquasec/trivy-db:2` and `mirror.gcr.io/aquasec/trivy-java-db:1`; the sync runs daily at 03:00 (first run 5 minutes after the first start); a database older than 48 h raises an Overview alert.
  - **Severity and score:** the severity is Trivy's (the vendor's first). The CVSS score comes from that same source, else NVD, else the highest other source, because distribution sources rarely score. A `min_cvss` rule can therefore disagree with the severity, and about 20% of image advisories have no score.
  - **Has a fix:** a fixed version exists. `will_not_fix` and `fix_deferred` count as no fix.
  - **Unsupported:** images where Trivy finds no OS and no packages (`busybox`, `scratch`) are `unsupported`, not clean. End-of-life OSes are scanned and flagged.
  - **Scanner pulls:** the scanner pulls through the gateway's own registry with an internal token that skips the rules and the download log.
  - **Image size:** the container image ships the Trivy binary (about 150 MB more). The data volume needs about 3.5 GB for the databases, twice that during a swap. The chart's memory limit is raised to 4 Gi.
  - **UI (031):**
    - Settings is split into tabs: General (outbound), Sign-in providers, Image scanner.
    - "Found in" shows only the OS part of an OS finding's target (`debian 12.15`), not the image reference.
    - The UI says "Scanner"; only the binary path names it.
  - **Read-only root filesystem:** not checked with `wslc`, which has no read-only option. Trivy's files all go to `/data`, and the container check ran as uid 65532.
  - **Rules:** rules have a scope (packages by default, images, all), so existing rules never block images. Image rules usually want "fix available", because base images carry many unfixed advisories (`debian:12`: 79 advisories, 8 fixable).
  - **Exceptions:** image exceptions match image name and advisory; their versions field is ignored, since multi-arch pulls reach the image by digest.
  - **Pulls that are served:** an image that is not scanned yet is served while its scan runs; first pulls are not held back. Images that are no-data, unsupported or failed are also served.
  - **Dashboards:** image findings count in the dashboards like any other component.
  - **UI gaps:** the S6 tag table shows the tag decision only, while the image-rule decision is in the Image scan section. Index children show no platform.
  - **UI choices:** the "Scanned" badge uses the info tone even with findings, and the severity filter picks one exact severity.
- Dev runs (`scripts/run.sh`) listen on `127.0.0.1:8080` only.
- **Use-case tests (032):**
  - Real clients (`mvn`, `npm`, `pip`/`twine`, `go`, `wslc`) run against the real binary. twine is installed into `.cache/e2e/venv` with the developer's pip configuration rather than emulated.
  - The upstreams are the gateway's own hosted repositories behind a fault proxy (Go: a static module tree), so no test needs the internet except the Maven build plugins.
  - `go` sends no credentials over plain http, so the Go cases read anonymously; Go with a token is only checked over TLS in a real install.
  - `wslc` keeps its login and image store outside the project (the client's own storage); the tests remove their images afterwards.
  - The database outage case stops the shared dev Postgres container, so it runs only with `E2E_PG_CONTAINER` set.
  - The large-artifact case uploads 256 MB by default (`E2E_LARGE_MB` for the 2 GB of the spec table).
- **Fixes from 032:**
  - Proxied content is verified before it is stored (Maven `.sha1`, npm `dist`, PyPI index sha256, Docker digest); a mismatch answers 502 and stores nothing.
  - Upstream bodies idle for 60 s are cut; waiting clients leave a stuck fetch when they disconnect.
  - Deploys of one Maven artifact under `allow_once` are serialized by a lock in the process (releases since 032, SNAPSHOTs too since 034). That holds because one process serves (the only replica, or the leader of several, 054).
  - A request that fails because the database is unreachable answers 503 (retry), not 500.
- **Performance (033):**
  - **A miss is not streamed:** each client of a proxy miss, the first too, waits until the whole upstream body is downloaded and verified, then gets it from the cache. No client ever receives a body that fails its checksum. The cost is time to first byte: the upstream download time plus a little (50 MB at 20 MB/s: upstream 3.4 s, first byte 3.7 s).
    - A client or an ingress with a read timeout shorter than that download sees a timeout on a cold large file. Tested with pip: `--retries 0` fails; pip's default retries succeed, because each retry joins the same download and the upstream is asked once. Ingress proxies in front of the gateway need a read timeout above the longest cold download.
    - The alternative, if this shows in use: stream while downloading and hold back the tail until the checksum passes.
  - Gates are invariants (upstream request counts, digests, growth after a ceiling), not timings. The numbers are a baseline in 033 for run-to-run comparison on one machine.
  - New metrics: `rsg_proxy_cache_requests_total`, `rsg_upstream_bytes_total`, `rsg_policy_decisions_total`. 002 §12 no longer promises requests by repository/format (the route label is bounded) or a job queue length.
- **Checksum behaviour (032):** a proxied file whose checksum does not match is answered 502 and never stored, with no override. An upstream that publishes a wrong `.sha1` makes that file undownloadable through the gateway until it is fixed upstream. The npm check uses the packument's `dist`; a version without `dist` digests is not checked.
- **Content check (052):** optional on a hosted rebuild, off by default. The repository's own files are checked one by one (`Exists`, a configurable number at a time), outside the index lock, so uploads are not held up; listing whole blob stores was rejected (they are shared, so a small repository on a big store would pay for all of it). Lost content is reported and its entries dropped; its asset rows are kept.
- **Conditional revalidation (051):** a stale proxy copy is checked with `If-None-Match` / `If-Modified-Since`, so an unchanged file is not downloaded again; invalidation therefore also covers artifacts that have a validator. Served assets carry `Last-Modified` = `last_verified`, which moves with every overwrite.
- **Rebuild metadata and invalidate cache (050):**
  - Invalidate covers metadata, not-found answers, every file of a raw proxy, and artifacts with an upstream validator (051); an artifact without one keeps its TTL (it does not change by version or digest, and checking it means downloading it again); a group invalidates every proxy behind it, including proxies other groups share.
  - Hosted rebuild merges with the stored index: client-only data (npm dist-tags, PyPI requires-python, Maven metadata fields) is kept. Raw, Docker and Go have no index.
  - A proxy rebuild only drops the indexes derived in memory from the stored copies: proxies store nothing else derived, so it changes nothing visible unless those went wrong.
- **Signing dates (049):** OpenPGP keys, signatures and apt Release dates are made 5 minutes in the past, so clients whose clocks run up to that far behind accept them.
- **Anonymous access per repository (049):** a flag on each repository, off by default; the global setting and the built-in `anonymous` role are gone, so a gateway that had anonymous on must switch it on per repository.
- **Serve without waiting for intel (048):** no repository waits for intel; before an ecosystem's first load its packages are served unchecked and the Overview says so.
- **Intel ecosystem switches (047):**
  - The switch is per ecosystem (the screen's rows), not per source: there is one source.
  - Off freezes it: not synced, imported or re-evaluated; findings stay and download rules keep matching the loaded data.
  - "Delete data" works only while off and removes advisories, load history, and the findings and alerts of the repositories it covers; then nothing of it matches.
  - Re-evaluation now covers apk, apt and yum repositories (044 skipped them).
- **Ubuntu and Red Hat intel (046):**
  - Scheduled syncs download a distribution's file only when a repository names it; naming one queues its first load. Ubuntu takes about 2 minutes and about 2 GB of database once reloaded; its packages are served unchecked until then.
  - Ubuntu: CVE records only (`USN`, `LSN` notices repeat them; 2% of original notices' fixes have no CVE twin). Red Hat: `RHSA` only. Red Hat channels of one release are merged; where they disagree a version any channel lists as affected is affected.
  - RHEL module streams are skipped, so RHEL 8 AppStream module packages have no advisories. RHSA without CVSS (mostly RHEL 3 to 7) are UNKNOWN severity.
  - A release must be written as OSV names it (`24.04:LTS`, `enterprise_linux:9`, `enterprise_linux:10.2`); `24.04` is refused.
  - The loader streams into the database (peak heap 123 MB for Ubuntu); 044's whole-release memory cache is gone.
- **OS package intel (044):**
  - Only security advisories load (ids `ALPINE-`, `DEBIAN-`, `ALSA-`, `RLSA-`, `RXSA-`). Without a CVSS score, severity comes from the Debian urgency or the errata summary (`Important:` = HIGH).
  - A repository names its distribution and release (`intel`); without it no advisories apply. Proxies wait for data only when they name one, and the Overview warns about a distribution never loaded only then.
  - apk and apt components are keyed by source package, so one advisory covers every binary built from it. Components stored before 044 keep namespace = architecture until fetched or uploaded again. yum keeps namespace = arch.
  - Ranges fixed in a module stream build are skipped. Debian binary rebuilds (`+bN`) are matched by their own version.
  - Indexes list blocked packages; only the download is refused (403), in every repository type (045, the user's choice). npm, PyPI, Maven, Go and Helm keep hiding blocked versions (user confirmed). A client that resolves to a blocked build fails and must pin an allowed version.
  - Hosted yum index entries written before 044 are not seen by the policy until uploaded again (nothing was released before 044).
  - Cleanup "keep N" counts by upload time for these formats too, not by version order.
  - e2e covers blocking with the real `apk` client only; apt and yum blocking, with hosted and proxy members, is covered by unit tests.
- **RPM packages (043):**
  - Upstreams differ: Rocky Linux, AlmaLinux and CentOS Stream sign `repomd.xml`; Fedora and EPEL sign only their packages. A yum proxy is configured for one or the other (`upstream_check`, default `repodata`).
  - In `packages` mode `repomd.xml` and `primary` are not signed: their integrity rests on TLS to the upstream. Each package's signature, payload digest and name are checked, but an old, validly signed package can still be listed in place of a newer one (replay).
  - The gateway signs only `repomd.xml`, never packages. Proxied packages keep their upstream signatures (`gpgcheck=1` with the publisher's key still works). Hosted packages are served as uploaded.
  - Groups merge `primary` only. `filelists` and `other` of a public proxy are large, and `dnf` installs without them. A file dependency outside `/etc` and `bin/` directories cannot be resolved through a group.
  - A group with a public proxy member reads that member's whole `primary` into memory when it renders (EPEL 9: 26 829 packages; at most 512 MiB uncompressed). Each proxy keeps its latest `location` map in memory.
  - Generated `primary` lists every `libc.so.6` requirement, where `createrepo` keeps only the highest; `dnf` resolves both the same way.
  - A proxied package republished under the same file name is fetched again when `primary` lists a new SHA-256; with a SHA-512-only `primary` the cached copy stays until cleanup.
  - Verified with the real `dnf install` in AlmaLinux 9, from a mounted copy as for apk and apt. The e2e origin signs its `repomd.xml`, so only `repodata` mode runs there. `packages` mode is covered by unit tests and checked once against real Rocky Linux and EPEL packages.
- **Debian packages (042):**
  - The OpenPGP library (`github.com/ProtonMail/go-crypto`) and an xz decoder (`github.com/ulikunitz/xz`) are new dependencies: the standard library and `x/crypto` have neither. zstd comes from the compression library already in use.
  - A proxy re-signs the upstream's `Release` text unchanged, so clients get every file the upstream offers (compressed indexes, translations, `by-hash`). Hosted and group repositories generate only `Packages` and `Packages.gz`.
  - Upstream `InRelease` files carry several signatures; one verifying with a configured key is enough. Files must be one clearsigned block with nothing around it. Upstreams without `InRelease` are not supported.
  - Proxied index files are stored by their `Release` hash, and fetched by hash when the upstream offers it, so a client never sees a `Release` and an index from different upstream updates. Packages are served only when a verified `Packages` lists them, with that hash checked.
  - A group with a public proxy member downloads and parses that member's `Packages` for every component and configured architecture on the first `apt update` (Debian `main` amd64: 12 MB compressed, 63 000 packages). Groups list only the configured architectures (default amd64).
  - Hosted repositories serve one suite with component `main`, and a `.deb` is uploaded with one `PUT`. Source packages are not supported.
  - Verified with the real `apt-get install` in a Debian 12 container, from files copied into a mounted directory as for apk (no HTTP from apt to the gateway, no `by-hash` by the client). The parser was checked once against the real Debian 12 `InRelease`, the image's keyring and the 12 MB `Packages.gz`: signatures verify, the text round-trips byte for byte, and the rendered `Packages` matches the `Release` hash.
  - apt indexes are not filtered by content scope (apk indexes are): a scoped user sees every package listed, and downloads are still checked.
  - Removing an upstream key takes effect on the next request (apk and apt). Old stored index files are pruned when a new `Release` verifies; the latest parsed version of each index a proxy served stays in memory.
- **Signing keys and Alpine packages (041):**
  - The gateway re-signs every apk index with the repository's key, so clients trust one gateway key, not the upstream's. A proxy serves nothing from an upstream index that does not verify with its configured upstream keys, and drops the stored copy.
  - Proxied packages are checked against the verified index (`C:`, the control part's SHA-1, as the client checks it). The data part is not checked by the gateway; the client checks it against `.PKGINFO`'s `datahash`.
  - `noarch` hosted packages are listed in every architecture's index with that architecture, as Alpine's own index tool does; their content-scope path is `/<arch>/<file>`.
  - Cleanup works; `release_type` is refused.
  - Verified with the real `apk add` in an Alpine 3.20 container, and against a real Alpine index and package from the public mirror once (not part of the suite).
  - Test listeners bind loopback only, which containers cannot reach. The e2e therefore copies the files the client would fetch (key, index, the packages it lists, at the same paths) from the gateway into a directory mounted into the container. The client's own HTTP fetching from the gateway is not exercised.
  - Only RSA keys; key rotation means changing the repository's key and handing clients the new public key.
- **Helm charts (040):**
  - Upload is one `PUT` of the packaged chart, not `helm push`: stock Helm pushes only to OCI registries. `helm push` to a Docker repository (OCI) works and is tested.
  - Verified with `helm pull` and `helm template`, not `helm install`, which needs a cluster.
  - Indexes are served as JSON (valid YAML). Unquoted versions such as `appVersion: 1.10` keep their text. YAML aliases in an index or `Chart.yaml` are refused.
  - Chart names are the policy key; versions order as SemVer. There is no intel for charts, so only the whitelist, exceptions and rules without advisories apply.
  - Proxy indexes are filtered and rendered on every request (the parsed upstream index is cached). A very large public index costs CPU per `helm repo update`.
  - Reading the index needs `/index.yaml` in a content scope.
- **Raw files (039):**
  - A raw file's component has version `-`: the browse tree needs a version level, and raw files have no versions.
  - No policy for raw: no rules, exceptions or whitelist, and no checksum check on proxies. Proxied raw files are cached with the content TTL, so a file that changes upstream under the same path is served stale until the TTL ends.
  - No directory listings over the repository URL; the browse screen lists files.
  - Served files and generated indexes of every format carry `nosniff` and `Content-Security-Policy: sandbox`, because repositories share the UI's origin. Opening an uploaded HTML file in a browser shows it without running its script.
- **Notifications (038):**
  - Channels live in a Settings tab under `settings:read`/`settings:edit`, not a separate page. A channel subscribed to `*` sends the whole audit stream (actor, client IP, details) to its URL, so anyone with `settings:edit` can export audit data without `audit:read`.
  - `policy.*` events notify once per action, repository and component every 10 minutes; client retries do not flood receivers. Other events are not throttled: a password-guessing run sends one `auth.login.failed` notification per attempt to a channel subscribed to it.
  - Webhooks go through the outbound proxy, never follow redirects and never report the receiver's response body.
  - E-mail reaches the mail server directly (no proxy) and trusts the system CAs only; authentication without TLS is allowed only to the local machine. E-mail was verified only against a fake SMTP server in a unit test.
  - Retries over about 7 hours (6 attempts); deliveries are kept 30 days. Disabling a channel fails its pending deliveries.
- **Shared content scopes (037):**
  - Scopes stay path patterns, with no expression language: stored paths are request paths in every format.
  - A privilege's effective patterns are its own plus its scopes'.
  - A scope in use cannot be deleted; one that disappears anyway matches nothing.
- **Cleanup criteria and Docker cleanup (036):**
  - "Newest" for `retain` is by stored date, not version order.
  - Pre-releases are recognized by pattern per format (SNAPSHOT, semver pre-release, PEP 440 pre/dev).
  - Docker cleanup removes tags. The image a removed tag pointed to goes only if no remaining tag reaches it. Untagged manifests that cleanup did not touch stay, so pinned digests keep working.
  - A Docker tag's age is its first push; a moving tag such as `latest` should be kept with `keep_regex`.
  - A Docker tag's last download includes pulls of its image by digest.
  - `docker-gc` now also sweeps unreferenced layers in proxy repositories.
- **Proxy errors and npm commands (035):**
  - A 502 names each failing proxy and why, never the upstream host.
  - npm unpublish needs `delete` and is allowed under `allow_once`, as a delete in the UI is; versions the policy blocks are neither listed nor unpublished.
  - `npm search` covers what the gateway holds, not the upstream; `npm audit` is answered from the gateway's intel.
  - `npm login` works with `--auth-type=legacy` and creates a user token; SSO users create tokens in the UI.
- **Decision review (034):**
  - Under a tag-restricted Docker whitelist, a digest passes only while an allowed tag leads to it, so a pinned digest stops working once its tag moves on.
  - Content scopes filter search, browse, the component screen and image scans; the policy "why" check and the dashboards stay unscoped.
  - `allow_once` refuses SNAPSHOT path redeploys (unique snapshots still deploy).
  - The PyPI root index is not policy-filtered.
  - Edited task schedules survive restarts; intel sync schedules stay on their source; blob store moves cannot be cancelled; a cancelled scan waits for the next start or scanner update.
  - Cleanup rewrites hosted indexes, keeping what is still stored; a failed rewrite is repaired by the next run.
- **Download history retention (053):** default 6 months besides the current one; whole months are dropped, so browse download counts and the malware exposure report reach back that far. `asset.last_downloaded` (cleanup) is unaffected; `audit_log` is never pruned.
- **High availability (054):** active-standby, not active-active: one leader (lease in Postgres, self-fencing), standbys forward to it. Unplanned failover about 20–30 s, planned about 2 s after the drain. Postgres HA is assumed, not provided. On failover, in-flight Docker uploads, registry tokens and SAML sign-ins in progress are lost (clients retry or re-authenticate); jobs started by hand must be started again.
- **New dependency:** `golang.org/x/mod` (module zips), used only by the test harness.
- **Test scope cut or scaled (032, 033):**
  - 032, not tested here: a download during a cleanup run, docker-gc, a scan requeued after a restart (needs a scanner), the UI client snippets, the circuit state on the overview, the alert raised by a new advisory. Unit tests cover docker-gc (016), `ResumeScans` (031) and the breaker (010).
  - 032, scaled: the large artifact is 256 MB (`E2E_LARGE_MB` for 2 GB); the 1 GB image layer is in 033 P7.
  - 033: P3's first-byte gate became a total-time gate (no streaming); P4's throughput gate is a third of ideal, not half; P5 has the npm packument only, not maven-metadata; P10 runs 2 minutes by default (`-perf.soak=10m` for the spec's 10) and gates handles net of new OS threads instead of database connections.

## Verification

Each milestone spec carries its own verification. This plan is up to date when every row above is either Done (its spec says so) or not started.

## Handoff

- Phases 1–6 are done (table above).
  - Phase 4: specs [020](../020-access/spec.md)–[029](../029-image-helm/spec.md) (access, operations screens, search and browse, cleanup, content scopes, LDAP, OIDC, SAML, blob store move, image and Helm chart).
  - Phase 5: specs [030](../030-image-scan/spec.md) (image scanning, rules and UI) and [031](../031-trivy-scanner/spec.md) (the Trivy CLI as the scanner).
- Open: the user reviews the Decisions above.
- UI screens still to design in 004 before their specs: auth providers (S14), blob store move (S16).
