// Shapes of the /api/v1 resources the UI uses (internal/api/openapi.json).

export type Me = {
  username: string;
  anonymous: boolean;
  /** "local" for users with a password here, else the sign-in provider's type; "" when anonymous. */
  source?: string;
  privileges: string[];
  /** Granted "area:action" pairs; absent on servers older than M8. */
  system?: string[];
};

export type Format = "maven" | "npm" | "pypi" | "go" | "docker" | "raw" | "helm" | "apk" | "apt" | "yum";
export type RepoType = "hosted" | "proxy" | "group";
export type RepoStatus = "active" | "offline" | "moving" | "circuit_open";

export type PathFilter = { mode: "allow" | "block"; patterns: string[] };

export type ProxyConfig = {
  url: string;
  content_ttl_minutes: number;
  metadata_ttl_minutes: number;
  negative_ttl_minutes: number;
  username?: string;
  /** Write-only: sent only when replaced. */
  password?: string;
  password_set?: boolean;
  path_filter?: PathFilter;
};

export type WritePolicy = "allow" | "allow_once" | "deny";
export type VersionPolicy = "release" | "snapshot" | "mixed";

export type HostedConfig = { write_policy: WritePolicy; version_policy?: VersionPolicy };

export type Repository = {
  name: string;
  format: Format;
  type: RepoType;
  blob_store?: string;
  status?: RepoStatus;
  members?: string[];
  whitelist_enabled?: boolean;
  /** Callers without credentials may browse and read (spec 049). */
  anonymous?: boolean;
  /** Proxy metadata verified before this is stale (spec 050); output only. */
  cache_invalidated_at?: string;
  proxy?: ProxyConfig;
  hosted?: HostedConfig;
  /** apk, apt, yum (specs 041-043): the key that signs the indexes; proxies also list the upstream's public keys,
   * and a yum proxy what it verifies: the signed repomd.xml or each package's signature. */
  signing?: { key: string; upstream_keys?: string[]; upstream_check?: "repodata" | "packages" };
  /** apt hosted and group (spec 042): the suite a hosted repository serves and the architectures indexes list. */
  apt?: { distribution?: string; architectures: string[] };
  /** apk, apt, yum hosted and proxy (spec 044): the distribution release whose advisories apply. */
  intel?: { ecosystem: string; release: string };
  /** repo-admin edit granted; absent on servers older than M8. */
  can_edit?: boolean;
};

/** GET/POST /repositories/{name}/move; `blob_store` is the target (already the repository's store). */
export type MoveProgress = { moving: boolean; blob_store: string; remaining_files: number; remaining_bytes: number };

export type Token = {
  id: number;
  name: string;
  hint: string;
  created_at: string;
  expires_at: string | null;
  last_used_at: string | null;
};

/** `config`: file {path}; s3 {endpoint, region, bucket, prefix, path_style, access_key, secret_key_set}. */
export type BlobStore = {
  name: string;
  type: "file" | "s3";
  config?: Record<string, unknown>;
  /** List responses only. */
  usage?: { blobs: number; bytes: number; repositories: number };
};

/** POST /blob-stores; secret_key is write-only. */
export type BlobStoreBody = { name: string; type: "file" | "s3"; config: Record<string, unknown> };

/** stale: the last ok load is older than 48 h. */
export type IntelStatus = "fresh" | "stale" | "failed" | "never" | "disabled";
export type IntelMode = "online" | "import";

/** One source × ecosystem: the latest load and its counts. */
export type IntelEcosystem = {
  ecosystem: string;
  status: IntelStatus;
  /** Off (spec 047): not synced, imported or matched. */
  enabled: boolean;
  loaded_at: string | null;
  records: number;
  added: number;
  updated: number;
  removed: number;
  error?: string;
};

export type IntelSource = {
  name: string;
  type: string;
  mode: IntelMode;
  schedule: string;
  base_url: string;
  ecosystems: IntelEcosystem[] | null;
};

export type IntelSourceBody = Pick<IntelSource, "mode" | "schedule" | "base_url">;

/** The snapshot an import answers with; fields read defensively (spec 017 does not fix the shape). */
export type IntelSnapshot = Partial<IntelEcosystem>;

export type Severity = "LOW" | "MEDIUM" | "HIGH" | "CRITICAL";
export type FixFilter = "any" | "available" | "none";
export type RuleAction = "block" | "warn";
/** What a rule checks: package downloads (default), Docker image pulls, or both. */
export type RuleScope = "packages" | "images" | "all";

export type ImageScanStatus = "pending" | "scanned" | "no-data" | "unsupported" | "failed";

/**
 * One advisory found in an image; `package` is "name version", `fixed` the fixed version,
 * `status` the vendor's (fixed, affected, will_not_fix, fix_deferred …), `target` the OS or the language file.
 */
