# 075: A compose file

Status: In progress · Updated: 2026-12-10

## Context

To try the gateway, a visitor needed a PostgreSQL database first, then a config file or the image's variables ([029](../029-image-helm/spec.md), [072](../072-release/spec.md)). A compose file starts both with one command.

## Goals / Non-goals

Goals: `docker compose up -d` in the repository's root, or beside the file taken from a release, gives a running gateway with its database, whose data outlives the containers.

Non-goals: several replicas, S3, TLS, a reverse proxy (the chart and `docs/INSTALL.md` cover a production install); building the image from source in the compose file.

## Design

| # | Decision | Why |
|---|---|---|
| 1 | `docker-compose.yml` in the root, beside the `Dockerfile`, with two services: `rsg` and `postgres` | Where compose looks first |
| 2 | `rsg` runs the released image, `ghcr.io/vnstrawhat/rsg:<version>`, with the version written out. `scripts/bump.sh` writes each release's version into the file, as it does into the chart, and fails when the file names no image to set | The `Dockerfile` copies a binary that `scripts/image.sh` builds first, so `build: .` fails in a fresh clone; no `latest` tag is published, and a pinned version says what runs |
| 3 | `RSG_SECRET_KEY` is required and comes from `.env` or the shell; without it compose stops with a message that points at the file's head, where the command to make one is. `.env` and the password file copied out (5) are gitignored | A key written in a public file would encrypt every such install's secrets with the same key; the image has no shell to make one |
| 4 | The gateway is published on `127.0.0.1:8080`; `RSG_PUBLISH` replaces the address and port on the host | A first start has a new administrator and no HTTPS: nothing but the host itself should reach it until that is settled |
| 5 | The first administrator's password is generated into the data volume and copied out with `docker compose cp`; `RSG_INITIAL_ADMIN_PASSWORD` sets one instead | The image has no shell to print the file |
| 6 | `postgres` is `postgres:18-alpine` with a fixed user, password and database, no published port, a `pg_isready` health check over TCP, and its volume at `/var/lib/postgresql`, where the image of version 18 keeps its data. `rsg` starts when it is healthy | Only the gateway reaches it; a password taken from a variable would no longer match once the volume exists. Without the wait the gateway's first start fails on a database still initialising, and the server that initialises it answers on the socket only |
| 7 | Two named volumes, `rsg-data` on `/data` and `postgres-data`. `rsg` has no health check | A named volume takes `/data`'s owner from the image, a bind mount would be root's and unwritable for uid 65532; the image has nothing to probe itself with, `/readyz` is asked from outside |
| 8 | The file is part of a release, with its checksum. CI parses it: `docker compose config -q` | `INSTALL.md`, which names it, is in the release; the file pulls the image, so it works without the repository. This workstation has no compose to catch a mistake in it |

Files: `docker-compose.yml`; `scripts/bump.sh`, `scripts/release.sh`; `.github/workflows/ci.yml`; `.gitignore`; `README.md`, `docs/INSTALL.md`.

## Tasks

- [x] `docker-compose.yml`
- [x] The version step, the release's files, the CI step
- [x] `README.md`, `docs/INSTALL.md`
- [ ] Run by `docker compose` itself

## Verification

- The file's settings replayed by hand with the workstation's container CLI, which has no compose: a network, two volumes, `postgres:18-alpine` under the alias `postgres` with the volume at `/var/lib/postgresql`, and the image `rsg:0.1.0` built here with the three variables of the file, published on loopback. `/readyz` answered 200; the generated password, copied out of the container, signed `admin` in (`/api/v1/me` 200); the web UI was served. Both containers removed and started again on the same volumes with the same key: the same password signed in.
- The published image: `ghcr.io/vnstrawhat/rsg` lists the tags 0.1.0 and 0.1.1, and the manifest of 0.1.1 is given to an anonymous client. The workstation's container CLI does not reach that registry, so the pull itself was not made here.
- `scripts/bump.sh`: its substitution, run on a copy of the file, changes one line, the gateway's image, to the new version (the database address, which holds the same letters, and the `postgres` image stay); `patch -n` still prints 0.1.2.
- The file parses as YAML with the two services and the two volumes.
- The health check's probe over TCP exits 0 in the dev services' `postgres:18-alpine`.
- CI on `main`, with the file: the step "Compose file" (`docker compose config -q`) passed, so compose itself accepts the file, the required variable and the `depends_on` condition included.

## Handoff

- Not run: `docker compose up` itself, on any machine. Compose has parsed the file (CI); that it starts both, waits for the database and gives out the password file is known from the replay by hand only. The first `docker compose up -d` on a machine with Docker ticks the last task.
- A release's CI run parses the file before that release's image is published; nothing in CI pulls the image.
