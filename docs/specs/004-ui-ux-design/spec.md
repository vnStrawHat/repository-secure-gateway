# 004: UI/UX design (v1)

Status: In progress · Updated: 2026-12-08

## Context

The web UI is an SPA embedded in the `rsg` binary ([002 §0](../002-architecture/spec.md)). It covers every user-facing feature of [001](../001-product-scope/spec.md). This spec fixes the information architecture, the screens, the status vocabulary and the key flows before any UI code is written. The visual design is produced as a design artifact (link in Handoff).

## Goals / Non-goals

Goals:
- Navigation map and screen inventory traced to 001/002.
- One status vocabulary used everywhere (versions, repos, intel).
- Key flows designed end to end. The first pass covers the flows unique to this product.

Non-goals: final pixel spec of every screen, UI code, i18n (UI copy is English; translation can come later).

## Design

### Roles

| Role | Must be able to |
|---|---|
| Developer | Find a package; see whether each version is allowed and why not; copy client setup for a repo; manage own user tokens |
| Repo admin | Create and configure hosted/proxy/group repos, storage, cleanup, whitelist |
| Security admin | Policy rules, exceptions, intel sources (sync/import), risk overview, malware exposure |
| Platform admin | Users, roles, privileges, content scopes, auth providers, blob stores, tasks, audit, global settings |
| Anonymous | Browse/search only the repositories with anonymous access on |

Navigation and data are filtered by privileges and content scopes: a user never sees a menu item or row they cannot act on.

### Navigation map

```
Overview
Search
Browse
Repositories                    list · create · detail (overview/setup, settings, whitelist, policy, members, storage, cleanup)
Security
  Risk overview
  Malware exposure
  Policy rules
  Exceptions
  Intel sources
Access                          (platform admin)
  Users · Roles · Privileges · Auth providers
System                          (platform admin)
  Blob stores · Tasks & jobs · Audit log · Settings (outbound proxy, truststore)
User menu                       My tokens · API reference · Sign out
```

### Screen inventory

| # | Screen | Purpose / key elements | Spec ref |
|---|---|---|---|
| S1 | Sign in | Local/LDAP form; SSO buttons (OIDC, SAML) | 001 §5 |
| S2 | Overview | Findings by severity, alerts (new malicious, stale/failed intel, circuit open, repo moving), recent blocks, intel freshness per ecosystem | 001 §6.1, §6.7, §3 |
| S3 | Repositories | Filters (name, format, type, state with a count per state); paginated table: name, format, type, state, URL (copy), blob store, whitelist, policy, components, size, last activity | 001 §2–4 |
| S4 | Create repository | A sheet over S3 (058). Steps: format → type → settings (upstream, TTLs, overwrite policy, blob store, whitelist, rules) → review → **client setup snippet** | 001 §1–4, §6.2–6.3 |
| S5 | Repository detail | Tabs depend on the type (see Repository screens) | 001 §2–4, §6.2–6.5, §7 |
| S6 | Search | One flat, paginated result list across every readable repo; query by name, version or sha256; facets (format, repository with type-ahead, status) with counts; sort; exact sha256 jumps to the file | 001 §8 |
| S6b | Browse | Pick one repository, then a lazy tree of it in the format's own coordinates, with filters scoped to that repository and a detail pane (see Scale rules) | 001 §8 |
| S7 | Component detail | Header: coordinate, format, repository and serving member, whitelist entry, latest allowed, status counts; actions Copy install command, Open in Browse, Add exception (security admin). Tabs: **Versions** (table + "why" panel: checks in evaluation order, what the client saw, next step); **Advisories** (ID, kind, severity, CVSS, affected range, fixed in, affected cached versions; detail with aliases, source load, references and effect per version); **Downloads** (30-day counts, per-version allowed vs blocked, recent requests with decision, filter by decision); **Files** (per version: payload vs descriptor, size, sha256, cached or quarantined, served or blocked); **History** (cached, flagged, re-evaluated, exception and whitelist events) | 001 §6.2–6.7, §9 |
| S8 | Risk overview | Per repo: CVEs by severity, malicious count, top risky components | 001 §6.7 |
| S9 | Malware exposure | Malicious packages ever pulled: who, when, which repo; quarantine state | 001 §6.6–6.7 |
| S10 | Policy rules | Rules (condition, action block/warn, scope repo/global, include UNKNOWN) | 001 §6.3, 002 §8.3 |
| S11 | Exceptions | Component/version/advisory, reason, approver, expiry; expired list | 001 §6.3 |
| S12 | Intel sources | Per source × ecosystem: mode (online/import), last load, counts added/updated/removed, freshness; Sync now; Import zip | 001 §6.1 |
| S13 | Access | Users, roles (nested), privileges with content scope paths (test against a path), shared content scopes (037) | 001 §5 |
| S14 | Auth providers | LDAP, OIDC, SAML forms (secrets write-only); anonymous access is a repository setting (049) | 001 §5 |
| S15 | My tokens | Create (name, expiry, scope) → shown once; list, revoke | 001 §5 |
| S16 | Blob stores | File/S3 stores, usage; move repo (on the repository Settings tab: progress, repository stays usable) | 001 §4 |
| S17 | Tasks & jobs | Two tabs: schedules (editable, spec 034, run now) and job history, a list beside the selected job with its log and cancel (059) | 001 §7, 002 §10 |
| S18 | Audit log | Filter by actor/action/target; block decisions included; the selected entry beside the list | 001 §9 |
| S19 | Settings | Outbound proxy (host, port, auth, non-proxy hosts), truststore CAs; Notifications tab: channels, deliveries, mail server (038); Signing keys tab, RSA and OpenPGP (041–043) | 001 §3, §9 |
| S20 | API reference | Embedded OpenAPI viewer | 001 §9 |