export type ImageFinding = {
  package: string;
  fixed?: string;
  status?: string;
  target?: string;
  id: string;
  kind: string;
  severity: string;
  cvss?: number | null;
  has_fix: boolean;
  summary: string;
};

/** One image manifest's scan and what the image rules make of it. */
export type ImageScan = {
  digest: string;
  status: ImageScanStatus;
  os: string;
  /** End of life: the OS vendor no longer publishes fixes. */
  eosl?: boolean;
  packages: number;
  scanned_at: string | null;
  error?: string;
  findings: ImageFinding[] | null;
  decision: { action: string; reasons: string[] | null };
};

/** GET /repositories/{name}/image-scans: `repository` is the member holding the image; `images` one, or an index's stored children. */
export type ImageReport = { repository: string; image: string; ref: string; images: ImageScan[] };

/** A policy rule (S10); repository null = global. */
export type PolicyRule = {
  id: number;
  name: string;
  repository: string | null;
  min_severity: Severity | null;
  min_cvss: number | null;
  fix: FixFilter;
  scope: RuleScope;
  include_unknown: boolean;
  action: RuleAction;
  enabled: boolean;
  created_at: string;
  updated_at: string;
};

export type RuleBody = Omit<PolicyRule, "id" | "created_at" | "updated_at">;

/** A policy exception (S11): package is a pattern with `*`, empty versions = all, empty advisory_id = any. */
export type PolicyException = {
  id: number;
  repository: string | null;
  format: Format;
  package: string;
  versions: string;
  advisory_id: string;
  reason: string;
  approved_by: string;
  expires_at: string | null;
  created_at: string;
  expired: boolean;
};

export type ExceptionBody = Pick<
  PolicyException,
  "repository" | "format" | "package" | "versions" | "advisory_id" | "reason" | "expires_at"
>;

export type WhitelistEntry = { package: string; versions: string };
export type Whitelist = { enabled: boolean; entries: WhitelistEntry[] | null };

export type Decision = "allow" | "warn" | "block";
export type StepResult = "pass" | "block" | "warn" | "skipped" | "excepted";

export type Advisory = {
  id: string;
  kind: "malicious" | "vulnerability";
  /** LOW..CRITICAL, or UNKNOWN when the source has no score. */
  severity: string;
  cvss?: number;
  has_fix: boolean;
  aliases: string[] | null;
  summary: string;
  published?: string;
};

/** GET /policy/check: one version's decision with the checks in evaluation order. */
export type CheckResult = {
  action: Decision;
  reasons: string[] | null;
  steps: { check: "malicious" | "whitelist" | "rules"; result: StepResult; detail: string }[] | null;
  advisories: Advisory[] | null;
  package: string;
};

export type ComponentVersion = { version: string; action: Decision; reasons: string[] | null; repository: string };

/** GET /repositories/{name}/components: stored versions (newest first) and the package's advisories. */
/**
 * One stretch of the versions an advisory affects (spec 070): from `introduced`
 * ("0": from the first version) up to, not including, `fixed` or `limit`, or up
 * to and including `last_affected`; open when none is set.
 */
export type AffectedRange = { introduced: string; fixed?: string; last_affected?: string; limit?: string };

export type ComponentView = {
  repository: string;
  format: Format;
  namespace: string;
  name: string;
  package: string;
  whitelist_enabled: boolean;
  versions: ComponentVersion[] | null;
  advisories: (Advisory & { versions: string[] | null; ranges: AffectedRange[] | null; listed: number })[] | null;
};

/** A dashboard alert; `id` only on stored (acknowledgeable) malicious alerts. `link` is an app path. */
export type SecurityAlert = {
  id?: number;
  kind: "malicious" | "intel" | "circuit" | "scanner";
  severity: "critical" | "warning";
  title: string;
  details: Record<string, unknown> | null;
  created_at: string | null;
  link: string;
};

/** Finding counts by severity; `components` = components with at least one finding. */
export type RiskCounts = {
  critical: number;
  high: number;
  medium: number;
  low: number;
  unknown: number;
  malicious: number;
  components: number;
};

/** `component` is `<format>:<namespace/>name@version`. */
export type BlockEntry = { ts: string; actor: string; repository: string; component: string; reasons: string[] | null };

/** GET /overview (S2). */
export type Overview = {
  alerts: SecurityAlert[] | null;
  intel: { ecosystem: string; status: IntelStatus; loaded_at: string | null }[] | null;
  risk: RiskCounts;
  recent_blocks: BlockEntry[] | null;
};

/** Worst severity of a stored component; MALICIOUS when any finding is malicious. */
export type FindingSeverity = "MALICIOUS" | "CRITICAL" | "HIGH" | "MEDIUM" | "LOW" | "UNKNOWN";

