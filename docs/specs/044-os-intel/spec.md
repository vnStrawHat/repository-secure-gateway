# 044: OS package intel

Status: Done · Updated: 2026-12-03

## Context

Phase 6 of [005](../005-implementation-plan/spec.md); the last spec of the phase.
- apk ([041](../041-signing-apk/spec.md)), apt ([042](../042-apt/spec.md)) and yum ([043](../043-yum/spec.md)) repositories serve packages with no policy.
- OSV publishes advisories for distributions, one file per distribution. Each affected entry names a release, e.g. `Alpine:v3.20`, `Debian:12`, `Rocky Linux:9`.

What the files hold (checked against the real data):

| Distribution | `all.zip` | Package names | Versions |
|---|---|---|---|
| Alpine | 9.5 MB | origin (source) package | apk, e.g. `2.4.55-r0` |
| Debian | 89 MB (293 MB unpacked) | source package | dpkg, e.g. `1:1.2.3-4+deb12u1` |
| AlmaLinux | 7.7 MB | binary package | rpm, `epoch:version-release` |
| Rocky Linux | 6.4 MB | binary package | rpm, `epoch:version-release` |

- The Debian file also lists every affected version next to the range: 8.7 million strings that add nothing to an `ECOSYSTEM` range.

## Goals / Non-goals

Goals:
- Intel sources load the four distributions.
- A repository names the distribution and release it serves. Its packages are then matched against that release's advisories.
- Rules, exceptions and whitelists work for apk, apt and yum as for other formats.
- Version order of apk, dpkg and rpm, for advisories, exceptions and whitelists. Cleanup keeps the N newest by upload time, as for other formats.
- A blocked package is not downloadable. Indexes list it ([045](../045-listen-and-listing/spec.md)).

Non-goals:
- Ubuntu and Red Hat Enterprise Linux: added in [046](../046-ubuntu-rhel-intel/spec.md).
- Matching Debian binary rebuilds (`+bN`) to their source version: the binary version is matched, which orders the same against fixed versions.

## Design

### Intel

- Ecosystems: `Alpine`, `Debian`, `AlmaLinux`, `Rocky Linux` join the existing four. The download URL escapes the name (`Rocky%20Linux/all.zip`).
- Loading: an affected entry of `<ecosystem>:<release>` is stored with package key `<release>/<name>`, e.g. `12/openssl`.
- Only security advisories load, by id prefix: `ALPINE-`, `DEBIAN-` (DSA, DLA and DTSA repeat them), `ALSA-`, `RLSA-` and `RXSA-`. Bug-fix and enhancement errata (ALBA, ALEA) are skipped.
- For these ecosystems the version list is dropped when the entry has an `ECOSYSTEM` range; an entry left with neither is skipped.
- Ranges fixed in a module stream build (`.module` in the version) are skipped: those builds do not order against the base packages.
- Severity, when the record has no CVSS:
  - Debian: the tracker urgency (`high` HIGH, `medium` MEDIUM, `low` and `unimportant` LOW);
  - AlmaLinux and Rocky Linux: the errata summary prefix (`Critical:`, `Important:` HIGH, `Moderate:` MEDIUM, `Low:`).
- Version order by ecosystem:
  - `Alpine`: apk;
  - `Debian`: dpkg;
  - `AlmaLinux` and `Rocky Linux`: rpm, with epoch.
- Lookup reads each package's advisories once per load ([046](../046-ubuntu-rhel-intel/spec.md)).
- Readiness (spec 017): an apk, apt or yum proxy waits for data only when its repository names an ecosystem.
- Overview: a distribution ecosystem never loaded is an alert only when a proxy repository names it.

### Repository configuration

```json
"intel": {"ecosystem": "Debian", "release": "12"}
```

- apk, apt and yum hosted and proxy repositories; optional. Without it, no advisories apply; whitelists and exceptions still do.
- `ecosystem`: apk `Alpine`, apt `Debian`, yum `AlmaLinux` or `Rocky Linux`. It defaults for apk and apt.
- `release` as OSV names it: `v3.20` (Alpine), `12` (Debian), `9` (AlmaLinux, Rocky Linux). Shapes: Alpine `vN.N` or `edge`, Debian `N` or `N.N`, AlmaLinux and Rocky Linux `N`.

