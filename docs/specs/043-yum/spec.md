# 043: RPM packages (yum)

Status: Done · Updated: 2026-12-03

## Context

Phase 6 of [005](../005-implementation-plan/spec.md).
- `dnf` (and `yum`) read a repository through `repodata/repomd.xml`. It lists the metadata files (`primary`, `filelists`, `other`, ...) with their checksums. `primary` lists every package with its checksum.
- Two signatures exist:
  - `repomd.xml.asc`, a detached OpenPGP signature checked with `repo_gpgcheck=1`;
  - the signature inside each RPM, checked with `gpgcheck=1`.
- Distributions differ on the first. Some sign `repomd.xml`; others sign only their packages and leave `repomd.xml` unsigned.

This spec adds the `yum` format, signed with the OpenPGP keys of [042](../042-apt/spec.md).

## Goals / Non-goals

Goals:
- `yum` repositories, hosted, proxy and group, usable by the real `dnf` in an EL 9 container.
- The gateway signs every `repomd.xml` it serves, so clients use `repo_gpgcheck=1` with the gateway's key.
- A proxy verifies its upstream before serving anything from it, in one of two configured ways:
  - `repodata`: `repomd.xml` must carry a valid signature by an upstream key;
  - `packages`: for upstreams that leave `repomd.xml` unsigned, every package must carry a valid signature by an upstream key.

Non-goals:
- Policy and vulnerability data for RPM packages: that is [044](../044-os-intel/spec.md).
- Re-signing packages. Proxied packages keep their upstream signatures, so `gpgcheck=1` with the distribution's key still works. Hosted packages are signed by whoever builds them (`rpmsign`), or clients rely on `repo_gpgcheck` alone.
- Modularity, `updateinfo`, comps and `*_db` files in generated metadata. A pure proxy passes the upstream's through unchanged.
- Delta RPMs, source RPM uploads (`.src.rpm`), and `xml:base` locations.

## Design

### Repository configuration

```json
"signing": {"key": "<openpgp key>", "upstream_keys": ["<armored public key>", ...], "upstream_check": "repodata"}
```

- The key kind is `openpgp`.
- `upstream_keys` is required for proxies.
- `upstream_check` (proxy only) is `repodata` (default) or `packages`.
- A yum repository serves one tree. Clients point `baseurl` at the repository URL; a repository per architecture or release is the usual layout.

### Paths

| Path | Meaning |
|---|---|
| `/repodata/repomd.xml`, `/repodata/repomd.xml.asc` | the index and the gateway's signature |
| `/repodata/<file>` | proxy: a file `repomd.xml` lists; hosted and group: the generated metadata |
| `.../<file>.rpm` | a package at the `location` `primary` states |
| `/<key>.asc` | the repository's public key |
| `PUT /<file>.rpm` (hosted) | upload |
| `DELETE .../<file>.rpm` (hosted) | delete a package |

### RPM files

- An RPM has, in order:
  - a 96-byte lead;
  - a signature header, padded to 8 bytes;
  - the main header;
  - the payload.
- The gateway reads both headers: tags, types and the data store, with bounds checked.
- The header range (start and end of the main header) goes into `primary`.
- The signature is an OpenPGP signature packet over the main header, in signature tag 268 (RSA), 267 (DSA) or 278 (OpenPGP). Real Rocky Linux 9 and EPEL 9 packages carry 268.
  - The payload is covered by the main header's payload digest (tag 5092, SHA-256 or SHA-512 by tag 5093).
  - Packages mode checks the signature and the payload digest. Packages without a payload digest (built by rpm older than 4.14) are refused.

### Hosted

- An upload is at most 2 GiB and is streamed to storage. Both headers must be in the first 64 MiB.
- The gateway reads:
  - name, epoch, version, release and arch (`noarch` allowed, `src` refused);
  - summary, description, packager, url, license, vendor, group, build host, source RPM;
  - times and sizes;
  - provides, requires, conflicts, obsoletes, and the weak dependencies (recommends, suggests, supplements, enhances), with flags and versions;
  - the file list.
- Names match `^[A-Za-z0-9][A-Za-z0-9._+-]{0,127}$`; version and release are letters, digits and `. _ + ~ ^ -`.
- Text is made valid XML: invalid UTF-8 becomes U+FFFD, control characters other than tab and newline are dropped.
- The package is stored at `Packages/<first letter>/<name>-<version>-<release>.<arch>.rpm`.
  - `allow_once` answers 409 for an existing file.
  - Uploads and deletes of a repository take one lock.
- The stored index `/.rsg/packages.json` keeps each package's location, checksum, and rendered `primary`, `filelists` and `other` entries.
- `primary` lists the checksum (`sha256`, `pkgid="YES"`), the location, the header range, the dependencies, and the files `createrepo` puts there:
  - paths under `/etc/`;
  - paths containing `bin/`;
  - `/usr/lib/sendmail`.
- Dependencies on `rpmlib(...)`, and requirements the package provides itself, are left out, as `createrepo` does. Every `libc.so.6` requirement is listed (`createrepo` keeps only the highest); `dnf` resolves both the same way.
- `repomd.xml` lists `primary`, `filelists` and `other` (`.xml.gz`, named `<sha256>-<type>.xml.gz`) with checksum, open checksum, sizes and timestamp. Its revision is the newest change.
- Rendered on request, once at a time per repository, and cached by the stored index's hash. The revision and timestamps are the newest change of what the render read, so two renders of the same content are identical.

### Proxy

