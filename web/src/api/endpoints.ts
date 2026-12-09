import { api, upload } from "./client";
import type {
  AuditEntry,
  AuthMethod,
  AuthProvider,
  AuthProviderBody,
  BlobStore,
  BlobStoreBody,
  CheckResult,
  CleanupPolicy,
  CleanupPreview,
  ComponentView,
  ExceptionBody,
  ImageReport,
  Exposure,
  IntelSnapshot,
  IntelSource,
  IntelSourceBody,
  Job,
  Me,
  MoveProgress,
  NodeDetail,
  Outbound,
  Overview,
  PolicyException,
  PolicyRule,
  ContentScope,
  SigningKey,
  NotificationChannel,
  NotificationDelivery,
  NotificationTest,
  SMTPSettings,
  Privilege,
  PrivilegeBody,
  ProviderTest,
  RepoRisk,
  Repository,
  RetentionSettings,
  Role,
  RoleBody,
  RuleBody,
  ScannerSettings,
  ScannerStatus,
  SearchResult,
  Task,
  Token,
  TreePage,
  User,
  UserInput,
  Whitelist,
} from "./types";

const repo = (name: string) => `/api/v1/repositories/${encodeURIComponent(name)}`;
const intel = (name: string) => `/api/v1/intel/sources/${encodeURIComponent(name)}`;

export const getMe = () => api<Me>("GET", "/api/v1/me");
export const signIn = (username: string, password: string) =>
  api("POST", "/api/v1/session", { username, password });
export const signOut = () => api("DELETE", "/api/v1/session");
/** Public: the sign-in page's provider buttons. */
export const getAuthMethods = () => api<{ providers: AuthMethod[] | null }>("GET", "/api/v1/auth/methods");
export const changePassword = (current: string, next: string) =>
  api("PUT", "/api/v1/me/password", { current, new: next });

export const listTokens = () => api<Token[]>("GET", "/api/v1/me/tokens");
export const createToken = (name: string, expires_days: number) =>
  api<{ id: number; token: string }>("POST", "/api/v1/me/tokens", { name, expires_days });
export const revokeToken = (id: number) => api("DELETE", `/api/v1/me/tokens/${id}`);

export const listRepos = () => api<Repository[]>("GET", "/api/v1/repositories");
export const getRepo = (name: string) => api<Repository>("GET", repo(name));
export const createRepo = (body: Repository) => api<Repository>("POST", "/api/v1/repositories", body);
export const updateRepo = (name: string, body: Repository) => api<Repository>("PUT", repo(name), body);
export const deleteRepo = (name: string) => api("DELETE", repo(name));
export const setRepoStatus = (name: string, status: "active" | "offline") =>
  api("PUT", `${repo(name)}/status`, { status });
/** Spec 050: proxy, or every proxy behind a group; 409 hosted. */
export const invalidateCache = (name: string) => api<{ proxies: string[] }>("POST", `${repo(name)}/invalidate-cache`);
/** Spec 050: queues job repo-rebuild-metadata (202); 409 group or a format without an index. */
/** checkContent (hosted, spec 052): also drop entries whose stored file lost its content. */
export const rebuildMetadata = (name: string, checkContent = false) =>
  api<{ id: number; type: string; check_content: boolean }>("POST", `${repo(name)}/rebuild-metadata`, { check_content: checkContent });
export const getMove = (name: string) => api<MoveProgress>("GET", `${repo(name)}/move`);
/** Again with the same target while moving: resumes (queues a new job). 404 unknown store; 409 group, same store or moving elsewhere. */
export const startMove = (name: string, blobStore: string) =>
  api<MoveProgress>("POST", `${repo(name)}/move`, { blob_store: blobStore });