Metrics and health (001 §10) are endpoints only; no screen.

### Status vocabulary

Never colour alone: every status has a dot and a text label.

| Object | Status | Meaning |
|---|---|---|
| Version | `Allowed` | passes all checks |
| | `Warn` | a `warn` rule matched; downloadable, recorded |
| | `Blocked: rule` | a `block` rule matched; shows rule name + advisory IDs |
| | `Blocked: not whitelisted` | repo whitelist on, no entry matches |
| | `Malicious` | `MAL-*` advisory; always blocked; "quarantined" if already cached |
| | `Exception` | allowed by an exception; shows approver and expiry |
| Advisory | `Critical/High/Medium/Low/Unknown` | severity; `Unknown` = no score in the source |
| Repo | `Online`, `Offline`, `Circuit open`, `Moving (read-only)` | |
| Intel | `Fresh`, `Stale` (older than threshold), `Failed`, `Never loaded` | per source × ecosystem |

### Visual system

Defined in [055](../055-frontend-redesign/spec.md): the Quadra shadcn kit (primitives on Base UI, copied into `web/src/components/ui`), its theme tokens and radius ladder, and its default app layout. [056](../056-ui-identity/spec.md) says what the accent, the gate line, the motion and the mark mean.

- **Frame:** a 224px sidebar that collapses to a 48px rail, a 48px header with the breadcrumb, pages edge to edge.
- **Pages:** a title with one line of facts, then one panel of ruled cells, or a list of 32px one-line rows with a filter bar and a pager bar. Settings is the one page in a centred column.
- **Dark theme first** (the default); the light theme uses the same tokens. In dark the page is `#0A0A0A`, panel cells `#0F0F10`, cards, the sidebar and everything that floats `#15181B`, borders `#262A31`. The accent is blue: as a fill under white text it is the main action (`#2076C9` dark, `#0F66AC` light); as ink on the page it marks what is selected, keyboard focus and "in progress" (`#74ADE8` dark, `#0F66AC` light) ([067](../067-kit-sync-2/spec.md)); links are the text colour on a hairline.
- **Every state has its colour**, from one tone map ([057](../057-ui-review/spec.md)). A status is a tinted badge with a dot and a label: green for healthy, amber for a warning, red for a fault, the accent for in progress, grey for idle; `Malicious` is filled red. Row actions and HTTP methods use the same tones. A row that carries a decision has the gate line at its leading edge (red block, amber warn, border colour allow). Findings by severity are a row of statistics on Overview and one bar with a figure per severity on Risk overview.
- **A tab starts with its title**: under a tab strip, the tab's title and one line about it, then its content; Settings has the line without the title, and a page that is a list under tabs (Access, Exceptions, Tasks) has neither ([062](../062-tab-heads/spec.md)).
- **Type:** Inter for UI, in two weights; JetBrains Mono for coordinates, versions, hashes, counts and snippets. Both are bundled; the UI loads nothing from another origin.

### Design rules