### Components and policy keys

- apk and apt components:
  - namespace = source package (apk `o:`, Debian `Source` without its version; the package itself when absent);
  - name = binary package;
  - version = the package version.
  - Before this spec the namespace was the architecture. Packages of one version built for several architectures are now one component. Components stored before keep their old namespace until the package is uploaded or fetched again.
- yum components keep namespace = arch, because the EL ecosystems name binary packages.
- Advisory lookup: ecosystem from the repository, key `<release>/<source>` (apk, apt) or `<release>/<name>` (yum).
- Whitelists and exceptions match the binary package name. Version ranges use the format's order.

### Enforcement

- Downloads: every apk, apt and yum package served (hosted or proxy) goes through the policy; a block answers 403 with the reasons and is audited.
- Indexes (hosted, proxy, group) list every package, blocked or not ([045](../045-listen-and-listing/spec.md)).
- Hosted yum index entries written before 044 carry no package name, so the policy does not see them until the package is uploaded again.
- Cleanup `release_type` stays refused for these formats.
- Content scopes do not filter apt indexes (unchanged from 042).

### UI

- Repository form for apk, apt and yum (hosted, proxy): an "Advisories" section with the ecosystem (yum: AlmaLinux or Rocky Linux) and the release.
- Components, exceptions and whitelists list these formats, since they now have policy.
- "Check a version" asks for the source package (apk, apt; empty means the package name) or the architecture (yum).

## Tasks

- [x] Version order: apk, dpkg, rpm + tests, checked against the real tools
- [x] Intel: ecosystems, loading with release keys, comparators, key set + tests
- [x] `repo`: `intel` section and validation; migration if needed
- [x] Policy: lookup for OS formats, keys, version ranges + tests
- [x] Formats: coordinates, download enforcement (apk, apt, yum) + tests
- [x] OpenAPI; UI: repository section, policy lists
- [x] e2e: an imported Alpine advisory blocks a hosted package; its download answers 403 and real `apk add` installs the other build. apt and yum group filtering is covered by unit tests
- [x] Docs: 001, 002, 005; Handoff

## Verification

1. `scripts/test.sh -count=1` passes; UI typecheck, tests and build pass.
2. Unit tests:
   - Comparators: published cases of each tool.
   - Comparators against the real tools, checked once and not in the suite: pairs of versions from the real indexes compared by our code and by `apk version -t`, `dpkg --compare-versions` and `rpm` in containers.
   - Loading a release-keyed record and matching it.
   - Per format:
     - a package with an advisory blocked by a rule answers 403;
     - an exception lets it back;
     - without the `intel` section nothing is matched.
3. Real data, once: the real OSV files load. Packages from the real Debian 12, Alpine 3.20 and Rocky 9 indexes match a plausible number of advisories.
4. `scripts/e2e.sh` passes with the new test.

## Handoff

- Done. Comparators agree with `apk version -t`, `dpkg --compare-versions` and `rpm` on 1 639, 2 536 and 890 real pairs.
- Real data: the four OSV files load (Debian 64 375 records in 9 s).
  - Alpine 3.20: 3 of 5 525 packages have a fixed advisory.
  - Debian 12 main: 1 109 of 63 440. Samples checked: the fixes are `+deb12u1` builds from the security and point-release suites.
  - Rocky 9 BaseOS: 91 of 1 326, all older builds the repository keeps next to their fixes; the newest build of every package matches none.
  - Old builds (zlib 1.2.11-r0, openssl-libs 3.0.1) match.
- Re-run with `OS_REAL=<dir> go test -run TestRealOS ./internal/supplychain/policy/`; the directory holds `osvreal/*.zip`, `apkreal/APKINDEX.tar.gz`, `aptreal/Packages.gz` and `yumreal/primary.xml.gz`.
