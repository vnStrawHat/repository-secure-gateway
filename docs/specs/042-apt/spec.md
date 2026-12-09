# 042: Debian packages (apt)

Status: Done · Updated: 2026-12-03

## Context

Phase 6 of [005](../005-implementation-plan/spec.md).
- `apt` trusts a repository through a signed `Release` file (`InRelease`, clearsigned OpenPGP). `Release` lists the SHA-256 of every index file; each `Packages` index lists the SHA-256 of every package.
- [041](../041-signing-apk/spec.md) added gateway signing keys (RSA, for apk). This spec adds OpenPGP keys and the `apt` format.

## Goals / Non-goals

Goals:
- OpenPGP signing keys, generated or imported, beside the RSA keys of 041.
- `apt` repositories, hosted, proxy and group, usable by the real `apt` in a Debian container.
- A proxy verifies the upstream `InRelease` against configured upstream keys. Every file it serves from the upstream must match a hash the verified files state.

Non-goals:
- Policy and vulnerability data for Debian packages: that is [044](../044-os-intel/spec.md). Until then apt has no policy, like apk.
- Source packages (`Sources`, `.dsc`), flat repositories (no `dists/`), and upstreams without `InRelease`.
- Upload with `dput`: a hosted repository takes one `PUT` of a `.deb`.

## Design

### OpenPGP signing keys

- `signing_key.kind` gains `openpgp`.
  - Generated keys are RSA 4096 with SHA-256 signatures (apt refuses SHA-1).
  - Imports take an armored OpenPGP private key, without a passphrase, that can sign.
  - The public part is the armored public key. The fingerprint is the OpenPGP fingerprint (hex).
- A repository's key must be of its format's kind:
  - `apk` → `rsa`;
  - `apt` → `openpgp`.
- The UI asks for the kind, lists only matching keys in the repository form, and downloads `<name>.asc` for OpenPGP keys.

### Repository configuration

```json
"signing": {"key": "<openpgp key>", "upstream_keys": ["<armored public key>", ...]},
"apt": {"distribution": "stable", "architectures": ["amd64"]}
```

- `signing`:
  - `upstream_keys` is required for proxies, with 1 to 10 armored OpenPGP public keys or keyrings.
  - A Debian keyring is exported with `gpg --export --armor`.
- `apt` (hosted and group; refused for proxies):
  - `distribution`: the suite a hosted repository serves (default `stable`); refused for groups.
  - `architectures`: what generated indexes list (default `["amd64"]`, at most 8).

### Paths

| Path | Meaning |
|---|---|
| `/dists/<suite>/InRelease`, `Release`, `Release.gpg` | the signed release, clearsigned, plain and detached |
| `/dists/<suite>/<component>/binary-<arch>/Packages[.gz]` | the package index (generated: hosted, group) |
| `/dists/<suite>/...` | proxy: any file the verified `Release` lists, and its `by-hash/SHA256/<hash>` path |
| `.../<file>.deb` | packages, at the `Filename` an index states: hosted under `pool/`, proxies wherever the upstream puts them (some archives use `dists/<suite>/pool/`) |
| `/<key>.asc` | the repository's public key |
| `PUT /<file>.deb` (hosted) | upload |
| `DELETE /pool/...` (hosted) | delete a package |

Client setup: `deb [signed-by=/etc/apt/keyrings/<key>.asc] <repository URL> <suite> <components>`.

### Hosted

- An upload is at most 2 GiB and is streamed to storage. The control member must be among the first 16 MiB.
- A `.deb` is an `ar` archive: `debian-binary`, then `control.tar` (`.gz`, `.xz` or `.zst`), then the data member.
- A package for an architecture the repository does not list is refused (400); `all` is always accepted.
- The gateway reads `control`:
  - `Package`: lowercase letters, digits, `+ - .`.
  - `Version`: a Debian version (`[epoch:]upstream[-revision]`).
  - `Architecture`: an architecture name, or `all`.
- The package is stored at `/pool/main/<p>/<Package>/<Package>_<Version without epoch>_<Architecture>.deb`. `<p>` is the first letter, or the first four letters for names starting with `lib`.
  - `allow_once` answers 409 for an existing file.
  - Uploads and deletes of a repository take one lock.
- The stored index `/.apt/Packages` keeps the control fields, then `Filename`, `Size` and `SHA256`.
- `Packages` for an architecture lists that architecture's packages and the `all` ones.
- `Release` states:
  - Origin and Label = the repository name;
  - Suite and Codename = the distribution;
  - Date;
  - the configured architectures;
  - Components `main`;
  - the SHA-256 and size of each `Packages` and `Packages.gz`.
- Indexes are rendered on request and cached by the stored index's hash.
- Audited as `content.upload` and `content.delete`. Cleanup goes through the reindexer.

### Proxy

