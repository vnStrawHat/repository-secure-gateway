# Documentation

Start here. Everything a new contributor, agent or session needs is under `docs/`: this README plus one folder per spec in [specs/](specs/). Two documents are for whoever runs a release: [INSTALL.md](INSTALL.md) and [CHANGELOG.md](CHANGELOG.md); [SECURITY.md](SECURITY.md) says how to report a vulnerability. The one document outside `docs/` is the root [README.md](../README.md), the project's front page ([073](specs/073-logo-readme/spec.md)).

Read first: [001 Product scope](specs/001-product-scope/spec.md) (**what** we build) and [002 Architecture](specs/002-architecture/spec.md) (**how** it is built).

## Rules

- **Spec first.** Before any change (code, scripts, infra, docs restructure), create or update a spec. Implement only what the spec says; update the spec when reality differs.
- **One spec = one folder:** `docs/specs/NNN-short-slug/spec.md`. Extra files (diagrams, samples) go in the same folder.
- **Complete but short.** A reader with no prior context must be able to continue the work from the spec alone. Prefer tables and bullets over prose. No history, no "removed X" notes: delete dropped items outright. The changelog is the one place that keeps history.
- **English** for all docs, code, comments and commit messages.
- **Conventional Commits** for every commit message: [003](specs/003-dev-environment/spec.md), "Commit messages".
- Specs 001 (scope) and 002 (architecture) are living documents. When another spec changes scope or design, update them in the same change.

## Spec template

```markdown
# NNN: Title

Status: Draft | In progress | Done · Updated: YYYY-MM-DD

## Context
Why this work exists; links to scope/architecture sections.

## Goals / Non-goals

## Design
Decisions with one-line rationale. Tables for config, files, interfaces.

## Tasks
- [x] done item
- [ ] open item

## Verification
Exact commands and expected results.

## Handoff
Current state, gotchas, and the next step for whoever picks this up.
```

## Spec index

