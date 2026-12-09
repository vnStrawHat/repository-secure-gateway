# 031: Image scanning with the Trivy CLI

Status: Done · Updated: 2026-12-03

## Context

[030](../030-image-scan/spec.md) scans images with its own OS package inventory matched against OSV Debian and Alpine data. The user chose the Trivy vulnerability database for images instead. Compared with OSV, it adds:
- many more distributions;
- distribution severities and statuses (`fixed`, `affected`, `will_not_fix`, `fix_deferred`);
- language packages inside images.

The user's decisions:
- **How Trivy runs:** as a separate CLI, not embedded as a library (the 030 spike measured the cost of embedding).
- **Database download:** by a periodic gateway job. Trivy itself never goes online: scans run offline only.
- **Package repositories:** maven, npm, PyPI and Go keep OSV only (it carries the malicious-package data).

Measured on the dev gateway before writing this spec (Trivy v0.77.0, built from source):
- **Database:** downloaded through the internal registry mirror at `aquasecurity/trivy-db:2`; 1.8 GB unpacked.
- **`debian:12`:** scanned offline, pulled from the gateway's own registry by digest, in about 1 s. It found 254 vulnerabilities, one per binary package and advisory: 11 `fixed`, 51 `fix_deferred`, 14 `will_not_fix`, the rest `affected`.
- **Really offline:** scans with every proxy variable pointing at a closed port still pass.
- **Java database:** a jar image fails the whole scan without it ("'--skip-java-db-update' cannot be specified on the first run"). The Java database (`aquasecurity/trivy-java-db:1`, 1.5 GB) is therefore synced too. With it, `tomcat:10-jre21` reports Ubuntu packages, jars and a Go binary.
- **Other images:**
  - `node:22-alpine` reports Alpine packages plus 198 npm packages.
  - `debian:9` is flagged `EOSL` (end of life).
  - `busybox` reports no OS and no packages.
- **Parallel scans:** four at once on one cache directory pass.

## Goals / Non-goals

Goals:
- **Scanner:** the scan job runs `trivy image` against the gateway's own registry (pull-only internal token) with `--offline-scan --skip-db-update`. The scan records, enforcement, findings, rule scope, exceptions, API and UI of 030 stay.
- **Database job:** `scanner-db-sync` downloads the Trivy database and Java database (OCI artifacts) through the outbound settings on a schedule and swaps them in atomically. A new database queues a rescan of every stored image.
- **Settings:** the database repositories are set under Settings → Image scanner, with status (Trivy version, database ages, last sync).
- **Removed:** the own inventory reader, the Debian and Alpine intel ecosystems, the dpkg and apk comparers and the urgency filter.

Non-goals:
- importing the database as a file (air-gapped import);
- secret and misconfiguration scanning;
- Trivy server mode;
- scanning package repositories with Trivy.

## Design

### Binary and files

- **Bootstrap config:** `scanner.trivy` (env `RSG_TRIVY`) is the path of the binary, default `trivy` from `PATH`. When it is missing, scans fail with that reason, and the settings status says so.
- **Image:** the container image ships `/usr/local/bin/trivy`, a static linux build at the version pinned in `scripts/image.sh`.
- **Files** (all under `data_dir`, 002 §12.1):
  - `data_dir/scanner/` is Trivy's cache directory: `db/` holds the database, `fanal/` the per-layer analysis cache, so a rescan does not read layers again.
  - Trivy runs in `data_dir/scanner/work` with a fresh environment, since it parses untrusted layers. Nothing is inherited (no database DSN, secret key or proxy variables). It gets only:
    - `HOME` and `XDG_CACHE_HOME` under `data_dir/scanner/home`;
    - `TMPDIR`, `TMP` and `TEMP` set to `data_dir/tmp`;
    - `SYSTEMROOT` on Windows;
    - `TRIVY_REGISTRY_TOKEN` (the token never appears on the command line).
  - Scans hold a read lock and a database swap holds the write lock.

### Database job (`internal/supplychain/scanner`)

