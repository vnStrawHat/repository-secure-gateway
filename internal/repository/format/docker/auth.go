package docker

import (
	"net/http"
	"strings"
	"time"

	"rsg/internal/platform/httpjson"
	"rsg/internal/security/auth"
	"rsg/internal/security/authz"
)

const tokenLife = 5 * time.Minute

// tokenPOST accepts the OAuth2 password grant some clients use, by turning
// it into Basic credentials for the usual authentication.
func (m *Module) tokenPOST(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		httpjson.Error(w, http.StatusBadRequest, "malformed form", nil)
		return
	}
	if g := r.PostForm.Get("grant_type"); g != "password" {
		httpjson.Error(w, http.StatusBadRequest, "unsupported grant_type "+g, nil)
		return
	}
	r.Header.Del("Authorization")
	if u := r.PostForm.Get("username"); u != "" {
		r.SetBasicAuth(u, r.PostForm.Get("password"))
	}
	q := r.URL.Query()
	for _, k := range []string{"scope", "service"} {
		for _, v := range r.PostForm[k] {
			q.Add(k, v)
		}
	}
	r.URL.RawQuery = q.Encode()
	m.authn.Middleware(false)(http.HandlerFunc(m.issue)).ServeHTTP(w, r)
}

// issue answers a token request: each requested repository scope is granted
// the actions the principal holds (pull = read, push = add + read, hosted
// only). No principal (anonymous disabled) → 401.
func (m *Module) issue(w http.ResponseWriter, r *http.Request) {
	p := auth.From(r.Context())
	if p == nil {
		w.Header().Set("WWW-Authenticate", `Basic realm="rsg"`)
		httpjson.Error(w, http.StatusUnauthorized, "authentication required", nil)
		return
	}
	var access []Access
	for _, raw := range r.URL.Query()["scope"] {
		for _, s := range strings.Fields(raw) {
			a, ok := ParseScope(s)
			if !ok {
				continue
			}
			if granted := m.grant(r, p, a); len(granted.Actions) > 0 {
				access = append(access, granted)
			}
		}
	}
	now := m.now()
	c := Claims{Issuer: "rsg", Audience: "rsg", Subject: p.Username, UID: p.UserID, Gen: m.authn.Generation(),
		IssuedAt: now.Unix(), Expires: now.Add(tokenLife).Unix(), Access: access}
	tok, err := m.signer.Sign(c)
	if err != nil {
		m.internal(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusOK, map[string]any{"token": tok, "access_token": tok,
		"expires_in": int(tokenLife.Seconds()), "issued_at": now.UTC().Format(time.RFC3339)})
}

func (m *Module) grant(r *http.Request, p *auth.Principal, a Access) Access {
	repoName, image, _ := strings.Cut(a.Name, "/")
	rp, err := m.svc.Repos.Get(r.Context(), repoName)
	out := Access{Type: a.Type, Name: a.Name}
	if err != nil || rp.Format != "docker" {
		return out
	}
	perm := func(action string) bool {
		return p.Can(authz.Perm{Type: "repo", Format: "docker", Repo: rp.Name, Action: action, Path: "/" + image})
	}
	canPull := perm("read")
	for _, act := range a.Actions {
		switch {
		case act == "pull" && canPull:
			out.Actions = append(out.Actions, "pull")
		case act == "push" && canPull && !p.Anonymous && rp.Type == "hosted" && perm("add"):
			out.Actions = append(out.Actions, "push")
		}
	}
	return out
}