- **Index.**
  - `repodata/repomd.xml` is fetched with the metadata TTL.
  - In `repodata` mode, `repomd.xml.asc` must verify it with an upstream key.
    - The signature is stored under the hash of the `repomd.xml` it was fetched for, so a signature never meets another version of the file.
    - The two are fetched separately and can come from different upstream updates. On a failed check both stored copies are dropped and fetched once more; if that fails too, the repository answers 502.
  - The gateway serves the upstream's `repomd.xml` unchanged with its own `repomd.xml.asc`.
  - When a new `repomd.xml` verifies, the stored files the old one listed are pruned.
- **Metadata files.**
  - Each file `repomd.xml` lists is stored under `/.rsg/by-hash/<sha256>` and fetched with that checksum checked (sha256 or sha512). It is served at its listed location.
  - A file `repomd.xml` does not list answers 404.
  - Compressed with gzip, xz, zstd or bzip2.
- **Packages.**
  - An `.rpm` is served only when the verified `primary` lists its location. It is fetched with that checksum checked.
  - In `packages` mode, its signature must also verify with an upstream key, its payload digest must match, and its name, epoch, version, release and arch must be what `primary` lists. Otherwise it answers 502 and is not kept.
  - The gateway keeps `location` → checksum from the latest `primary` of each proxy, parsed as a stream once at a time; after a restart it is rebuilt from the stored files.
  - A cached package whose SHA-256 differs from a newer `primary` (republished under the same name) is dropped and fetched again. Packages listed only with SHA-512 are not re-checked once cached.
- Everything verified is cached with the upstream keys and mode it was verified with.

### Group

- The group generates `primary` only:
  1. members' `<package>` entries, copied unchanged;
  2. the first member wins for a location;
  3. `repomd.xml` signed with the group's key.
- `filelists` and `other` are not merged: a proxy member's can be very large, and `dnf` works without them. File dependencies outside `primary` (paths not under `/etc` or a `bin/` directory) cannot be resolved through a group.
- Downloads go to the first member that lists the location.
- A proxy member's `primary` over 512 MiB uncompressed is not merged (the member answers as unavailable).

### Components

- Namespace = arch, name = name, version = `[epoch:]version-release`.
- Cleanup supports yum; `release_type` is refused: OS package versions have no pre-release marker.

### UI

- Repository form, for yum:
  - signing key (OpenPGP);
  - upstream keys and the check mode (proxy).
- Snippet: a `.repo` file with `baseurl`, `repo_gpgcheck=1`, `gpgkey=<repository URL><key>.asc` and `gpgcheck` explained.

## Tasks

- [x] Migration (format checks), `repo` validation (`upstream_check`, key kind)
- [x] Module `yum`: RPM header reader, signature check, primary/filelists/other render, repomd render and sign, hosted, proxy (both modes), group, reindexer + tests
- [x] RPM builder for tests (`rpmtest`)
- [x] OpenAPI; UI: format, fields, snippet
- [x] e2e: real `dnf install` in an EL 9 container from a group of hosted + proxy (origin signed with another key); wrong key fails
- [x] Docs: 001, 002, 005; Handoff

## Verification

1. `scripts/test.sh -count=1` passes; UI typecheck, tests and build pass.
2. Unit tests:
   - Hosted: an RPM uploads. `repomd.xml.asc` verifies with the repository key. `primary` lists the package with the right checksum and dependencies.
   - Proxy, repodata mode:
     - a signed upstream verifies, also after a signature from another update is served once;
     - an unsigned or tampered `repomd.xml` answers 502;
     - a metadata file whose checksum differs answers 502;
     - an unlisted or tampered package is refused.
   - Proxy, packages mode: a package signed by an upstream key is served. An unsigned one, one with a changed payload, or a signed one listed under another name (also after the same bytes passed at their own location) answers 502.
   - Hosted: text with control characters and invalid UTF-8 renders as valid XML; a name starting with `.` is refused.
   - The group merges a hosted and a proxy member.
   - Real data, checked once and not in the suite:
     - Rocky Linux 9 BaseOS `repomd.xml` verifies with its key and not with another;
     - its `primary` (1 326 packages, gzip) and EPEL 9's (26 829 packages, xz) parse;
     - `zlib` (Rocky) and `sl` (EPEL) verify: signature, payload digest, name and version;
     - the `primary` entries rendered for `zlib` and `openssh-server` (pre-install, versioned and file requirements, directories) match Rocky's own except for the `libc.so.6` filtering above.
   - A package built by `rpmtest` passes `rpm -K` and installs with `rpm -i` in AlmaLinux 9.
3. `scripts/e2e.sh` passes with `TestYum`:
   - `dnf install` in AlmaLinux 9 with `repo_gpgcheck=1` and `gpgcheck=1`;
   - with the origin's key in place of the gateway's, `dnf` fails with "repomd.xml GPG signature verification error".

## Handoff

- Code: `internal/repository/format/yum`:
  - `rpm.go`: lead and header reader;
  - `meta.go`: package metadata, `primary`/`filelists`/`other` entries;
  - `repomd.go`: parse, render, sign, verify;
  - `primary.go`: streaming `primary` scan, with each entry's raw bytes for groups;
  - `verify.go`: packages-mode check;
  - `hosted.go`, `read.go` (proxy, group, serving);
  - `rpmtest/`: RPM builder for tests.
- `repo`: `Signing.UpstreamCheck`, `KeyKind`. Migration `00025_yum.sql`.
- e2e: `internal/e2e/yum_test.go`, image `library/almalinux:9` from `RSG_REGISTRY`.
- Next: [044](../044-os-intel/spec.md) (policy and vulnerability data for apk, apt and yum).