/** GET /risk (S8): one hosted or proxy repository; `components` = stored, `affected` = with findings. */
export type RepoRisk = Omit<RiskCounts, "components"> & {
  repository: string;
  format: Format;
  components: number;
  affected: number;
  top: { namespace: string; name: string; version: string; severity: FindingSeverity; advisories: number }[] | null;
};

/** GET /malware-exposure (S9): one malicious finding with its latest downloads. */
export type Exposure = {
  advisory_id: string;
  summary: string;
  repository: string;
  format: Format;
  namespace: string;
  name: string;
  version: string;
  first_seen: string;
  quarantined: boolean;
  downloads: number;
  last_download: string | null;
  downloaders: { user: string; client_ip: string; ts: string }[] | null;
};

export type UserStatus = "active" | "disabled";

/**
 * GET /users (S13): `source` is "local" for users with a password here, else the
 * sign-in provider's type, and `provider` its name. `roles` includes `managed_roles`:
 * those the provider's mapping grants, which only the provider changes (spec 025).
 */
export type User = {
  username: string;
  source: string;
  provider: string | null;
  email: string;
  status: UserStatus;
  roles: string[];
  managed_roles: string[];
  created_at: string;
  last_login_at: string | null;
};

/** POST /users sends every key; PUT /users/{username} only email, status and roles. */
export type UserInput = { username?: string; password?: string; email: string; status: UserStatus; roles: string[] };

/** A role; `children` and `privileges` are names. */
export type Role = { name: string; description: string; children: string[]; privileges: string[]; builtin: boolean };

export type RoleBody = Pick<Role, "name" | "description" | "children" | "privileges">;

export type PrivilegeType = "repo" | "repo-admin" | "system" | "wildcard";

/** A privilege; only the attributes of its type are set. */
export type Privilege = {
  name: string;
  type: PrivilegeType;
  description: string;
  repo?: string;
  format?: string;
  area?: string;
  actions?: string[];
  /** repo only: request path patterns the privilege is limited to; absent = whole repository. */
  paths?: string[];
  /** repo only: shared content scopes whose patterns add to paths (spec 037). */
  scopes?: string[];
  pattern?: string;
  builtin: boolean;
};

/** A named set of path patterns that repo privileges reference (spec 037). */
/** GET /signing-keys (spec 041); `private_pem` only on create, to import a key. */
export type SigningKey = {
  name: string;
  kind: "rsa" | "openpgp";
  fingerprint: string;
  public_pem: string;
  created_at: string;
  repositories: string[];
};

export type ContentScope = {
  name: string;
  description: string;
  paths: string[];
  /** Read only: privileges that reference the scope. */
  privileges?: string[];
};

export type PrivilegeBody = Omit<Privilege, "builtin">;

/** A cleanup policy (spec 023); unset criteria are null, at least one is set. */
export type CleanupPolicy = {
  name: string;
  format: Format;
  description: string;
  last_downloaded_days: number | null;
  published_days: number | null;
  path_regex: string | null;
  /** Only pre-releases or only releases; not for docker (spec 036). */
  release_type: "prerelease" | "release" | null;
  /** Keep the N newest versions of each name. */
  retain: number | null;
  /** Components with a path matching are kept. */
  keep_regex: string | null;
  repositories: string[];
};

/** What a policy would remove from one repository now; `sample` holds the first 20 components. */
export type CleanupPreview = {
  components: number;
  bytes: number;
  sample: { namespace: string; name: string; version: string; created_at: string; last_downloaded: string | null }[] | null;
};

export type GroupMapping = { group: string; roles: string[] };

export type ProviderType = "ldap" | "oidc" | "saml";

/** GET /auth/methods (public): a browser sign-in button; `start` is the path to navigate to. */
export type AuthMethod = { name: string; type: "oidc" | "saml"; display_name: string; start: string };

/**
 * A sign-in provider (spec 025). PUT replaces everything but name and type.
 * Config secrets are write-only: responses give `<key>_set` instead, and an
 * empty or missing secret keeps the stored one.
 */
export type AuthProvider = {
  name: string;
  type: ProviderType;
  enabled: boolean;
  position: number;
  config: Record<string, string | number | boolean>;
  default_roles: string[];
  mappings: GroupMapping[];
  /** Users who signed in through it; read-only. */
  users: number;
};

export type AuthProviderBody = Omit<AuthProvider, "users">;

/** POST /auth-providers/{name}/test runs on the stored settings; HTTP 200 even when `ok` is false. */
export type ProviderTest = {
  ok: boolean;
  steps: { step: string; ok: boolean; detail: string }[];
  user?: { dn: string; email: string; groups: string[]; roles: string[] };
};

/** PUT /settings/scanner: registry references `<registry>/<repository>:<tag>` of the scanner databases. */
/** Spec 053. */
export type RetentionSettings = { download_log_months: number };
export type ScannerSettings = { db_repository: string; java_db_repository: string };