const cleanup = (name: string) => `/api/v1/cleanup-policies/${encodeURIComponent(name)}`;
export const listCleanup = () => api<CleanupPolicy[] | null>("GET", "/api/v1/cleanup-policies");
/** 422 field errors (criteria, path_regex, repositories, ...); 409 duplicate name. */
export const createCleanup = (body: CleanupPolicy) => api<CleanupPolicy>("POST", "/api/v1/cleanup-policies", body);
/** Name and format are kept. */
export const updateCleanup = (name: string, body: CleanupPolicy) => api<CleanupPolicy>("PUT", cleanup(name), body);
export const deleteCleanup = (name: string) => api("DELETE", cleanup(name));
export const previewCleanup = (name: string, repository: string) =>
  api<CleanupPreview>("GET", `${cleanup(name)}/preview?${new URLSearchParams({ repository })}`);

export const listBlobStores = () => api<BlobStore[]>("GET", "/api/v1/blob-stores");
export const createBlobStore = (body: BlobStoreBody) => api<BlobStore>("POST", "/api/v1/blob-stores", body);
/** 409 while a repository uses the store or it still holds blobs. */
export const deleteBlobStore = (name: string) => api("DELETE", `/api/v1/blob-stores/${encodeURIComponent(name)}`);

export const listIntelSources = () => api<IntelSource[]>("GET", "/api/v1/intel/sources");
export const updateIntelSource = (name: string, body: IntelSourceBody) =>
  api<IntelSource | undefined>("PUT", intel(name), body);
/** 202: the sync job runs in the background. */
/** Spec 047: switches apply to the ecosystem in every source. */
export const setIntelEcosystem = (ecosystem: string, enabled: boolean) =>
  api("PUT", `/api/v1/intel/ecosystems/${encodeURIComponent(ecosystem)}`, { enabled });
export const purgeIntelEcosystem = (ecosystem: string) =>
  api("DELETE", `/api/v1/intel/ecosystems/${encodeURIComponent(ecosystem)}/data`);
export const syncIntel = (name: string, ecosystem: string) => api("POST", `${intel(name)}/sync`, { ecosystem });
/** Loads synchronously: resolves once the server has loaded the file. */
export const importIntel = (name: string, ecosystem: string, file: Blob, onProgress: (f: number) => void) =>
  upload<IntelSnapshot | undefined>(
    `${intel(name)}/import?ecosystem=${encodeURIComponent(ecosystem)}`,
    file,
    "application/zip",
    onProgress,
  );

/** A coordinate as query parameters (empty values dropped). */
const query = (q: Record<string, string>) =>
  new URLSearchParams(Object.entries(q).filter(([, v]) => v)).toString();

export const listRules = () => api<PolicyRule[] | null>("GET", "/api/v1/policy/rules");
export const createRule = (body: RuleBody) => api<PolicyRule>("POST", "/api/v1/policy/rules", body);
export const updateRule = (id: number, body: RuleBody) => api<PolicyRule>("PUT", `/api/v1/policy/rules/${id}`, body);
export const deleteRule = (id: number) => api("DELETE", `/api/v1/policy/rules/${id}`);

export const listExceptions = (expired: boolean) =>
  api<PolicyException[] | null>("GET", `/api/v1/policy/exceptions?expired=${expired}`);
export const createException = (body: ExceptionBody) =>
  api<PolicyException>("POST", "/api/v1/policy/exceptions", body);
export const deleteException = (id: number) => api("DELETE", `/api/v1/policy/exceptions/${id}`);

export const getWhitelist = (name: string) => api<Whitelist>("GET", `${repo(name)}/whitelist`);
export const putWhitelist = (name: string, body: Whitelist) => api<Whitelist>("PUT", `${repo(name)}/whitelist`, body);

export const checkPolicy = (q: { repository: string; namespace: string; name: string; version: string }) =>
  api<CheckResult>("GET", `/api/v1/policy/check?${query(q)}`);
export const getComponent = (name: string, namespace: string, component: string) =>
  api<ComponentView>("GET", `${repo(name)}/components?${query({ namespace, name: component })}`);
/** A Docker tag or digest's scans; queues a scan for images without one. */
export const getImageScans = (name: string, image: string, ref: string) =>
  api<ImageReport>("GET", `${repo(name)}/image-scans?${query({ image, ref })}`);
