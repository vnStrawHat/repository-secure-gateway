# 030: Docker image scanning

Status: Done · Updated: 2026-12-03

## Context

Phase 5 of [005](../005-implementation-plan/spec.md); 001 §6.1 (Docker cannot be looked up by coordinates, so it gets its own scan mechanism). Policy rules and exceptions are spec [018](../018-m13-policy/spec.md), findings and dashboards [019](../019-m14-findings/spec.md).

This spec covers what is done with a scan: when images are scanned, how pulls are checked, findings, the API and the UI. The scanner itself (the Trivy CLI, run offline, with its databases downloaded by a periodic job) is spec [031](../031-trivy-scanner/spec.md).

Most findings in base images have no fix (`debian:12`: 122 advisories, 5 with a fixed version). An existing package rule such as "block CRITICAL" would therefore block every Debian base image, which is why rules apply to images only when their scope says so.

## Goals / Non-goals

Goals:
- **What is scanned:** every image manifest stored in a hosted or proxy Docker repository, whether pushed or pulled through a proxy.
- **Pulls follow the policy:** a manifest pull, by tag or by digest, GET or HEAD, applies the rules and exceptions to the image's findings. A block answers 403 `DENIED` with the reasons and is audited, the same as other formats.
- **Findings appear in the dashboards:** image findings show in the security dashboards per image tag, and are refreshed after each scan.
- **Admin view:** a repository's images show their scan state, OS, package count and findings, with a rescan action.

Non-goals (v1):
- **Signatures and SBOM attestations.**
- **Blocking a first pull until its scan finishes.**

## Design

### Scan records and job

- Table `image_scan(repo_id → repository ON DELETE CASCADE, digest, status, result JSONB, error, scanned_at)`, primary key `(repo_id, digest)`: the image manifest held by a hosted or proxy repository, whether stored under its tag or its digest. `docker-gc` deletes rows whose manifest is no longer stored.
- Input: an image manifest (Docker v2 schema 2 or OCI) whose config is an image config. Indexes are not scanned themselves; their children are scanned when stored. Other OCI artifacts get the status `unsupported`.
- Status values: `pending`, `scanned`, `no-data` (no scanner database yet), `unsupported`, `failed`. What sets each one: 031.
- Job `docker-scan` with `{repository, digest}`:
  - It is queued when a hosted manifest is pushed, and when a manifest is served whose row is missing (an `INSERT … ON CONFLICT DO NOTHING` decides who queues).
  - The scanner pulls the image through the gateway's own registry, so missing proxy layers are fetched from upstream through the same path a pull uses.
  - Re-evaluation queues a scan for every stored image manifest without a row.
  - After a scan, the findings of the repository's tags that reference the manifest are refreshed.

### Enforcement (`docker/pull.go`)

- Rules get a `scope`: `packages` (default, every existing rule), `images` or `all`. Package checks use `packages` and `all`; image checks use `images` and `all`.
- Manifest GET and HEAD, by tag or by digest, when the manifest is an image manifest:
  1. The stored scan result gives one advisory match per advisory (the first affected package is named).
  2. Rules of scope `images` or `all`: block beats warn.
  3. Exceptions are docker exceptions: package = image name, optional advisory, optional repository, expiry. Their versions field is not used for image findings, because a multi-arch pull reaches the image by digest with no tag.
- It runs with the existing tag check (whitelist), and the decision is merged. At most 10 reasons go into the 403 body and the audit entry, plus "and N more".
- `pending`, `no-data`, `unsupported` and `failed` images are served; a `pending` one gets a scan queued. Decisions to confirm.

### Findings (019 extended)

- `finding` gets a nullable `package TEXT` (`openssl 3.0.11-1~deb12u2`); one row per advisory (the first affected package is named).
- Reevaluate also covers Docker repositories: a tag component's findings are the union of the scanned image manifests it points to (itself, or the children of an index stored in the repository).
- Image findings count in the dashboards like any other component's (all matches, whatever the rules).

### API and UI

| Route | Permission | Detail |
|---|---|---|
| `GET /api/v1/repositories/{name}/image-scans?image=&ref=` | repository visibility | `{repository, image, ref, images: [{digest, status, os, eosl, packages, scanned_at, error, findings: [{package, fixed, status, target, id, kind, severity, cvss, has_fix, summary}], decision}]}`; one entry for an image, one per stored child for an index; queues a scan for an image without one |
| `POST /api/v1/repositories/{name}/image-scans/{digest}` | repositories:edit | queue a rescan; audited |

UI:
- **Docker component page (S6):** an "Image scan · <tag>" section under the versions for the selected tag, one block per image. It shows:
  - the status (no-data uses the warning tone, "not known to be clean");
  - OS, packages, scan time and digest;
  - the image-rule decision;
  - a findings table (severity filter, sorted by severity then fix);
  - Rescan.

  It polls while pending.
- **Rule dialog and list:** "Applies to" (scope).
- **Exceptions:** for Docker, the versions field is noted as not used for image findings.

## Tasks

- [x] Spec
- [x] image_scan table, job, queueing + tests
- [x] enforcement on GET/HEAD tag and digest + tests; findings and reevaluate; API, OpenAPI
- [x] UI
- [x] dev check; 001/002/005 updates, Handoff

## Verification

1. `scripts/test.sh -count=1` passes `TestImageScan`:
   - push → scanned;
   - a rule blocks a digest and a tag pull of a vulnerable image;
   - an exception lets it through;
   - pending is served;
   - findings appear after the scan.
2. On the dev gateway:
   - pulling images through the Docker proxy yields `scanned` with findings;
   - a block rule for CRITICAL makes the next pull of an image with a critical finding answer 403;
   - the UI shows the scan.

## Handoff

- Done; the scanner was replaced by [031](../031-trivy-scanner/spec.md), where the current dev results are.
- Known gaps (in 005 Decisions):
  - The tag table and the "Why allowed" panel of S6 evaluate the tag only, so a tag can read Allowed while its image scan block shows Block.
  - Index children show no platform.
  - Attestation manifests are unsupported when pulled.
- Code: `internal/repository/format/docker/{scan,findings,report}.go`, `internal/api/image_scans.go`; test `TestImageScan`.