/** A downloaded scanner database's metadata; null when not downloaded. */
export type ScannerDB = {
  Version: number;
  UpdatedAt: string | null;
  NextUpdate: string | null;
  DownloadedAt: string | null;
} | null;

/** GET /settings/scanner (spec 031). */
export type ScannerStatus = ScannerSettings & {
  trivy: { path: string; version: string; error?: string };
  db: ScannerDB;
  java_db: ScannerDB;
  last_sync: { at: string | null; status: "" | "ok" | "failed"; error?: string; digests?: Record<string, string> | null };
};


/** GET/PUT /settings/outbound; `password` is write-only (empty keeps the stored one). */
export type Outbound = {
  proxy_url: string;
  no_proxy: string[] | null;
  username?: string;
  password?: string;
  password_set?: boolean;
  ca_pem?: string;
};

/** Mail server for e-mail notifications (spec 038); empty host: e-mail off. */
export type SMTPSettings = {
  host: string;
  port: number;
  tls: "starttls" | "tls" | "none";
  username: string;
  password?: string;
  password_set?: boolean;
  from: string;
};

export type NotificationDelivery = {
  id: number;
  event: string;
  status: "pending" | "delivered" | "failed";
  attempts: number;
  last_status?: number;
  last_error?: string;
  created_at: string;
  delivered_at?: string;
  next_attempt_at: string;
};

/** A webhook or an e-mail list subscribed to event patterns (spec 038). */
export type NotificationChannel = {
  name: string;
  kind: "webhook" | "email";
  enabled: boolean;
  url: string;
  /** Write-only. */
  secret?: string;
  secret_set?: boolean;
  recipients: string[] | null;
  events: string[];
  last_delivery?: NotificationDelivery;
};

export type NotificationTest = { ok: boolean; status?: number; error?: string; duration_ms?: number };

export type JobStatus = "queued" | "running" | "succeeded" | "failed" | "cancelled";

/** GET /tasks: a scheduled task (5-field cron, server time) with its newest job. */
export type Task = {
  name: string;
  type: string;
  schedule: string;
  enabled: boolean;
  next_run_at: string | null;
  last: { id: number; status: JobStatus; finished_at: string | null } | null;
};

/** GET /jobs; `task` is null for jobs queued without a task; `log` only from /jobs/{id}. */
export type Job = {
  id: number;
  task: string | null;
  type: string;
  status: JobStatus;
  run_at: string;
  started_at: string | null;
  finished_at: string | null;
  error: string | null;
  log?: string;
};

/** GET /audit: newest first. */
export type AuditEntry = {
  id: number;
  ts: string;
  actor: string;
  client_ip: string;
  action: string;
  target_type: string;
  target_id: string;
  details: unknown;
};

export type Facet = { value: string; count: number };

export type SearchItem = {
  repository: string;
  format: string;
  namespace: string;
  name: string;
  version: string;
  created_at: string;
  last_downloaded: string | null;
};

/** The first visible file of a sha256 query; namespace and name are empty for a file outside a component. */
export type FoundFile = { repository: string; path: string; size: number; namespace: string; name: string; version: string };

/** GET /search. */
export type SearchResult = {
  total: number;
  items: SearchItem[] | null;
  facets: { format?: Facet[] | null; repository?: Facet[] | null };
  file?: FoundFile;
};

export type TreeLevel = "namespace" | "name" | "version" | "file";

/** One child from GET /repositories/{name}/tree; `count` = children below, `repository` = member holding a version or file. */
export type TreeNode = {
  level: TreeLevel;
  label: string;
  namespace: string;
  name?: string;
  version?: string;
  path?: string;
  size?: number;
  count: number;
  repository?: string;
  /** A version: the decision a client gets for it (spec 070). */
  action?: Decision;
};

export type TreePage = { total: number; nodes: TreeNode[] | null };

/** GET /repositories/{name}/node: folder counts; a version adds downloads; a file its own fields. */
export type NodeDetail = {
  level: string;
  repository?: string;
  names: number;
  versions: number;
  files: number;
  bytes: number;
  created_at?: string;
  downloads_7d: number;
  downloads_30d: number;
  downloads: number;
  last_downloaded?: string;
  path?: string;
  size?: number;
  content_type?: string;
  sha256?: string;
  blob_store?: string;
  /** A file: when its content was first written to the blob store, and when the same content was last written there again. */
  blob_created?: string;
  blob_touched?: string;
  recent?: { ts: string; user: string; client_ip: string }[] | null;
  /** A file: downloads of each of the last 30 days, oldest first, today last (spec 069). */
  daily?: number[];
  /** A proxy's file: when the upstream last confirmed it, and the validators it was stored with. */
  last_verified?: string;
  upstream_etag?: string;
  upstream_modified?: string;
  /** This caller may delete the file. */
  can_delete?: boolean;
};
