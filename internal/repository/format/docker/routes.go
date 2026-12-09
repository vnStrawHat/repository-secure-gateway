package docker

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"rsg/internal/platform/db"
	"rsg/internal/platform/server"
	"rsg/internal/repository/format"
	"rsg/internal/repository/repo"
	"rsg/internal/security/auth"
	"rsg/internal/supplychain/scanner"
)

// Module serves the registry API at /v2/ and its token service at
// /auth/token (spec 016). Unlike the other formats it owns its routes.
type Module struct {
	svc     *format.Services
	authn   *auth.Service
	signer  *Signer
	uploads *uploads
	locks   format.Locks // per repo + image + tag: manifest pushes
	now     func() time.Time
	// OnScanned refreshes the findings of a repository after an image scan.
	OnScanned func(ctx context.Context, repoID int64) error
	// Scanner runs image scans against this registry at ScanHost (spec 031);
	// ScanInsecure when that address needs --insecure.
	Scanner      *scanner.Scanner
	ScanHost     string
	ScanInsecure bool
}

// New builds the module; uploadDir holds upload session data and is emptied.
func New(svc *format.Services, authn *auth.Service, secret []byte, uploadDir string) (*Module, error) {
	s, err := NewSigner(secret)
	if err != nil {
		return nil, err
	}
	u, err := newUploads(uploadDir)
	if err != nil {
		return nil, err
	}
	return &Module{svc: svc, authn: authn, signer: s, uploads: u, now: time.Now}, nil
}

func (m *Module) Routes(mux server.Mux) {
	mux.Handle("/v2/", http.HandlerFunc(m.serveV2))
	mux.Handle("GET /auth/token", m.authn.Middleware(false)(http.HandlerFunc(m.issue)))
	mux.Handle("POST /auth/token", http.HandlerFunc(m.tokenPOST))
}

// request is one authorized registry call.
type request struct {
	format.RequestContext
	p      Path
	claims *Claims
}

func (m *Module) serveV2(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Docker-Distribution-API-Version", "registry/2.0")
	claims := m.bearer(r)
	p, err := ParsePath(r.URL.Path)
	if err != nil {
		WriteError(w, http.StatusNotFound, "NAME_INVALID", "invalid repository or image name", nil)
		return
	}
	if p.Kind == "ping" {
		if claims == nil {
			m.challenge(w, r, "")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte("{}"))
		return
	}
	action := "pull"
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		action = "push"
	}
	name := p.Repo + "/" + p.Image
	if claims == nil || !claims.Allows(name, action) {
		m.challenge(w, r, "repository:"+name+":"+map[string]string{"pull": "pull", "push": "pull,push"}[action])
		return
	}
	ctx := r.Context()
	rp, err := m.svc.Repos.Get(ctx, p.Repo)
	if errors.Is(err, repo.ErrNotFound) || (err == nil && rp.Format != "docker") {
		WriteError(w, http.StatusNotFound, "NAME_UNKNOWN", "repository not found", map[string]string{"name": name})
		return
	}
	if err != nil {
		m.internal(w, r, err)
		return
	}
	if rp.Status == "offline" {
		WriteError(w, http.StatusServiceUnavailable, "UNAVAILABLE", p.Repo+" is offline", nil)
		return
	}
	pr := &auth.Principal{UserID: claims.UID, Username: claims.Subject, Anonymous: claims.UID == 0}
	r = r.WithContext(auth.WithPrincipal(ctx, pr))
	q := &request{RequestContext: format.RequestContext{Repo: rp, Principal: pr, Svc: m.svc, NoRecord: claims.Scan}, p: p, claims: claims}
	read := r.Method == http.MethodGet || r.Method == http.MethodHead
	hosted := rp.Type == "hosted"
	switch {
	case p.Kind == "manifest" && read:
		m.getManifest(q, w, r)
	case p.Kind == "blob" && read:
		m.getBlob(q, w, r)
	case p.Kind == "tags" && r.Method == http.MethodGet:
		m.tags(q, w, r)
	case !hosted && !read:
		WriteError(w, http.StatusMethodNotAllowed, "UNSUPPORTED", "only hosted repositories accept pushes", nil)
	case p.Kind == "manifest" && r.Method == http.MethodPut:
		m.putManifest(q, w, r)
	case p.Kind == "uploads" && r.Method == http.MethodPost:
		m.startUpload(q, w, r)
	case p.Kind == "upload":
		m.session(q, w, r)
	default:
		WriteError(w, http.StatusMethodNotAllowed, "UNSUPPORTED", r.Method+" is not supported here", nil)
	}
}

// challenge asks the client to fetch a token for scope.
func (m *Module) challenge(w http.ResponseWriter, r *http.Request, scope string) {
	h := `Bearer realm="` + format.BaseURL(r) + `/auth/token",service="rsg"`
	if scope != "" {
		h += `,scope="` + scope + `"`
	}
	w.Header().Set("WWW-Authenticate", h)
	WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required", nil)
}

// bearer returns the valid token claims of r, or nil.
func (m *Module) bearer(r *http.Request) *Claims {
	tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return nil
	}
	c, err := m.signer.Verify(tok, m.now())
	if err != nil || c.Gen != m.authn.Generation() {
		return nil
	}
	return c
}

func (m *Module) internal(w http.ResponseWriter, r *http.Request, err error) {
	m.svc.Log.ErrorContext(r.Context(), "registry request failed", "path", r.URL.Path, "err", err)
	WriteError(w, db.Status(err), "UNKNOWN", "internal error", nil)
}