/** 202: queued. `name` must be the hosted or proxy repository holding the image (the report's `repository`). */
export const rescanImage = (name: string, digest: string) =>
  api("POST", `${repo(name)}/image-scans/${encodeURIComponent(digest)}`);

export const getOverview = () => api<Overview>("GET", "/api/v1/overview");
/** 404 when the alert is unknown or already acknowledged. */
export const ackAlert = (id: number) => api("POST", `/api/v1/alerts/${id}/ack`);
export const getRisk = () => api<RepoRisk[] | null>("GET", "/api/v1/risk");
export const getMalwareExposure = () => api<Exposure[] | null>("GET", "/api/v1/malware-exposure");

const user = (name: string) => `/api/v1/users/${encodeURIComponent(name)}`;
const role = (name: string) => `/api/v1/roles/${encodeURIComponent(name)}`;
const privilege = (name: string) => `/api/v1/privileges/${encodeURIComponent(name)}`;

export const listUsers = (q: string) => api<User[] | null>("GET", `/api/v1/users?${new URLSearchParams({ q })}`);
export const createUser = (body: UserInput) => api<User>("POST", "/api/v1/users", body);
export const updateUser = (name: string, body: UserInput) => api<User>("PUT", user(name), body);
/** Ends the user's sessions. */
export const resetPassword = (name: string, password: string) => api("PUT", `${user(name)}/password`, { password });
export const deleteUser = (name: string) => api("DELETE", user(name));

export const listRoles = () => api<Role[] | null>("GET", "/api/v1/roles");
export const createRole = (body: RoleBody) => api<Role>("POST", "/api/v1/roles", body);
export const updateRole = (name: string, body: RoleBody) => api<Role>("PUT", role(name), body);
export const deleteRole = (name: string) => api("DELETE", role(name));

export const listPrivileges = () => api<Privilege[] | null>("GET", "/api/v1/privileges");
export const createPrivilege = (body: PrivilegeBody) => api<Privilege>("POST", "/api/v1/privileges", body);
export const updatePrivilege = (name: string, body: PrivilegeBody) => api<Privilege>("PUT", privilege(name), body);
export const deletePrivilege = (name: string) => api("DELETE", privilege(name));
const scope = (name: string) => `/api/v1/content-scopes/${encodeURIComponent(name)}`;
export const listScopes = () => api<ContentScope[] | null>("GET", "/api/v1/content-scopes");
export const createScope = (body: ContentScope) => api<ContentScope>("POST", "/api/v1/content-scopes", body);
export const updateScope = (name: string, body: ContentScope) => api<ContentScope>("PUT", scope(name), body);
export const deleteScope = (name: string) => api("DELETE", scope(name));

export const listSigningKeys = () => api<SigningKey[] | null>("GET", "/api/v1/signing-keys");
export const createSigningKey = (body: { name: string; kind: SigningKey["kind"]; private_pem?: string }) =>
  api<SigningKey>("POST", "/api/v1/signing-keys", body);
export const deleteSigningKey = (name: string) => api("DELETE", `/api/v1/signing-keys/${encodeURIComponent(name)}`);

