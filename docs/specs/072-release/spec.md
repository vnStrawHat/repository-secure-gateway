# 072: Releases; version 0.1.0

Status: Done · Updated: 2026-12-10

## Context

The scope of [001](../001-product-scope/spec.md) is built and every spec in the index is done, but nothing said which build a deployment runs: the binary had no version, the chart's `appVersion` and the image's tag were `dev`, and there was no list of what a release holds or of what is checked before one. This spec defines a release, how one is made on GitHub, and prepares the first, 0.1.0.

## Goals / Non-goals

Goals: a version every artifact carries; a release made on GitHub by choosing patch, minor or major, the version raised by itself; one script that checks, tests and builds, the same on a developer's machine and on a runner; a changelog and an operator's guide; CI on every pull request.

Non-goals: a multi-arch image; the version in the web UI; the use-case tests ([032](../032-usecase-tests/spec.md)) in CI, which need every client installed.

## Design

| # | Decision | Why |
|---|---|---|
| 1 | Versions are [Semantic Versioning](https://semver.org/). A release is the tag `v<version>` on a commit of `main`; the last release is the highest such tag, 0.0.0 while there is none | The tags are the record; nothing else has to be kept in step |
| 2 | The version of a build is `rsg/internal/platform/version.Version`, `dev` unless the build sets it with `-ldflags -X`. `version.String()` adds the commit the toolchain recorded: `0.1.0 (1a2b3c4d5e6f)`. `rsg -version` prints it and the first log line of a start (`starting`) carries it | An operator can tell what runs from the binary and from its log |
| 3 | `scripts/image.sh [tag] [version]` builds the image with that version; the image has the labels `org.opencontainers.image.title` and `.version` | The image says what it is without being run |
| 4 | The chart's `version` and `appVersion` are the release's version, and `image.tag` is empty by default: the Deployment then takes `appVersion` | A packaged chart installs the image of its own release |
| 5 | `scripts/bump.sh patch\|minor\|major [-n]` raises the last release's version by that part, writes it into the chart and the compose file ([075](../075-compose/spec.md)) and gives `docs/CHANGELOG.md` its section, dated today. A section already written by hand is kept and only dated; otherwise the section is made from the commits since the last release (`scripts/lib/changelog.awk`). Breaking changes come first, on their own: a commit with `!` or a `BREAKING CHANGE:` footer, with the part it is in and what the footer asks of a user. Then what a user gets, grouped by the part of the product (the commit's scope: Repositories, Supply chain, Security, API, Web UI, Storage, Platform, Container image, Helm chart, Release, Development; General without a scope) and under each by kind: `feat` as "Added", `fix` as "Fixed", `perf` as "Faster". Commits of other types are left out; with none left the section says that nothing a user sees changed. `RELEASE_NOTES`, when set, is a summary put right under the section's heading, above what was written by hand or made from the commits. It refuses a version below the chart's, so the first release is `minor`: 0.1.0. `-n` prints the version and changes nothing | Who releases chooses the size of the step; the commits ([003](../003-dev-environment/spec.md), "Commit messages") say what it holds |
| 6 | `scripts/release.sh <version> [stage ...]` builds a release into `.cache/release/<version>/` and neither tags nor publishes. Its stages are `check`, `test`, `build` and `scan`, below; without one named it runs all four, in that order | One build path, run by hand or by the workflow, whose steps are the stages: a run shows which one failed |
| 7 | The scripts run on a runner as on the dev machine: containers through `$RSG_CONTAINER` (`wslc` where there is one, `docker` otherwise), images from `$RSG_REGISTRY` or, without it, their public registries; `scripts/dev-services.sh wait` returns when Postgres, S3 and the IdP answer | The workflows only call scripts that can be run here |
| 8 | `.github/workflows/release.yml`, started by hand on `main` with the part to raise and, optionally, a summary for the release notes: bump and commit (`chore(release): <version>`) on the runner, then the stages of `scripts/release.sh`, a step each, the dev services started before `test`, then push the commit and the tag together, create the GitHub release with the artifacts, its notes being `RELEASE_NOTES.md`, and last push the image to `ghcr.io/<owner>/rsg:<version>` and the chart to `oci://ghcr.io/<owner>/charts`. One release at a time (`concurrency`) | A failed test or build leaves `main` and the tags as they were |
| 9 | `.github/workflows/ci.yml`, on every pull request and push to `main`, unless it changes only documents and files nothing built or tested reads (`docs/**`, any `.md`, `LICENSE`, `NOTICE`, `.gitignore`, `.claude/**`): the commit subjects of the pull request, the web UI's typecheck, tests and build, the third-party notices, the compose file's syntax ([075](../075-compose/spec.md)), the Go suite against the dev services. The suite runs verbose and the run's summary lists the tests that were skipped, by package | The rule and the suite hold before a merge; a suite that passes by skipping has checked nothing. A change of a document cannot break the build, and a run of the suite takes minutes. A pull request of documents only has its commit subjects checked by `scripts/check-commits.sh` before the merge, not by CI |
| 10 | `docs/CHANGELOG.md` has one section per version, newest first, headed `## <version> - <date>`. It is the one document that keeps history | A reader of a release needs what changed; the specs state only the present |
| 11 | `docs/INSTALL.md` is the operator's guide: requirements, the three ways to run, first sign-in, upgrade and backup. It links nothing, so it reads the same beside the artifacts | The specs are written for contributors |
| 12 | The licence is Apache 2.0, the owner's choice: `LICENSE` and `NOTICE` at the root, the image's label `org.opencontainers.image.licenses`. `docs/SECURITY.md` says how to report a vulnerability in private, through the repository's Security tab | A public repository without a licence grants nothing; a security product needs a private way in |
| 13 | The licences travel with the copies. `scripts/notices.sh <file>` writes the third-party notices: the licence texts of Go, of the Go modules in the three builds (the one at a module's root, and any beside the packages built or above them, where code taken from elsewhere keeps its own) and of the npm packages the web UI is built from (its `dependencies` with what they need, the fonts among them, and the build tools whose output is in the bundle), then what else the image holds: the image scanner with its notice, and the base image's Debian packages, whose copyright files the image keeps. A module or a package without a licence file fails it, and CI runs it, so that this shows before a release. `scripts/image.sh` puts `LICENSE`, `NOTICE` and `THIRD_PARTY_NOTICES.txt` in the image under `/licenses`; a release has the three among its artifacts | Each licence asks for its text beside the copies. A plain binary carries no file, so the three stand beside it in the release. The licences of what the scanner's binary is built from are not listed: they are in its source |

`scripts/release.sh <version> [stage ...]`:

| Stage | What |
|---|---|
| Any | Refuses a version that is not `X.Y.Z[-pre]`, a stage it does not know, and a machine with no `helm` in `.cache/bin` or on `PATH` |
| `check` | Refuses a branch other than `main`; a tree that is not clean; a `Chart.yaml` whose `version` or `appVersion` differs; a changelog without the version's section. Runs `scripts/check-leaks.sh`, where the gitignored pattern file exists |
| `test` | `scripts/test.sh -count=1 -timeout 30m` (needs the dev services); the UI's typecheck and tests |
| `build` | Builds the web UI, the image `rsg:<version>` and binaries for linux/amd64, linux/arm64 and windows/amd64 (`CGO_ENABLED=0`, `-trimpath`, stripped). Packs the image as a tar, the chart (`helm package`), `rsg.example.yaml`, `docker-compose.yml`, `INSTALL.md`, `CHANGELOG.md`, `LICENSE`, `NOTICE`, `THIRD_PARTY_NOTICES.txt` as the image build wrote it, and `RELEASE_NOTES.md`: the version's section of the changelog (an empty one fails the release) |
| `scan` | Refuses when nothing is built. Scans every artifact, the image's layers and config included, for the paths of the project and of the home directory and for the patterns under the pattern file's heading `# confidential`; a match fails the release. On a GitHub runner the home directory is left out: it is every runner's, and a binary built on one, like the bundled scanner, carries it. The file's other patterns are for the text of tracked files: a binary's symbols match them by chance. Ends with `SHA256SUMS` over the artifacts |

Artifacts of version `V`:

| File | What |
|---|---|
| `rsg-V-linux-amd64`, `rsg-V-linux-arm64`, `rsg-V-windows-amd64.exe` | The gateway, web UI embedded |
| `rsg-V-image-linux-amd64.tar` | The image `rsg:V` with the image scanner, to `load` into a container runtime |
| `rsg-V.tgz` | The Helm chart |
| `rsg.example.yaml`, `docker-compose.yml`, `INSTALL.md`, `CHANGELOG.md` | The config template, the compose file ([075](../075-compose/spec.md)) and the two documents |
| `LICENSE`, `NOTICE`, `THIRD_PARTY_NOTICES.txt` | The gateway's licence and notice; the licences of what it is built from |
| `RELEASE_NOTES.md` | What this release holds: the summary given when it was made, then its changes |
| `SHA256SUMS` | Checksums of the files above |

The repository on GitHub: the Release workflow declares the permissions it needs (`contents`, `packages`), so the default for Actions stays read; `main` has no branch rule, and one added later must let the workflow push the release commit; private vulnerability reporting is on; pull requests are merged by rebase or squash, since a merge commit's subject is not conventional.

Before the first release, beyond what the workflow runs: `scripts/e2e.sh`; the release's image started against an empty database (migrations from zero, `/readyz`, the admin's sign-in, the version in the log); the forbidden patterns over the whole history, messages and diffs, since a push publishes all of it.