- **Setting `scanner`:** `{db_repository, java_db_repository}`, defaults `mirror.gcr.io/aquasec/trivy-db:2` and `mirror.gcr.io/aquasec/trivy-java-db:1`, in the form `<registry>/<repository>:<tag>`.
- **Job `scanner-db-sync`:** task `scanner-db-sync`, daily at 03:00, first run 5 minutes after the first start; Run now in Tasks. Steps:
  1. Fetch the manifest through the outbound settings: proxy, credentials, CA, and a registry Bearer challenge with an anonymous token.
  2. If its digest equals the last good one, stop.
  3. Download the single layer, verify its digest, and extract only `trivy.db` / `trivy-java.db` and `metadata.json` (each capped at 8 GB) into `scanner/<db|java-db>.new`.
  4. Check that `metadata.json` holds the schema version the tag names (2 and 1).
  5. Swap the directories under the write lock (`db` → `db.old` → removed). On any failure the old database stays.
- **Outcome:** each run is recorded in the setting's status (`last_sync`: at, status, error, digest). A new database queues `docker-rescan-all`, which queues one scan job per stored image manifest.
- **Overview alert:** "Image scanner database missing" or "older than 48 h" (kind `scanner`, linking to the settings tab).

### Scan job (030 job, new engine)

1. **Not images:** a manifest that is not an image, or whose config is not an image config, is `unsupported` (as in 030).
2. **Without a database:** if either database is missing, the scan is stored as `no-data` ("scanner database not downloaded yet"). The first database download rescans everything.
3. **Running Trivy:**
   - Command: `trivy image --cache-dir <scanner> --skip-db-update --skip-java-db-update --offline-scan --scanners vuln --list-all-pkgs --format json --quiet --timeout 30m [--insecure] <host>/<repository>/<image>@sha256:<hex>`, with the token in `TRIVY_REGISTRY_TOKEN`.
   - Address: `<host>` is the listen address, on `127.0.0.1` when it listens on every interface. `--insecure` when the gateway serves TLS itself or the address is not loopback (plain http).
   - Token: a registry token signed by the gateway, valid 35 minutes, with pull access to that one image and the claim `scan: true`. The token endpoint never sets that claim. Pulls under such a token skip the policy checks and download recording.
4. **Stored result:** `image_scan.result` = `{os, eosl, packages, findings: [{id, package, version, fixed, status, severity, cvss, title, target}]}`.
   - `packages` is the count of listed packages.
   - `cvss` is the v3 score of the source Trivy took the severity from (`SeveritySource`), else NVD's, else the highest other source's. Distribution sources often have no score: with the severity source only, 20% of the advisories on dev had one, so a `min_cvss` image rule would rarely match. With the fallbacks, 80% have one.
   - `target` is the OS or the language file.
   - Trivy's non-zero exit or unparseable output → `failed` with stderr's last line.
   - No OS detected and no packages (`busybox`, `scratch` images) → `unsupported` ("no OS or packages detected"), never a clean scan.
   - An end-of-life OS stays `scanned`, with `eosl: true` shown as a warning ("its vendor no longer publishes fixes").
5. **Startup:** pending scans without a queued or running job are queued again. Rescan-all skips digests that already have one.

### Matching for rules and findings

- Each Trivy finding maps to an advisory match: kind `vulnerability`, Trivy severity, CVSS, has-fix = a fixed version exists (so `will_not_fix` and `fix_deferred` count as no fix), package `name version`. Findings are deduplicated per advisory per image, keeping the first package with a fix, else the first.
- Rule scope, exceptions, the 403 reasons, findings per tag and the report API are unchanged from 030. The image's state is no longer derived from intel, and `no-data` is now a stored status.

### Settings API

| Route | Permission | Detail |
|---|---|---|
| `GET /api/v1/settings/scanner` | settings:read | `{db_repository, java_db_repository, trivy: {path, version, error}, db, java_db, last_sync: {at, status, error, digests}}`; `db` and `java_db` are the metadata (`Version`, `UpdatedAt`, `NextUpdate`, `DownloadedAt`) or null |
| `PUT /api/v1/settings/scanner` | settings:edit | `{db_repository, java_db_repository}`; validated as registry references; audited (`settings.scanner.update`) |