- Every block explains itself: reason, the matching rule/advisory/whitelist, and the next action (an allowed version to use, or who can grant an exception).
- Secrets are write-only: forms show "Set" / "Replace", never the value. A user token is shown once at creation.
- A group has no policy of its own: its page shows member order and each member's policy instead.
- Docker in v1 has whitelist only: Docker screens show no CVE badges or findings.
- Client setup snippets for every format (`settings.xml`, `.npmrc`, `pip.conf`, `GOPROXY`, `docker login`) are one click to copy, prefilled with the repo URL and a token placeholder.
- Dense, keyboard-friendly tables; filters and search live in the URL; light and dark themes; WCAG AA contrast.
- Mock data in designs: `example.com` hosts, invented users, fictional package names and clearly fake advisory IDs.

### Repository screens (S3, S5)

A repository (S5) opens in a sheet over the list (S3), at `/repositories?repo=<name>` ([061](../061-repository-sheet/spec.md)).

Tabs per type: proxy and hosted get Overview, Settings, Whitelist, Policy, Storage, Cleanup; a group gets Overview, Members, Settings (a group has no policy or storage of its own).

- **Head (all tabs):** name, format · type, state badge, URL with copy; actions Browse, Invalidate cache, Rebuild metadata, Set offline / online, Delete (type the name to confirm).
- **Overview:** numbers (components, size, downloads 30 d, blocked 30 d); client setup snippet; proxy: upstream health (URL, circuit state, last success, error rate, latency, Check now) and intel freshness of its ecosystem; groups that contain this repo; recent configuration changes from the audit log.
- **Settings:** one form per type; name, format and type are read-only after creation.
  - Proxy: upstream URL, upstream auth (none, basic, bearer; write-only), artifact TTL, metadata TTL, not-found cache TTL, timeout, retries, circuit breaker threshold, upstream path filter (allow and block lists).
  - Hosted: overwrite policy (allow, deny, read-only); Maven version policy (release, snapshot, mixed).
  - Group: none beyond general settings; membership lives in Members.
  - Unsaved changes show a sticky Save / Discard bar; saving is audited.
- **Whitelist:** on/off switch (default deny when on); entries table (package pattern, version range, cached versions covered, added by, added); add entry; bulk add (one entry per line); test a coordinate ("covered by entry X" or "not covered; closest entry Y"); "requested but not whitelisted" list for the last 7 days with request counts and a one-click Add.
- **Policy:** evaluation order reminder (malicious, whitelist, rules); rules that apply here (global rules read-only with a link to S10, repo rules editable; enable switch); exceptions for this repo; decisions in the last 30 days by reason.
- **Storage:** blob store, size, assets, unique blobs, bytes shared with other repos; move to another blob store (target, warning that the repo becomes read-only, progress while moving); last GC run.
- **Cleanup:** attached cleanup policies with their criteria (last downloaded, published before, path regex); dry run (would remove N components, size); next run and last result.
- **Members (group):** ordered list (position, name, type, state, whitelist, rules) with move up/down, add and remove; resolve a coordinate to see which member serves it and which member policies hide versions.

### Scale rules (Search / Browse)

Designed for hundreds of repositories and millions of components; no screen ever loads everything at once.

