// Package api serves the /api/v1 admin routes (blob stores, repositories,
// settings) and the OpenAPI document (specs 009, 010).
package api

import (
	_ "embed"
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

	"rsg/internal/platform/db"
	"rsg/internal/platform/httpjson"
	"rsg/internal/platform/notify"
	"rsg/internal/platform/retention"
	"rsg/internal/platform/server"
	"rsg/internal/repository/cleanup"
	"rsg/internal/repository/format/docker"
	"rsg/internal/repository/maintain"
	"rsg/internal/repository/move"
	"rsg/internal/repository/repo"
	"rsg/internal/repository/upstream"
	"rsg/internal/security/access"
	"rsg/internal/security/auth"
	"rsg/internal/security/authz"
	"rsg/internal/security/external"
	"rsg/internal/security/secret"
	"rsg/internal/security/signing"
	"rsg/internal/storage/blob"
	"rsg/internal/supplychain/findings"
	"rsg/internal/supplychain/intel"
	"rsg/internal/supplychain/policy"
	"rsg/internal/supplychain/scanner"
)

//go:embed openapi.json
var openapi []byte

// Deps are the services the API calls.
type Deps struct {
	Log      *slog.Logger
	Pool     *pgxpool.Pool
	Box      *secret.Box
	Auth     *auth.Service
	Blobs    *blob.Manager
	Repos    *repo.Store
	Fetcher  *upstream.Fetcher
	Intel    *intel.Service
	Policy   *policy.Engine
	Findings *findings.Service
	Access   *access.Service
	Cleanup  *cleanup.Store
	External *external.Service
	Mover    *move.Mover
	Maintain *maintain.Service
	// Retention of download history (spec 053).
	Retention *retention.Store
	Registry  *docker.Module // image scans (spec 030)
	Scanner   *scanner.Scanner
	Notify    *notify.Service
	Keys      *signing.Store
}

type API struct {
	log       *slog.Logger
	pool      *pgxpool.Pool
	box       *secret.Box
	auth      *auth.Service
	blobs     *blob.Manager
	repos     *repo.Store
	fetcher   *upstream.Fetcher
	intel     *intel.Service
	policy    *policy.Engine
	findings  *findings.Service
	access    *access.Service
	cleanup   *cleanup.Store
	external  *external.Service
	mover     *move.Mover
	maintain  *maintain.Service
	retention *retention.Store
	registry  *docker.Module
	scanner   *scanner.Scanner
	notify    *notify.Service
	keys      *signing.Store
}

func New(d Deps) *API {
	return &API{log: d.Log, pool: d.Pool, box: d.Box, auth: d.Auth, blobs: d.Blobs, repos: d.Repos, fetcher: d.Fetcher, intel: d.Intel, policy: d.Policy, findings: d.Findings, access: d.Access, cleanup: d.Cleanup, external: d.External, mover: d.Mover, maintain: d.Maintain, retention: d.Retention, registry: d.Registry, scanner: d.Scanner, notify: d.Notify, keys: d.Keys}
}