UI: Settings gets an "Image scanner" tab: the two repository fields, the status, and a link to Run now in Tasks. The image report shows `eosl` as a warning and the finding's vendor status and target. The 030 UI changes wording only: no-data reads "Scanner database not downloaded yet".

### Removed from 030

These are removed. A migration deletes the Debian and Alpine intel rows and snapshots, and every `image_scan` row (030 format), so pulls and re-evaluation queue new scans:
- `imagescan/layers.go` and `inventory.go`;
- Debian and Alpine in `allEcosystems`, `OSKey`, `HasRelease`, `Distribution`, the urgency filter and the overview wording for distributions;
- `version/dpkg.go` and `version/apk.go`.

## Tasks

- [x] Spec
- [x] settings, database sync job, rescan-all + tests (fake OCI registry)
- [x] scan job with Trivy (fake binary in tests), internal token, removal of the 030 inventory and distributions (migration 00016)
- [x] image: Trivy binary (multi-stage copy from the Trivy image); Helm notes (PVC, memory limit 4 Gi); config docs
- [x] container check (no read-only root option in `wslc`; see Handoff)
- [x] dev check; 001/002/004/005/030 updates
- [x] UI: Image scanner settings tab, scan report wording (eosl, fixed version, vendor status, target)

## Verification

1. `scripts/test.sh -count=1` passes:
   - **Database sync:** downloads from a fake registry with a Bearer challenge, skips an unchanged digest, rejects a digest mismatch while keeping the old database, and queues rescans after a new database.
   - **Scan job:** the fake `trivy` is the test binary re-executing itself as a helper process. It checks its arguments and environment and prints a fixture. The result is stored and the rules block a pull. A missing binary means `failed`, a missing database `no-data`, and no OS with no packages `unsupported`.
   - **Scanner pulls:** a pull with the internal token is not blocked, and a user token cannot carry the scanner claim.
2. On the dev gateway:
   - the database syncs from the mirror;
   - `debian:12`, `alpine:3.20` and `python:3.12-slim` are scanned, with findings in the UI;
   - an images-scope rule blocks a digest pull;
   - the container image runs a scan.

## Handoff

- Done. UI: Settings is tabbed (General, Sign-in providers, Image scanner at `/settings?tab=scanner`); the overview `scanner` alert links there; the report shows `eosl`, "Found in", "Fixed in" and "Vendor status".
- Verification 1: `scripts/test.sh -count=1` passes (`TestImageScan`, `TestSync`, `TestParse`, `TestScanAddress`).
- Verification 2 on the dev gateway (Trivy v0.77.0 built from source, `scanner.trivy` in `rsg.dev.yaml`):
  - The databases were synced from the internal mirror in about 30 s: 1.8 GB and 1.5 GB.
  - Scans through `docker-hub`:
    - `debian:12`: 88 packages, 122 advisories (254 package rows), 5 with a fixed version, 95 with a CVSS score.
    - `alpine:3.20`: EOSL, 1 advisory.
    - `python:3.12-slim`: 109 advisories.
    - `tomcat:10-jre21`: 191 packages (Ubuntu, jars, a Go binary), 47 advisories.
    - `node:22-alpine`: 217 packages, 56 advisories.
    - `debian:9`: EOSL, 33 advisories.
    - `busybox`: `unsupported`.
  - With an images-scope "block CRITICAL" rule, a digest pull of `debian:12` answered 403 with the reason, and a rescan of that blocked image still succeeded. The rule was removed afterwards.
  - Container check: `rsg:dev` was built by `scripts/image.sh` and run as uid 65532 against an empty database with the dev outbound settings. It reported Trivy 0.77.0, synced both databases in 31 s, and scanned a pushed Alpine image (2 packages, 30 advisories). `wslc` has no read-only root option, so that part of the chart's security context was not reproduced.
- Dev helpers (gitignored): `.tmp/trivy-check.sh` (manual offline scans), `.tmp/scan-dev.sh` (scan report of seven images), `.tmp/img-check.py` (container check).