- **Browse is one repository at a time.** Step 1 picks the repository (a searchable picker with format/type filter, pinned and recent repos; paginated, never a full list in the sidebar). Step 2 shows that repository as a tree. The selected repo and node live in the URL.
- **Tree loads lazily:** a node's children are fetched when it is expanded, at most 100 at a time, with "Show more (N left)". Rows are virtualized. Every node shows its child count.
- **Tree levels follow the format, not file paths:** Maven `group segments → artifact → version → files`; npm `scope → package → version → files`; PyPI `package → version → files`; Go `module path segments → version`; Docker `namespace → image → tag`. A "Files" toggle shows raw paths for admins. Single-child chains collapse into one node (`com / example / demo` → `com.example.demo`).
- **Filters apply only inside the selected repository:** name filter and status filter (blocked, warn, malicious, exception). The server returns matching nodes plus their ancestors; the tree shows only those branches, auto-expanded, with the match highlighted and a match count. Clearing the filter restores the previous expand state.
- **Detail pane** beside the tree: for a node of a package, its component in tabs (Overview, Versions, Files), in step with the tree's selection ([068](../068-browse-component/spec.md)); each level's facts:
  - Folder (group, scope, namespace): counts and status roll-up.
  - Version: status badge, reason, serving member, file count, downloads.
  - File: owning version status; actions Download (same policy check as a client), Copy URL, View (text files), Delete (the repository permission `delete`, confirmed, audited); coordinate, extension and classifier, path, size, content type; sha256, sha1 and md5 with copy, plus dedup note (other repos referencing the same blob); repository, serving member, blob store, upstream URL, first cached (when, by whom) or uploaded by, upstream modified time, cache state; downloads 7 d / 30 d / all, last download, recent downloads (time, user, client, IP) with a link to the audit log. Built in [069](../069-file-details/spec.md) as four cells, with the downloads of each day as a line, the stored SHA-256, and Delete where one file is a unit (a proxy's cache, a hosted raw repository).
- **Go to path:** paste a coordinate or path (`com.example.demo:xml-kit:3.1.0`, `@demo/colorkit@2.4.1`) to expand the tree to it in the selected repository.
- **Built in [022](../022-search-browse/spec.md)** with a simpler tree (namespace → name → version → file), no status filter, no virtualization and no Go to path; the rules above stay the target.
- **Search** (S6) stays the cross-repository entry: top facet values with counts plus a type-ahead for the rest; results show "1–50 of N".
- Group repositories show the merged tree of their members; a version's information names the member that serves it.

### Key flows

| # | Flow | Path |
|---|---|---|
| F1 | Why was this blocked? (developer) | build fails → S6 search → S7 version table → reason panel → use an allowed version or ask security |
| F2 | Create a proxy repo | S3 → S4 steps → review → client setup snippet |
| F3 | Intel status and air-gapped import | S2 alert "Stale" → S12 → Import zip → load result (counts) → the next downloads are checked against it |
| F4 | Malware exposure | S2 alert "New malicious" → S9 → affected users/repos/times → S7 (quarantined) |
| F5 | Limited views | Non-admin user sees only readable repos; a content scope limits downloads and uploads to its paths (names stay visible in search and browse, spec 024) |

## Tasks

- [x] Spec: roles, navigation, screens, status vocabulary, flows
- [x] First-pass design artifact (dark theme): app shell + navigation, S2 Overview, search, F1–F5, developer tokens, anonymous view
- [ ] User review of the first pass
- [x] Repositories: list (S3) and detail (S5)
- [x] S1 (M8), S10, S11 (M13), S2, S8, S9 (M14), S13, the anonymous part of S14, S19 (020), S16 without move, S17, S18, S20 (021), S6, S6b (022), S16 move (028), Cleanup policies (023), content scope paths in S13 (024), auth providers in S14 and SSO buttons on the sign-in page (025–027), image scan section in S6 and rule scope (030), Image scanner settings tab (031) designed in their specs and built; the built screens are the reference
- [ ] Verification coverage table checked

## Verification

Two-way coverage: every user-facing item in 001 §§2–9 maps to at least one screen in the inventory, and every screen cites a spec section. Check it against this table before marking Done.

## Handoff

- Design artifact (private Design canvas): https://claude.ai/artifact/PJku2LZSXD75hZRZQDfUPN. Artboards: Main (S2 Overview), Search (S6), Browse (S6b: repo picker, then a lazy tree with repo-scoped filters and a detail pane; demo tree data for maven-group only), Component (S7 + F1: header actions incl. Add exception; tabs Versions, Advisories, Downloads, Files, History all interactive), RepoCreate (F2 wizard, ends on client setup), Intel (F3 air-gapped Go import), Malware (F4), Developer (tokens + client setup), Anonymous, Repositories (S3, click a state to filter), RepoDetail (S5; demo switch proxy / hosted / group; every tab interactive); components Sidebar (props `active`, `variant`) and Badge (props `status`, `label`). Local working copy: `.tmp/uiux-canvas/project/` (gitignored, may be lost; the canvas is the source of truth).
- The design artifact shows the first visual system; the built screens follow 055 and are the reference for look and layout.
- UI copy is English.
- Built so far, short of this design: the S5 Whitelist tab has the switch and the entries table only (no bulk add, coordinate test or "requested but not whitelisted" list); the S5 Policy, Storage and Cleanup tabs are not built (per-version decisions live on the component screen, S7).
- Open question for the user: a self-service "request exception" flow (developer asks, security approves) is not in 001. Add it to scope?