Files:

| Path | What |
|---|---|
| `internal/platform/version/version.go`, `cmd/rsg/main.go` | The version, `-version`, the log line |
| `scripts/bump.sh`, `release.sh` and their `.cmd`; `scripts/image.sh`, `dev-services.sh`, `lib/env.sh` | The version step; the build; the container CLI and `wait` |
| `scripts/lib/changelog.awk` | A release's section of the changelog, from its commits |
| `scripts/notices.sh` and its `.cmd`, `scripts/lib/licenses.js` | The third-party notices; the search for the licence files |
| `.github/workflows/ci.yml`, `release.yml` | The two workflows |
| `Dockerfile`, `.dockerignore` | The labels; `/licenses` |
| `deploy/helm/rsg/Chart.yaml`, `values.yaml`, `templates/deployment.yaml` | `appVersion`; the tag's default |
| `docs/CHANGELOG.md`, `docs/INSTALL.md` | The two documents |
| `LICENSE`, `NOTICE`, `docs/SECURITY.md` | The licence; the security policy |

## Tasks

- [x] Spec
- [x] The version in the binary, the image and the chart
- [x] `scripts/release.sh`, `scripts/bump.sh`
- [x] The workflows; the scripts on docker and public images
- [x] `docs/CHANGELOG.md`, `docs/INSTALL.md`; 002, 003, 029 and the README
- [x] The checks of 0.1.0 (Verification)
- [x] The licence and the security policy
- [x] The first release, 0.1.0, by the Release workflow
- [x] Third-party notices in the artifacts

