package npm

import (
	"compress/gzip"
	"encoding/json"
	"errors"
	"hash/fnv"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"rsg/internal/platform/httpjson"
	"rsg/internal/repository/format"
	"rsg/internal/security/auth"
	"rsg/internal/supplychain/intel"
)

// Registry endpoints under /-/ (spec 035).

// search answers `npm search`: names the repository holds (hosted and
// cached), the newest stored version of each, sorted by name.
func (m *Module) search(rc *format.RequestContext, w http.ResponseWriter, r *http.Request) {
	ctx, svc := r.Context(), rc.Svc
	q := r.URL.Query()
	size, _ := strconv.Atoi(q.Get("size"))
	if size <= 0 {
		size = 20
	}
	size = min(size, 250)
	from, _ := strconv.Atoi(q.Get("from"))
	leaves, err := svc.Leaves(ctx, rc.Repo)
	if err != nil {
		svc.WriteError(w, r, err)
		return
	}
	ids := make([]int64, len(leaves))
	for i, l := range leaves {
		ids[i] = l.ID
	}
	text := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.TrimSpace(q.Get("text")))
	rows, _ := svc.Pool.Query(ctx, `SELECT full_name, version, created_at, count(*) OVER () FROM (
			SELECT DISTINCT ON (c.namespace, c.name) CASE WHEN c.namespace = '' THEN c.name ELSE c.namespace || '/' || c.name END AS full_name,
				c.version, c.created_at
			FROM component c WHERE c.repo_id = ANY($1)
			ORDER BY c.namespace, c.name, c.created_at DESC) x
		WHERE full_name ILIKE '%' || $2 || '%'
		ORDER BY full_name LIMIT $3 OFFSET $4`, ids, text, size, max(from, 0))
	type pkg struct {
		Name        string         `json:"name"`
		Version     string         `json:"version"`
		Description string         `json:"description"`
		Date        time.Time      `json:"date"`
		Keywords    []string       `json:"keywords"`
		Links       map[string]any `json:"links"`
		Publisher   map[string]any `json:"publisher"`
		Maintainers []any          `json:"maintainers"`
	}
	type object struct {
		Package     pkg            `json:"package"`
		Score       map[string]any `json:"score"`
		SearchScore float64        `json:"searchScore"`
	}
	var total int64
	objects, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (object, error) {
		var o object
		err := row.Scan(&o.Package.Name, &o.Package.Version, &o.Package.Date, &total)
		o.Package.Keywords, o.Package.Links, o.Package.Publisher, o.Package.Maintainers = []string{}, map[string]any{}, map[string]any{}, []any{}
		o.Score = map[string]any{"final": 1, "detail": map[string]float64{"quality": 1, "popularity": 1, "maintenance": 1}}
		o.SearchScore = 1
		return o, err
	})
	if err != nil {
		svc.WriteError(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusOK, map[string]any{"objects": objects, "total": total, "time": time.Now().UTC().Format(time.RFC1123)})
}

// maxAuditBody bounds an audit request (decompressed).
const maxAuditBody = 32 << 20

// auditBulk answers `npm audit` from the gateway's intel: for each package,
// the advisories affecting any of the listed versions.
func (m *Module) auditBulk(rc *format.RequestContext, w http.ResponseWriter, r *http.Request) {
	var body io.Reader = http.MaxBytesReader(w, r.Body, maxAuditBody)
	if r.Header.Get("Content-Encoding") == "gzip" {
		zr, err := gzip.NewReader(body)
		if err != nil {
			httpjson.Error(w, http.StatusBadRequest, "body is not gzip", nil)
			return
		}
		body = io.LimitReader(zr, maxAuditBody)
	}
	var in map[string][]string
	if err := json.NewDecoder(body).Decode(&in); err != nil {
		httpjson.Error(w, http.StatusBadRequest, "body must map package names to versions", nil)
		return
	}
	out := map[string][]map[string]any{}
	if rc.Svc.Advisories == nil {
		httpjson.Write(w, http.StatusOK, out)
		return
	}
	eco := intel.Ecosystem("npm")
	for name, versions := range in {
		advs, err := rc.Svc.Advisories(r.Context(), eco, name)
		if err != nil {
			rc.Svc.WriteError(w, r, err)
			return
		}
		for _, a := range advs {
			if !slices.ContainsFunc(versions, func(v string) bool { return intel.Affects(eco, v, a.Affected) }) {
				continue
			}
			out[name] = append(out[name], auditEntry(a))
		}
	}
	httpjson.Write(w, http.StatusOK, out)
}

