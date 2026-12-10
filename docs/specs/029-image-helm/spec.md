# 029: Container image and Helm chart

Status: Done · Updated: 2026-12-09

## Context

Phase 4 item of [005](../005-implementation-plan/spec.md); packaging rules of 002 §12: distroless image, non-root user, Helm chart with one replica (several since [054](../054-high-availability/spec.md)), a volume for the data directory, external PostgreSQL.

## Goals / Non-goals

Goals:
- `scripts/image.sh [tag] [version]` (default `rsg:dev`, `dev`) builds the web UI, a static linux/amd64 binary of that version ([072](../072-release/spec.md)) and the image (wslc build). The base image is `gcr.io/distroless/static-debian12:nonroot`, taken through `$RSG_REGISTRY` when set.
- The image runs as uid 65532 with `/data` owned by it, configured by `RSG_*` variables only (no config file).
- `deploy/helm/rsg`: Deployment (1 replica, `Recreate`; `replicaCount > 1`: 054), PVC (kept by Helm), Service, optional Ingress, Secret (or an existing one), probes, hardened security context.

Non-goals: multi-arch images, publishing images or charts, an in-chart PostgreSQL, horizontal scaling, a real cluster install by the agent (asked first; lint and template only).

## Design

### Image (`Dockerfile`, `.dockerignore`)

- Only `.cache/image/rsg` (the binary, UI embedded), `.cache/image/licenses` (`/licenses` in the image: [072](../072-release/spec.md)) and an empty `.cache/image/data` are sent to the build. Nothing is compiled in the image build, so it needs no Go, bun or package registry access.
- `ENTRYPOINT ["/rsg", "-config", ""]`, `RSG_LISTEN=:8080`, `RSG_DATA_DIR=/data`, `RSG_LOG_FORMAT=json`; `VOLUME /data`. Labels: `org.opencontainers.image.title` and `.version`.

### Chart (`deploy/helm/rsg`)

| Value | Default | Use |
|---|---|---|
| `image.repository`, `image.tag` | `rsg`, empty | An empty tag is the chart's `appVersion` ([072](../072-release/spec.md)) |
| `config.logLevel`, `config.trustedProxies`, `config.initialAdminUsername` | `info`, `[]`, `admin` | `RSG_LOG_LEVEL`, `RSG_TRUSTED_PROXIES`, `RSG_INITIAL_ADMIN_USERNAME` |
| `existingSecret` | empty | Secret with `database-dsn`, `secret-key`, optional `initial-admin-password` |
| `secrets.databaseDSN`, `secrets.secretKey`, `secrets.initialAdminPassword` | empty | rendered into a Secret when `existingSecret` is empty; DSN and key are required |
| `persistence.size`, `storageClass`, `existingClaim` | `50Gi` | the `/data` volume (ReadWriteOnce) |
| `service.type`, `service.port` | `ClusterIP`, `80` | |
| `ingress.enabled`, `className`, `host`, `annotations`, `tls` | off | |
| `resources` | 250m / 512Mi request, 2Gi limit | |

- One replica with `Recreate`: background jobs, SAML pending requests, the refusal cache and the file blob store assume one process. Several replicas run as one leader plus standbys (054).
- Probes: startup and liveness `/healthz`, readiness `/readyz` (database and blob stores).
- Pod: `runAsNonRoot`, uid/gid/fsGroup 65532, `RuntimeDefault` seccomp; container: read-only root filesystem, no privilege escalation, all capabilities dropped.
- Upload size limits of the ingress controller must allow large artifacts (the chart sets no controller-specific annotation).

## Tasks

- [x] Spec
- [x] Dockerfile, image script (+ `.cmd`), chart
- [x] dev check; 003/005 updates, Handoff

## Verification

1. `scripts/image.sh` builds `rsg:dev`; the container started with only `RSG_DATABASE_DSN`, `RSG_SECRET_KEY` and `RSG_INITIAL_ADMIN_PASSWORD` against an empty database answers `/readyz` 200, signs the admin in and serves the UI.
2. `helm lint` passes; `helm template` renders Deployment, Service, PVC, Secret and Ingress; without a DSN or key it fails with a clear message; with `existingSecret` no Secret is rendered.

## Handoff

- Verification 1 passed: the container against a fresh database `rsg_image` on `rsg-postgres` answered `/readyz` 200, `/api/v1/me` 200 for the admin and served the UI (the first build failed with `mkdir /data/tmp: permission denied`, fixed by copying an empty `/data` owned by 65532).
- Verification 2 passed with helm v3.19 built from source into `.cache/bin/helm` (`GOBIN=$PWD/.cache/bin go install helm.sh/helm/v3/cmd/helm@v3.19.0`); not installed on any cluster.
- The generated initial admin password is copied out with `kubectl cp` (no shell in the image); setting `secrets.initialAdminPassword` avoids that.