## Verification

- `go build ./cmd/rsg && rsg -version` prints `rsg dev (<commit>)`; a build by `scripts/release.sh 0.1.0` prints `rsg 0.1.0 (<commit>)`.
- `helm template` renders `image: "rsg:0.1.0"`, and `rsg:dev` with `--set image.tag=dev`.
- `scripts/bump.sh`, in a clone with made-up tags: without a tag `minor -n` prints 0.1.0 and `patch` is refused; `minor` leaves the chart and the hand-written section as they are; after `v0.1.0`, `patch` gives 0.1.1 and a section made from the commits; with `RELEASE_NOTES` the summary is the section's first paragraph in both. With made-up commits of every kind: the two breaking ones are listed first with their footers' text, the others under their part and kind, `docs`, `build` and `refactor` are left out, and `mawk` writes the same section as `gawk`.
- `scripts/release.sh 0.1.0` on a clean `main` ends with the artifacts, `RELEASE_NOTES.md` and the three licence files among them, and `SHA256SUMS`, which `sha256sum -c` accepts; with a changed file in the tree it refuses.
- `scripts/notices.sh`: the modules it names are the `dep` lines of `go version -m` on the three binaries; with a package's licence file moved away, or a module without one, it fails and names it. The image's layers hold `/licenses` with the three files, the notices byte for byte the release's.
- Stages run alone: `check` passes on a clean `main` and refuses on a branch; `test build scan` ends with the artifacts; an unknown stage is refused, and `scan` of a version that is not built.
- `scan` with the home directory of a runner: it passes with `GITHUB_ACTIONS` set and fails on the scanner's layer without it.
- `scripts/dev-services.sh wait` prints `dev services: ready`.
- The workflows parse as YAML, and each `run:` line is a script run here. CI runs on GitHub on a push to `main` and passes: the UI's checks, the dev services on `docker` with public images, and the Go suite (37 packages, 4 minutes in all). It skips four tests, the manual checks against real data, which need a setup of their own: `TestLiveUpstream` (`RSG_LIVE_UPSTREAM_URL`), `TestRealLoad` (`OSV_REAL`), `TestRealOS` and `TestRealUbuntuRedHat` (`OS_REAL`); the tests against Postgres, S3, LDAP and the IdP all run. The Release workflow, run with `minor`, made 0.1.0: every step passed, the release `v0.1.0` has its files, and the image and the chart are pulled from ghcr.io without signing in.
- `scripts/e2e.sh` passes.
- The image `rsg:0.1.0` against an empty database: `/readyz` 200, the admin signs in, the log's first line names 0.1.0.
- The forbidden patterns over `git log --all -p`: no match.

## Handoff

- 0.1.0 and 0.1.1 are released; 0.1.1 is the first with the licence files. The sections of the changelog are grouped by part and kind from the release after 0.1.1 on.
- The notices do not list the licences of what the scanner's binary is built from (decision 13).
- A new Go module or npm package without a licence file at its root stops the image build: add its text by hand in `scripts/notices.sh`, or replace it.
- `scripts/e2e.sh -v`: 21 tests pass. Skipped, for lack of their setup: the database outage of O4 (`E2E_PG_CONTAINER`) and a real image scan of D6 (`E2E_TRIVY` and a scanner database).
- `TestLease` (054) failed once in a full run, where every package shares the test database; its renewals now have twice the room.
- The Release workflow pushes the image and the chart to ghcr.io. Drop the step "Publish the image and the chart" and `packages: write` to keep a release to its attached files.