var npmSeverity = map[string]string{"LOW": "low", "MEDIUM": "moderate", "HIGH": "high", "CRITICAL": "critical"}

func auditEntry(a intel.PackageAdvisory) map[string]any {
	h := fnv.New32a()
	h.Write([]byte(a.ID))
	sev := npmSeverity[a.Severity]
	switch {
	case a.Kind == "malicious":
		sev = "critical"
	case sev == "":
		sev = "moderate"
	}
	title := a.Summary
	if title == "" {
		title = a.ID
	}
	e := map[string]any{"id": h.Sum32() & 0x7fffffff, "url": "https://osv.dev/vulnerability/" + a.ID, "title": title,
		"severity": sev, "vulnerable_versions": VulnerableRange(a.Affected), "cwe": []string{}}
	if a.CVSS != nil {
		e["cvss"] = map[string]any{"score": *a.CVSS, "vectorString": nil}
	}
	return e
}

// VulnerableRange writes the affected versions as an npm semver range:
// each OSV range as ">=introduced <fixed" (or "<=last_affected"), listed
// versions exactly, joined with " || ".
func VulnerableRange(a intel.Affected) string {
	var parts []string
	for _, rg := range a.Ranges {
		lower := ""
		for _, e := range rg.Events {
			switch {
			case e.Introduced != "":
				lower = ">=" + e.Introduced
				if e.Introduced == "0" {
					lower = ">=0.0.0"
				}
			case e.Fixed != "":
				parts = append(parts, strings.TrimSpace(lower+" <"+e.Fixed))
				lower = ""
			case e.LastAffected != "":
				parts = append(parts, strings.TrimSpace(lower+" <="+e.LastAffected))
				lower = ""
			}
		}
		if lower != "" {
			parts = append(parts, lower)
		}
	}
	parts = append(parts, a.Versions...)
	if len(parts) == 0 {
		return "*"
	}
	return strings.Join(parts, " || ")
}

// login handles `npm login` (legacy): name and password in, a new user
// token out. It runs before the access checks: the client has no
// credentials yet.
func login(rc *format.RequestContext, p Path, w http.ResponseWriter, r *http.Request) {
	var in struct{ Name, Password string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil || in.Password == "" {
		httpjson.Error(w, http.StatusBadRequest, "name and password are required", nil)
		return
	}
	if in.Name == "" {
		in.Name = p.Tag
	}
	tok, err := rc.Svc.Auth.IssueToken(r, in.Name, in.Password, "npm login "+time.Now().UTC().Format("2006-01-02 15:04:05"))
	if errors.Is(err, auth.ErrBadCredentials) {
		httpjson.Error(w, http.StatusUnauthorized, "invalid username or password", nil)
		return
	}
	if err != nil {
		rc.Svc.WriteError(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusCreated, map[string]any{"ok": true, "id": "org.couchdb.user:" + in.Name, "token": tok})
}

// logout handles `npm logout`: the caller's token is revoked.
func logout(rc *format.RequestContext, p Path, w http.ResponseWriter, r *http.Request) {
	if rc.Principal == nil || rc.Principal.Anonymous {
		httpjson.Error(w, http.StatusUnauthorized, "not signed in", nil)
		return
	}
	ok, err := rc.Svc.Auth.RevokeTokenValue(r.Context(), r, rc.Principal, p.Tag)
	if err != nil {
		rc.Svc.WriteError(w, r, err)
		return
	}
	if !ok {
		httpjson.Error(w, http.StatusNotFound, "token not found", nil)
		return
	}
	httpjson.Write(w, http.StatusOK, map[string]any{"ok": true})
}