- **Release.**
  - `dists/<suite>/InRelease` is fetched with the metadata TTL.
  - Before use it must be one clearsigned block with nothing outside it. At least one of its signatures must verify with an upstream key; each signature is checked on its own, because upstream files carry several.
  - Otherwise the suite answers 502, and the stored copy is dropped.
  - The gateway serves the upstream's `Release` text unchanged, signed with the repository's key. A pure proxy therefore keeps everything the upstream offers: compressed indexes, translations, `by-hash`.
- **Index files.**
  - Each file is stored by its SHA-256 in the verified `Release`, under `.../by-hash/SHA256/<hash>`, and fetched with that hash checked.
  - When the `Release` says `Acquire-By-Hash: yes`, the upstream's own `by-hash` path is fetched, so an upstream update between two fetches cannot mix versions.
  - A file the `Release` does not list answers 404. A mismatch answers 502 and is not stored.
  - When a new `Release` verifies, stored index files it no longer lists are deleted.
- **Packages.**
  - A `pool/` file is served only when a verified `Packages` index of the proxy lists it.
  - The gateway parses the `Packages` indexes it serves (any of `.gz`, `.xz`, plain). It keeps the latest version of each index, with `Filename` → SHA-256.
  - After a restart, the indexes of the stored `InRelease` files are parsed when a package is first requested.
  - The package is fetched with that SHA-256 checked. An unlisted path answers 404.
- Everything verified is cached together with the upstream keys it was verified with. Changing the keys takes effect on the next request.

### Group

- For a suite, the group:
  1. takes each member's records for that suite, for each component of the member and each configured architecture;
  2. merges them, the first member winning for a `Filename`;
  3. renders `Packages`, `Packages.gz` and `Release`, the way a hosted repository does, with the union of the components.
- Members that do not serve the suite are skipped.
- A proxy member's records come from its verified indexes: `Packages.gz` when listed and present upstream, else `.xz`, else plain.
- Indexes are not filtered by content scope: a scoped user sees every package listed, and downloads are still checked against the scope.
- Downloads go to the first member that lists the `Filename`.

### Components

- Namespace = architecture, name = package, version = version.
- Cleanup supports apt; `release_type` is refused: OS package versions have no pre-release marker.

### UI

- The Signing keys tab gains a kind choice (RSA for Alpine, OpenPGP for Debian).
- The repository form, for apt, gains:
  - the signing key (filtered by kind);
  - distribution (hosted) and architectures (hosted, group);
  - upstream keys (proxy).
- Snippet:
  - download the key to `/etc/apt/keyrings/`;
  - the `sources.list` line;
  - `apt update`.

## Tasks

- [x] go-crypto dependency; `openpgp` keys in `internal/security/signing`; kind rules; API, OpenAPI, tests
- [x] apk switched to the generalized key type
- [x] Repository `apt` section and kind-aware `signing` validation
- [x] Module `apt`: deb parsing, control fields, Packages/Release render and sign, hosted, proxy (verify, by-hash, deb check), group, reindexer + tests
- [x] UI: key kind, apt fields, snippet, format lists
- [x] e2e: real `apt-get install` in a Debian 12 container from a group of hosted + proxy (origin signed with another key); wrong key fails
- [x] Docs: 001, 002, 004, 005; Handoff

## Verification

1. `scripts/test.sh -count=1` passes; UI typecheck, tests and build pass.
2. Unit tests:
   - OpenPGP keys are generated or imported, never returned, and their kind is enforced.
   - Hosted: a `.deb` (control as `.gz` and `.xz`) uploads. `InRelease` verifies with the repository key. `Packages` lists it with the right hash, and `all` packages appear in every architecture.
   - Proxy:
     - an upstream with several signatures verifies with one key;
     - a tampered or unsigned `InRelease` answers 502;
     - an index whose hash differs from `Release` answers 502;
     - `by-hash` requests are served;
     - an unlisted or tampered `.deb` is refused.
   - The group merges a hosted and a proxy member.
3. `scripts/e2e.sh` passes with `TestApt`:
   - in a Debian 12 container, `apt-get install` installs a hosted package (version `1:1.0~rc1+b1-1`), an `all` package and a package proxied from an origin signed with another key, all from the group;
   - with only the origin's key trusted, apt reports `NO_PUBKEY` and installs nothing.
   - As in 041, listeners stay on loopback, so the test copies the group's key, `InRelease`, indexes and listed packages (same paths) into a directory mounted into the container.

## Handoff

- Code: `internal/security/signing/openpgp.go` (OpenPGP keys; `Private` carries either kind), `internal/repository/repo/signing.go` (`apt` section, key kind per format, `ParsePGPKeys`), `internal/repository/format/apt`:
  - `control.go`: paragraphs, decompression;
  - `deb.go`: ar and control;
  - `release.go`: parse, verify, sign;
  - `hosted.go`;
  - `read.go`: proxy release and indexes, package map, generated suites, downloads.
- `formattest` creates an OpenPGP test key for apt repositories.
- `TestApt` needs `wslc`, `RSG_REGISTRY` and the Debian 12 image; it skips otherwise.
- [043](../043-yum/spec.md) (yum) reuses the OpenPGP keys.