export const getOutbound = () => api<Outbound>("GET", "/api/v1/settings/outbound");
export const putOutbound = (body: Outbound) => api<Outbound>("PUT", "/api/v1/settings/outbound", body);
export const getSMTP = () => api<SMTPSettings>("GET", "/api/v1/settings/smtp");
export const putSMTP = (body: SMTPSettings) => api<SMTPSettings>("PUT", "/api/v1/settings/smtp", body);
export const testSMTP = (to: string) => api<NotificationTest>("POST", "/api/v1/settings/smtp/test", { to });
const channel = (name: string) => `/api/v1/notification-channels/${encodeURIComponent(name)}`;
export const listChannels = () => api<NotificationChannel[] | null>("GET", "/api/v1/notification-channels");
export const createChannel = (body: NotificationChannel) => api<NotificationChannel>("POST", "/api/v1/notification-channels", body);
export const updateChannel = (name: string, body: NotificationChannel) => api<NotificationChannel>("PUT", channel(name), body);
export const deleteChannel = (name: string) => api("DELETE", channel(name));
export const testChannel = (name: string) => api<NotificationTest>("POST", `${channel(name)}/test`);
export const channelDeliveries = (name: string) => api<NotificationDelivery[] | null>("GET", `${channel(name)}/deliveries`);
export const getScanner = () => api<ScannerStatus>("GET", "/api/v1/settings/scanner");
export const putScanner = (body: ScannerSettings) => api<ScannerStatus>("PUT", "/api/v1/settings/scanner", body);
/** Spec 053: months of download history kept besides the current one; 0 keeps everything. */
export const getRetention = () => api<RetentionSettings>("GET", "/api/v1/settings/retention");
export const putRetention = (body: RetentionSettings) => api<RetentionSettings>("PUT", "/api/v1/settings/retention", body);

const provider = (name: string) => `/api/v1/auth-providers/${encodeURIComponent(name)}`;

export const listProviders = () => api<AuthProvider[] | null>("GET", "/api/v1/auth-providers");
export const createProvider = (body: AuthProviderBody) => api<AuthProvider>("POST", "/api/v1/auth-providers", body);
export const updateProvider = (name: string, body: AuthProviderBody) => api<AuthProvider>("PUT", provider(name), body);
/** 409 while users who signed in through it exist. */
export const deleteProvider = (name: string) => api("DELETE", provider(name));
/** Empty username: connection only. The password is sent once and never kept. */
export const testProvider = (name: string, username: string, password: string) =>
  api<ProviderTest>("POST", `${provider(name)}/test`, { username, password });

export const listTasks =() => api<Task[] | null>("GET", "/api/v1/tasks");
/** 202 {id}; 409 when a job of the task is already queued or running. */
export const runTask = (name: string) => api<{ id: number }>("POST", `/api/v1/tasks/${encodeURIComponent(name)}/run`);
export const updateTask = (name: string, body: { schedule: string; enabled: boolean }) =>
  api<void>("PUT", `/api/v1/tasks/${encodeURIComponent(name)}`, body);
export const cancelJob = (id: number) => api<void>("POST", `/api/v1/jobs/${id}/cancel`);
/** Newest first; `q` is searched by the server; `before` is a job id cursor ("" = newest). */
export const listJobs = (q: { task: string; status: string; q?: string; before: string; limit: string }) =>
  api<Job[] | null>("GET", `/api/v1/jobs?${query(q)}`);
export const getJob = (id: number) => api<Job>("GET", `/api/v1/jobs/${id}`);

/** Newest first; `action` is a prefix, `from`/`to` RFC 3339, `before` an entry id cursor. */
export const listAuditActions = () => api<string[]>("GET", "/api/v1/audit/actions");
export const listAudit = (q: Record<"actor" | "action" | "target" | "from" | "to" | "before" | "limit", string>) =>
  api<AuditEntry[] | null>("GET", `/api/v1/audit?${query(q)}`);

export const getOpenAPI = () => api<unknown>("GET", "/api/v1/openapi.json");

export const search = (q: { q: string; format: string; repository: string; offset: string }) =>
  api<SearchResult>("GET", `/api/v1/search?${query(q)}`);
/** Children of a node: no coordinate = root; empty values are dropped (a name implies its namespace level). */
export const getTree = (name: string, q: Record<string, string>) => api<TreePage>("GET", `${repo(name)}/tree?${query(q)}`);
export const getNode = (name: string, q: Record<string, string>) => api<NodeDetail>("GET", `${repo(name)}/node?${query(q)}`);
/** One stored file of a proxy's cache or of a hosted raw repository (spec 069). */
export const deleteFile = (name: string, path: string) => api("DELETE", `${repo(name)}/files?${query({ path })}`);