| # | Spec | Status |
|---|---|---|
| 001 | [Product scope (v1)](specs/001-product-scope/spec.md) | Approved (living) |
| 002 | [Architecture (v1)](specs/002-architecture/spec.md) | Approved (living) |
| 003 | [Dev environment & project conventions](specs/003-dev-environment/spec.md) | Done |
| 004 | [UI/UX design](specs/004-ui-ux-design/spec.md) | In progress |
| 005 | [Implementation plan](specs/005-implementation-plan/spec.md) | Approved |
| 006 | [M1 Skeleton](specs/006-m1-skeleton/spec.md) | Done |
| 007 | [M2 Blob stores and jobs](specs/007-m2-blob-jobs/spec.md) | Done |
| 008 | [M3 Security core](specs/008-m3-security/spec.md) | Done |
| 009 | [M4 Repositories and API](specs/009-m4-repos-api/spec.md) | Done |
| 010 | [M5 Upstream fetcher](specs/010-m5-upstream/spec.md) | Done |
| 011 | [M6 Maven](specs/011-m6-maven/spec.md) | Done |
| 012 | [M7 npm](specs/012-m7-npm/spec.md) | Done |
| 013 | [M8 UI shell](specs/013-m8-ui-shell/spec.md) | Done |
| 014 | [M9 PyPI](specs/014-m9-pypi/spec.md) | Done |
| 015 | [M10 Go](specs/015-m10-go/spec.md) | Done |
| 016 | [M11 Docker](specs/016-m11-docker/spec.md) | Done |
| 017 | [M12 Intel](specs/017-m12-intel/spec.md) | Done |
| 018 | [M13 Policy](specs/018-m13-policy/spec.md) | Done |
| 019 | [M14 Findings and dashboards](specs/019-m14-findings/spec.md) | Done |
| 020 | [Access administration](specs/020-access/spec.md) | Done |
| 021 | [Operations screens](specs/021-operations/spec.md) | Done |
| 022 | [Search and Browse](specs/022-search-browse/spec.md) | Done |
| 023 | [Cleanup policies](specs/023-cleanup/spec.md) | Done |
| 024 | [Content scopes](specs/024-content-scopes/spec.md) | Done |
| 025 | [External identity and LDAP](specs/025-external-identity-ldap/spec.md) | Done |
| 026 | [OpenID Connect sign-in](specs/026-oidc/spec.md) | Done |
| 027 | [SAML sign-in](specs/027-saml/spec.md) | Done |
| 028 | [Move a repository to another blob store](specs/028-blob-store-move/spec.md) | Done |
| 029 | [Container image and Helm chart](specs/029-image-helm/spec.md) | Done |
| 030 | [Docker image scanning](specs/030-image-scan/spec.md) | Done |
| 031 | [Image scanning with the Trivy CLI](specs/031-trivy-scanner/spec.md) | Done |
| 032 | [Use-case tests with real clients](specs/032-usecase-tests/spec.md) | Done |
| 033 | [Performance tests](specs/033-performance-tests/spec.md) | Done |
| 034 | [Gaps from the decision review](specs/034-confirm-gaps/spec.md) | Done |
| 035 | [Proxy error reasons and npm commands](specs/035-proxy-errors-npm-commands/spec.md) | Done |
| 036 | [Cleanup criteria and Docker cleanup](specs/036-cleanup-criteria-docker/spec.md) | Done |
| 037 | [Shared content scopes](specs/037-shared-scopes/spec.md) | Done |
| 038 | [Notifications](specs/038-notifications/spec.md) | Done |
| 039 | [Raw files](specs/039-raw/spec.md) | Done |
| 040 | [Helm charts](specs/040-helm/spec.md) | Done |
| 041 | [Signing keys and Alpine packages](specs/041-signing-apk/spec.md) | Done |
| 042 | [Debian packages (apt)](specs/042-apt/spec.md) | Done |
| 043 | [RPM packages (yum)](specs/043-yum/spec.md) | Done |
| 044 | [OS package intel](specs/044-os-intel/spec.md) | Done |
| 045 | [Listen address and OS package listing](specs/045-listen-and-listing/spec.md) | Done |
| 046 | [Ubuntu and Red Hat intel](specs/046-ubuntu-rhel-intel/spec.md) | Done |
| 047 | [Intel ecosystem switches](specs/047-intel-switches/spec.md) | Done |
| 048 | [Serve without waiting for intel](specs/048-serve-without-intel/spec.md) | Done |
| 049 | [Anonymous access per repository](specs/049-repo-anonymous/spec.md) | Done |
| 050 | [Rebuild metadata and invalidate cache](specs/050-rebuild-invalidate/spec.md) | Done |
| 051 | [Conditional revalidation, rebuild metadata, recover more](specs/051-revalidate-recover/spec.md) | Done |
| 052 | [Content check during rebuild metadata](specs/052-content-check/spec.md) | Done |
| 053 | [Download history retention](specs/053-download-log-retention/spec.md) | Done |
| 054 | [High availability (active-standby)](specs/054-high-availability/spec.md) | Done |
| 055 | [Frontend redesign on Quadra shadcn](specs/055-frontend-redesign/spec.md) | Done |
| 056 | [UI identity and polish](specs/056-ui-identity/spec.md) | Done |
| 057 | [UI review round](specs/057-ui-review/spec.md) | Done |
| 058 | [Forms in a side sheet](specs/058-form-sheets/spec.md) | Done |
| 059 | [UI review round 2](specs/059-ui-review-2/spec.md) | Done |
| 060 | [Kit sync](specs/060-kit-sync/spec.md) | Done |
| 061 | [A repository opens in a sheet](specs/061-repository-sheet/spec.md) | Done |
| 062 | [A tab starts with its title](specs/062-tab-heads/spec.md) | Done |
| 063 | [Settings in cards](specs/063-settings-cards/spec.md) | Done |
| 064 | [List actions in the toolbar; a sheet for a token](specs/064-list-actions/spec.md) | Done |
| 065 | [Every list is a data table](specs/065-data-table/spec.md) | Done |
| 066 | [A list's foot at the window's bottom; the audit action as a select](specs/066-list-foot/spec.md) | Done |
| 067 | [Kit sync: the accent as a fill and as ink](specs/067-kit-sync-2/spec.md) | Done |
| 068 | [Browse shows the component beside the tree](specs/068-browse-component/spec.md) | Done |
| 069 | [A file's details in groups; its downloads by day; delete a stored file](specs/069-file-details/spec.md) | Done |
| 070 | [Browse: a version's decision in the tree; an advisory in a sheet](specs/070-browse-decisions/spec.md) | Done |
| 071 | ["Add exception" opens its form where it is asked](specs/071-exception-in-place/spec.md) | Done |
| 072 | [Releases; version 0.1.0](specs/072-release/spec.md) | Done |
| 073 | [The logo and the project's README](specs/073-logo-readme/spec.md) | Done |
| 074 | [Animated drawings in the README](specs/074-readme-animations/spec.md) | Done |
| 075 | [A compose file](specs/075-compose/spec.md) | In progress |
