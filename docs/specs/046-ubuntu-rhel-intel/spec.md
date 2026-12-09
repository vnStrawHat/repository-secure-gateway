# 046: Ubuntu and Red Hat Enterprise Linux intel

Status: Done · Updated: 2026-12-03

## Context

- [044](../044-os-intel/spec.md) loads Alpine, Debian, AlmaLinux and Rocky Linux advisories. The user needs Ubuntu (apt) and Red Hat Enterprise Linux (yum) too.
- OSV publishes both. Checked against the real files:

| | Ubuntu | Red Hat |
|---|---|---|
| `all.zip` | 902 MB (9 GB unpacked), 77 858 records | 30 MB, 26 236 records |
| Ecosystem names | `Ubuntu:24.04:LTS`, `Ubuntu:Pro:20.04:LTS`, `Ubuntu:25.10` (35 releases) | `Red Hat:enterprise_linux:9::baseos`, `Red Hat:rhel_eus:9.4::appstream` (905 product, version and channel triples) |
| Package names | source package | binary package |
| Versions | dpkg | rpm, `epoch:version-release` |
| Record ids | `UBUNTU-CVE-*` per CVE; `USN-*`, `LSN-*` notices | `RHSA-*` security; `RHBA-*`, `RHEA-*` bug fix and enhancement |
| Severity | CVSS v3 (75%), else the tracker's priority (`{"type": "Ubuntu", "score": "medium"}`) | CVSS v3; 4 089 RHSA have none, almost all RHEL 3 to 7 (RHEL 8: 231 entries, RHEL 9: 6) |

- The 044 loader held every parsed row in memory; Ubuntu has 3.7 million affected entries.
- The 044 lookup read a whole release into memory for index filtering, which [045](../045-listen-and-listing/spec.md) removed.

## Goals / Non-goals

Goals:
- Ecosystems `Ubuntu` (apt) and `Red Hat` (yum), matched as in 044.
- Loading in bounded memory, as a background job; nothing on the request path scales with an ecosystem's size.
- Distribution data is downloaded only when a repository uses it.

Non-goals:
- `USN-*` and `LSN-*` notices: they repeat the CVE records. 523 of 25 106 fixed versions in original notices have no CVE twin (mostly updates without a CVE, such as `ca-certificates`).
- RHEL module streams (`.module+el8...`): skipped as in 044. RHEL 8 AppStream module packages (nodejs, php, ...) get no advisories.

## Design

### Loading

- Ids: Ubuntu `UBUNTU-`; Red Hat `RHSA-`.
- Release key:
  - Ubuntu: everything after `Ubuntu:`, e.g. `24.04:LTS`, `Pro:FIPS-updates:22.04:LTS`.
  - Red Hat: product and version without the channel, e.g. `enterprise_linux:9`, `rhel_eus:9.4`. Channels (`baseos`, `appstream`, `crb`) of one release share fixed versions; an advisory's identical entries collapse into one (575 000 to 421 000 rows). Where channels disagree (2.8% of keys) each range is kept, and a version any of them lists as affected is affected.
  - RHEL 10 releases carry the minor version (`enterprise_linux:10.2`).
- Severity without CVSS: Ubuntu priority `critical`, `high`, `medium`, `low` (`negligible` = LOW). Red Hat records without CVSS stay UNKNOWN.
- The loader streams affected rows into `COPY` while it reads the zip; only advisory rows stay in memory. The package keys of the load are collected on the way and replace that ecosystem's key set.

### When data is loaded

- Scheduled syncs load Maven, npm, PyPI and Go always, and a distribution ecosystem only when a repository's `intel` section names it. A sync of one ecosystem (button, API) loads it regardless.
- Saving a repository that names a distribution with no data yet queues its sync from each online source. Until it loads, that repository's packages are served unchecked by it (048).
- Air-gapped sources (import mode) never download; the administrator imports the file.

### Lookup

- Back to per-package reads: a key set per ecosystem, then an indexed query per package with advisories, cached in memory.
- The key set comes from the load. After a restart it is read in the background on first use; until then each lookup queries the package directly.

### Repository configuration

- apt: `Debian` (default) or `Ubuntu`; yum: `AlmaLinux`, `Rocky Linux` or `Red Hat`.
- Release shapes:
  - Ubuntu: `([A-Za-z-]+:)*NN.NN(:LTS)?`. An LTS release written without `:LTS` (`24.04`) is refused: OSV keys it `24.04:LTS`, so it would match nothing.
  - Red Hat: `product:N[.N]`, e.g. `enterprise_linux:9`.

### UI

- The Advisories section offers the new ecosystems, with an example release for each.

## Tasks

- [x] Parsing: ids, release keys, channel collapse, Ubuntu priority + tests
- [x] Loader: streamed COPY, key set from the load
- [x] Lookup: per-package reads; background key set
- [x] Sync: distributions only when named; first load queued on repository save + tests
- [x] `repo` validation, OpenAPI, UI
- [x] Real data: load time, memory, table size; Ubuntu 24.04 and Rocky 9 indexes
- [x] Docs: 001, 005; Handoff

## Verification

1. `scripts/test.sh -count=1` passes; UI typecheck, tests and build pass.
2. Unit tests: Ubuntu and Red Hat records parse to the right keys and severity; notices and bug fix errata are skipped; release shapes; a scheduled sync skips distributions no repository names and loads a named one; the first load is queued only for online sources.
3. Real data, once (`OSV_REAL`, `OS_REAL`; not in the suite): both files load; the newest Ubuntu 24.04 builds across the release, updates and security pockets match no fixed advisory; old builds match.
4. `scripts/e2e.sh` passes.

## Handoff

- Done. Real loads (dev machine, local Postgres):

| | Load | Peak heap | Affected rows | Table size |
|---|---|---|---|---|
| Red Hat | 12 s | 35 MB | 421 388 | 157 MB |
| Ubuntu | 1 min 40 s to 2 min 20 s | 123 MB | 3 701 031 | 1 GB after the first load, 2 GB after the second |

  A load deletes and copies in one transaction, so the old rows' space stays until vacuum and is reused by the next load: plan about 2 GB for Ubuntu. Deleting its data does not return the space to the operating system.
- Through the gateway API (dev): importing `Ubuntu.zip` (900 MB) answers 200 after 92 s into an empty table and 159 s as a reload; deleting its data (spec 047) takes 27 s. No server or job timeout limits either.
- Ubuntu 24.04 main (release, updates and security pockets): the newest version of each of 6 873 source packages matches no fixed advisory. Old builds match (`openssl 3.0.13-0ubuntu3`). Kernel binaries carry their ABI in the name, so old kernel ABIs still in the archive keep matching.
- RHEL: no index without a subscription. The Rocky 9 BaseOS snapshot against `enterprise_linux:9` matches 7 newest builds: all fixed by RHEL 9.8/9.9 errata newer than the snapshot (for example `lrzsz 0.12.20-58.el9_8` against the fix `-58.el9_9`), not by the channel merge; RHEL `openssl-libs 3.0.1-41.el9_0` matches RHSA-2022:7288.
- Lookups: a cold package read takes milliseconds, the largest (`linux`, 11 500 advisories) included. The key set takes 0.3 s (Ubuntu) to 4 s (Red Hat) and is read in the background.
- Re-run: `OSV_REAL=<dir> go test -run TestRealLoad ./internal/supplychain/intel/` and `OS_REAL=<dir> go test -run TestRealUbuntuRedHat ./internal/supplychain/policy/`.