func (a *API) Routes(mux server.Mux) {
	h := func(f http.HandlerFunc) http.Handler { return a.auth.API(f) }
	mux.Handle("GET /api/v1/openapi.json", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(openapi)
	}))
	mux.Handle("GET /api/v1/blob-stores", h(a.listStores))
	mux.Handle("POST /api/v1/blob-stores", h(a.createStore))
	mux.Handle("GET /api/v1/blob-stores/{name}", h(a.getStore))
	mux.Handle("DELETE /api/v1/blob-stores/{name}", h(a.deleteStore))
	mux.Handle("GET /api/v1/repositories", h(a.listRepos))
	mux.Handle("POST /api/v1/repositories", h(a.createRepo))
	mux.Handle("GET /api/v1/repositories/{name}", h(a.getRepo))
	mux.Handle("PUT /api/v1/repositories/{name}", h(a.updateRepo))
	mux.Handle("DELETE /api/v1/repositories/{name}", h(a.deleteRepo))
	mux.Handle("PUT /api/v1/repositories/{name}/status", h(a.setRepoStatus))
	mux.Handle("GET /api/v1/repositories/{name}/move", h(a.moveProgress))
	mux.Handle("POST /api/v1/repositories/{name}/move", h(a.moveRepo))
	mux.Handle("POST /api/v1/repositories/{name}/invalidate-cache", h(a.invalidateCache))
	mux.Handle("POST /api/v1/repositories/{name}/rebuild-metadata", h(a.rebuildMetadata))
	mux.Handle("GET /api/v1/settings/outbound", h(a.getOutbound))
	mux.Handle("PUT /api/v1/settings/outbound", h(a.putOutbound))
	mux.Handle("GET /api/v1/settings/smtp", h(a.getSMTP))
	mux.Handle("PUT /api/v1/settings/smtp", h(a.putSMTP))
	mux.Handle("POST /api/v1/settings/smtp/test", h(a.testSMTP))
	mux.Handle("GET /api/v1/notification-channels", h(a.listChannels))
	mux.Handle("POST /api/v1/notification-channels", h(a.saveChannel))
	mux.Handle("GET /api/v1/notification-channels/{name}", h(a.getChannel))
	mux.Handle("PUT /api/v1/notification-channels/{name}", h(a.saveChannel))
	mux.Handle("DELETE /api/v1/notification-channels/{name}", h(a.deleteChannel))
	mux.Handle("POST /api/v1/notification-channels/{name}/test", h(a.testChannel))
	mux.Handle("GET /api/v1/notification-channels/{name}/deliveries", h(a.channelDeliveries))
	mux.Handle("GET /api/v1/settings/retention", h(a.getRetention))
	mux.Handle("PUT /api/v1/settings/retention", h(a.putRetention))
	mux.Handle("GET /api/v1/settings/scanner", h(a.getScanner))
	mux.Handle("PUT /api/v1/settings/scanner", h(a.putScanner))
	mux.Handle("GET /api/v1/intel/sources", h(a.listIntelSources))
	mux.Handle("PUT /api/v1/intel/sources/{name}", h(a.updateIntelSource))
	mux.Handle("POST /api/v1/intel/sources/{name}/sync", h(a.syncIntelSource))
	mux.Handle("POST /api/v1/intel/sources/{name}/import", h(a.importIntel))
	mux.Handle("GET /api/v1/intel/lookup", h(a.intelLookup))
	mux.Handle("PUT /api/v1/intel/ecosystems/{ecosystem}", h(a.setIntelEcosystem))
	mux.Handle("DELETE /api/v1/intel/ecosystems/{ecosystem}/data", h(a.purgeIntelEcosystem))
	mux.Handle("GET /api/v1/policy/rules", h(a.listRules))
	mux.Handle("POST /api/v1/policy/rules", h(a.saveRule))
	mux.Handle("PUT /api/v1/policy/rules/{id}", h(a.saveRule))
	mux.Handle("DELETE /api/v1/policy/rules/{id}", h(a.deleteRule))
	mux.Handle("GET /api/v1/policy/exceptions", h(a.listExceptions))
	mux.Handle("POST /api/v1/policy/exceptions", h(a.createException))
	mux.Handle("DELETE /api/v1/policy/exceptions/{id}", h(a.deleteException))
	mux.Handle("GET /api/v1/policy/check", h(a.checkVersion))
	mux.Handle("GET /api/v1/repositories/{name}/whitelist", h(a.getWhitelist))
	mux.Handle("PUT /api/v1/repositories/{name}/whitelist", h(a.putWhitelist))
	mux.Handle("GET /api/v1/repositories/{name}/components", h(a.components))
	mux.Handle("GET /api/v1/repositories/{name}/image-scans", h(a.imageScans))
	mux.Handle("POST /api/v1/repositories/{name}/image-scans/{digest}", h(a.rescanImage))
	mux.Handle("GET /api/v1/overview", h(a.overview))
	mux.Handle("GET /api/v1/risk", h(a.risk))
	mux.Handle("GET /api/v1/malware-exposure", h(a.malwareExposure))
	mux.Handle("POST /api/v1/alerts/{id}/ack", h(a.ackAlert))
	mux.Handle("GET /api/v1/users", h(a.listUsers))
	mux.Handle("POST /api/v1/users", h(a.createUser))
	mux.Handle("GET /api/v1/users/{username}", h(a.getUser))
	mux.Handle("PUT /api/v1/users/{username}", h(a.updateUser))
	mux.Handle("DELETE /api/v1/users/{username}", h(a.deleteUser))
	mux.Handle("PUT /api/v1/users/{username}/password", h(a.setUserPassword))
	mux.Handle("GET /api/v1/roles", h(a.listRoles))
	mux.Handle("POST /api/v1/roles", h(a.createRole))
	mux.Handle("GET /api/v1/roles/{name}", h(a.getRole))
	mux.Handle("PUT /api/v1/roles/{name}", h(a.updateRole))
	mux.Handle("DELETE /api/v1/roles/{name}", h(a.deleteRole))
	mux.Handle("GET /api/v1/privileges", h(a.listPrivileges))
	mux.Handle("POST /api/v1/privileges", h(a.createPrivilege))
	mux.Handle("GET /api/v1/privileges/{name}", h(a.getPrivilege))
	mux.Handle("PUT /api/v1/privileges/{name}", h(a.updatePrivilege))
	mux.Handle("DELETE /api/v1/privileges/{name}", h(a.deletePrivilege))
	mux.Handle("GET /api/v1/content-scopes", h(a.listScopes))
	mux.Handle("POST /api/v1/content-scopes", h(a.saveScope))
	mux.Handle("GET /api/v1/content-scopes/{name}", h(a.getScope))
	mux.Handle("PUT /api/v1/content-scopes/{name}", h(a.saveScope))
	mux.Handle("DELETE /api/v1/content-scopes/{name}", h(a.deleteScope))
	mux.Handle("GET /api/v1/signing-keys", h(a.listKeys))
	mux.Handle("POST /api/v1/signing-keys", h(a.createKey))
	mux.Handle("GET /api/v1/signing-keys/{name}", h(a.getKey))
	mux.Handle("DELETE /api/v1/signing-keys/{name}", h(a.deleteKey))
	mux.Handle("GET /api/v1/tasks", h(a.listTasks))
	mux.Handle("PUT /api/v1/tasks/{name}", h(a.updateTask))
	mux.Handle("POST /api/v1/tasks/{name}/run", h(a.runTask))
	mux.Handle("GET /api/v1/jobs", h(a.listJobs))
	mux.Handle("GET /api/v1/jobs/{id}", h(a.getJob))
	mux.Handle("POST /api/v1/jobs/{id}/cancel", h(a.cancelJob))
	mux.Handle("GET /api/v1/audit", h(a.listAudit))
	mux.Handle("GET /api/v1/audit/actions", h(a.listAuditActions))
	mux.Handle("GET /api/v1/search", h(a.search))
	mux.Handle("GET /api/v1/repositories/{name}/tree", h(a.tree))
	mux.Handle("GET /api/v1/repositories/{name}/node", h(a.node))
	mux.Handle("DELETE /api/v1/repositories/{name}/files", h(a.deleteFile))
	mux.Handle("GET /api/v1/auth/methods", h(a.listMethods))
	mux.Handle("GET /api/v1/auth/oidc/{name}/start", h(a.oidcStart))
	mux.Handle("GET /api/v1/auth/oidc/{name}/callback", h(a.oidcCallback))
	mux.Handle("GET /api/v1/auth/saml/{name}/start", h(a.samlStart))
	mux.Handle("POST /api/v1/auth/saml/{name}/acs", http.HandlerFunc(a.samlACS))
	mux.Handle("GET /api/v1/auth/saml/{name}/metadata", http.HandlerFunc(a.samlMetadata))
	mux.Handle("GET /api/v1/auth-providers", h(a.listProviders))
	mux.Handle("POST /api/v1/auth-providers", h(a.saveProvider))
	mux.Handle("GET /api/v1/auth-providers/{name}", h(a.getProvider))
	mux.Handle("PUT /api/v1/auth-providers/{name}", h(a.saveProvider))
	mux.Handle("DELETE /api/v1/auth-providers/{name}", h(a.deleteProvider))
	mux.Handle("POST /api/v1/auth-providers/{name}/test", h(a.testProvider))
	mux.Handle("GET /api/v1/cleanup-policies", h(a.listCleanup))
	mux.Handle("POST /api/v1/cleanup-policies", h(a.saveCleanup))
	mux.Handle("GET /api/v1/cleanup-policies/{name}", h(a.getCleanup))
	mux.Handle("PUT /api/v1/cleanup-policies/{name}", h(a.saveCleanup))
	mux.Handle("DELETE /api/v1/cleanup-policies/{name}", h(a.deleteCleanup))
	mux.Handle("GET /api/v1/cleanup-policies/{name}/preview", h(a.previewCleanup))
}

// need writes 401/403 and returns false unless the principal holds perm.
func need(w http.ResponseWriter, r *http.Request, perm authz.Perm) bool {
	p := auth.From(r.Context())
	switch {
	case p == nil:
		httpjson.Error(w, http.StatusUnauthorized, "sign in required", nil)
	case !p.Can(perm):
		httpjson.Error(w, http.StatusForbidden, "missing permission "+perm.String(), nil)
	default:
		return true
	}
	return false
}

func (a *API) internal(w http.ResponseWriter, r *http.Request, err error) {
	a.log.ErrorContext(r.Context(), "api request failed", "path", r.URL.Path, "err", err)
	httpjson.Error(w, db.Status(err), "internal error", nil)
}

func sysPerm(area, action string) authz.Perm {
	return authz.Perm{Type: "system", Area: area, Action: action}
}
