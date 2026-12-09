package auth_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"rsg/internal/platform/dbtest"
	"rsg/internal/security/auth"
	"rsg/internal/security/authz"
)

type env struct {
	t    *testing.T
	svc  *auth.Service
	pool *pgxpool.Pool
	url  string
	pw   string // initial admin password
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.Pool(t)
	svc := auth.New(pool, authz.NewStore(pool), slog.New(slog.NewTextHandler(io.Discard, nil)))
	dir := t.TempDir()
	created, file, err := svc.EnsureInitialAdmin(context.Background(), "admin", "", dir)
	if err != nil || !created || file == "" {
		t.Fatalf("initial admin: %v %v %q", created, err, file)
	}
	b, _ := os.ReadFile(file)
	if again, _, _ := svc.EnsureInitialAdmin(context.Background(), "admin", "", dir); again {
		t.Fatal("initial admin created twice")
	}
	mux := http.NewServeMux()
	svc.Routes(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &env{t: t, svc: svc, pool: pool, url: srv.URL, pw: strings.TrimSpace(string(b))}
}

// do sends a request; set adds headers ("Authorization", "Cookie", ...).
func (e *env) do(method, path, body string, set map[string]string) (*http.Response, map[string]any) {
	e.t.Helper()
	req, _ := http.NewRequest(method, e.url+path, strings.NewReader(body))
	for k, v := range set {
		req.Header.Set(k, v)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	json.NewDecoder(res.Body).Decode(&out)
	return res, out
}

func basic(user, pw string) map[string]string {
	r, _ := http.NewRequest("GET", "/", nil)
	r.SetBasicAuth(user, pw)
	return map[string]string{"Authorization": r.Header.Get("Authorization")}
}

func bearer(tok string) map[string]string { return map[string]string{"Authorization": "Bearer " + tok} }

func want(t *testing.T, res *http.Response, code int, what string) {
	t.Helper()
	if res.StatusCode != code {
		t.Fatalf("%s: status %d, want %d", what, res.StatusCode, code)
	}
}

func (e *env) token(name string) (string, string) {
	res, out := e.do("POST", "/api/v1/me/tokens", `{"name":"`+name+`"}`, basic("admin", e.pw))
	want(e.t, res, 201, "create token")
	return out["token"].(string), jsonNum(out["id"])
}

func jsonNum(v any) string { b, _ := json.Marshal(v); return string(b) }

func (e *env) auditCount(action string) int {
	var n int
	e.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = $1`, action).Scan(&n)
	return n
}

func TestPasswordAndAdminPrivileges(t *testing.T) {
	e := newEnv(t)
	res, out := e.do("GET", "/api/v1/me", "", basic("admin", e.pw))
	want(t, res, 200, "me")
	if out["username"] != "admin" || !strings.Contains(jsonNum(out["privileges"]), `"all"`) {
		t.Fatalf("me: %v", out)
	}
	res, _ = e.do("GET", "/api/v1/me", "", basic("ADMIN", e.pw)) // usernames are case-insensitive
	want(t, res, 200, "uppercase username")
	res, _ = e.do("GET", "/api/v1/me", "", basic("admin", "wrong"))
	want(t, res, 401, "wrong password")
	if res.Header.Get("WWW-Authenticate") != "" {
		t.Error("/api/v1 must not send a Basic challenge")
	}
	res, _ = e.do("GET", "/api/v1/me", "", basic("nobody", "x"))
	want(t, res, 401, "unknown user")
	res, _ = e.do("GET", "/api/v1/me", "", map[string]string{"Authorization": "Negotiate abc"})
	want(t, res, 401, "unknown scheme")
	if e.auditCount("user.create") != 1 {
		t.Error("initial admin not audited")
	}
}

func TestTokenRevokedOnNextRequest(t *testing.T) {
	e := newEnv(t)
	tok, id := e.token("ci")
	res, _ := e.do("GET", "/api/v1/me", "", bearer(tok)) // warms the cache
	want(t, res, 200, "bearer token")
	res, _ = e.do("GET", "/api/v1/me", "", basic("anything", tok))
	want(t, res, 200, "basic with token")
	res, _ = e.do("POST", "/api/v1/me/tokens", `{"name":"ci"}`, bearer(tok))
	want(t, res, 409, "duplicate name")

	res, _ = e.do("DELETE", "/api/v1/me/tokens/"+id, "", basic("admin", e.pw))
	want(t, res, 204, "revoke")
	res, _ = e.do("GET", "/api/v1/me", "", bearer(tok))
	want(t, res, 401, "revoked token, next request")
	res, _ = e.do("DELETE", "/api/v1/me/tokens/"+id, "", basic("admin", e.pw))
	want(t, res, 404, "revoke twice")

	// Expired token.
	tok2, _ := e.token("old")
	e.pool.Exec(context.Background(), `UPDATE user_token SET expires_at = now() - interval '1 second' WHERE name = 'old'`)
	res, _ = e.do("GET", "/api/v1/me", "", bearer(tok2))
	want(t, res, 401, "expired token")
	if e.auditCount("token.create") != 2 || e.auditCount("token.revoke") != 1 {
		t.Error("token events not audited")
	}
}

func TestDisabledUser(t *testing.T) {
	e := newEnv(t)
	tok, _ := e.token("ci")
	res, _ := e.do("GET", "/api/v1/me", "", bearer(tok))
	want(t, res, 200, "before disable")
	e.pool.Exec(context.Background(), `UPDATE users SET status = 'disabled'`)
	e.svc.Bump()
	res, _ = e.do("GET", "/api/v1/me", "", bearer(tok))
	want(t, res, 401, "disabled user token")
	res, _ = e.do("GET", "/api/v1/me", "", basic("admin", e.pw))
	want(t, res, 401, "disabled user password")
}

func TestSessionAndCSRF(t *testing.T) {
	e := newEnv(t)
	res, _ := e.do("POST", "/api/v1/session", `{"username":"admin","password":"bad"}`, nil)
	want(t, res, 401, "bad sign-in")
	res, _ = e.do("POST", "/api/v1/session", `{"username":"admin","password":"`+e.pw+`"}`, nil)
	want(t, res, 204, "sign-in")
	var cookie string
	for _, c := range res.Cookies() {
		if c.Name == "rsg_session" {
			cookie = "rsg_session=" + c.Value
			if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
				t.Error("cookie flags")
			}
		}
	}
	jar := map[string]string{"Cookie": cookie}
	res, out := e.do("GET", "/api/v1/me", "", jar)
	want(t, res, 200, "me by cookie")
	if out["username"] != "admin" {
		t.Fatal(out)
	}

	cross := map[string]string{"Cookie": cookie, "Sec-Fetch-Site": "cross-site"}
	res, _ = e.do("POST", "/api/v1/me/tokens", `{"name":"x"}`, cross)
	want(t, res, 403, "cross-site POST")
	same := map[string]string{"Cookie": cookie, "Sec-Fetch-Site": "same-origin"}
	res, _ = e.do("POST", "/api/v1/me/tokens", `{"name":"x"}`, same)
	want(t, res, 201, "same-origin POST")

	res, _ = e.do("DELETE", "/api/v1/session", "", same)
	want(t, res, 204, "sign-out")
	res, _ = e.do("GET", "/api/v1/me", "", jar)
	want(t, res, 401, "cookie after sign-out")
	cleared := false
	for _, c := range res.Cookies() {
		cleared = cleared || (c.Name == "rsg_session" && c.MaxAge < 0)
	}
	if !cleared {
		t.Error("stale cookie not cleared")
	}
	// A browser still sending the stale cookie can sign in again.
	res, _ = e.do("POST", "/api/v1/session", `{"username":"admin","password":"`+e.pw+`"}`, jar)
	want(t, res, 204, "sign-in with stale cookie")
	if e.auditCount("auth.login") != 2 || e.auditCount("auth.login.failed") != 1 || e.auditCount("auth.logout") != 1 {
		t.Error("session events not audited")
	}
}

func TestPasswordChange(t *testing.T) {
	e := newEnv(t)
	res, _ := e.do("GET", "/api/v1/me", "", basic("admin", e.pw)) // cached
	want(t, res, 200, "before")
	res, _ = e.do("PUT", "/api/v1/me/password", `{"current":"`+e.pw+`","new":"short"}`, basic("admin", e.pw))
	want(t, res, 400, "short password")
	res, _ = e.do("PUT", "/api/v1/me/password", `{"current":"`+e.pw+`","new":"rsg_looks-like-a-token"}`, basic("admin", e.pw))
	want(t, res, 400, "password with token prefix")
	res, _ = e.do("PUT", "/api/v1/me/password", `{"current":"nope","new":"a-long-new-password"}`, basic("admin", e.pw))
	want(t, res, 403, "wrong current")
	res, _ = e.do("PUT", "/api/v1/me/password", `{"current":"`+e.pw+`","new":"a-long-new-password"}`, basic("admin", e.pw))
	want(t, res, 204, "change")
	res, _ = e.do("GET", "/api/v1/me", "", basic("admin", e.pw))
	want(t, res, 401, "old password after change")
	res, _ = e.do("GET", "/api/v1/me", "", basic("admin", "a-long-new-password"))
	want(t, res, 200, "new password")
}

func TestAnonymous(t *testing.T) {
	e := newEnv(t)
	res, _ := e.do("GET", "/api/v1/me", "", nil)
	want(t, res, 401, "no repository allows anonymous")
	e.svc.AnonymousRepos = func(context.Context) ([]auth.RepoRef, error) {
		return []auth.RepoRef{{Name: "npm-open", Format: "npm"}}, nil
	}
	res, out := e.do("GET", "/api/v1/me", "", nil)
	want(t, res, 200, "a repository allows anonymous")
	if out["anonymous"] != true || jsonNum(out["privileges"]) != `["anonymous:npm-open"]` {
		t.Fatal(out)
	}
	res, _ = e.do("GET", "/api/v1/me/tokens", "", nil)
	want(t, res, 401, "anonymous has no tokens")
	res, _ = e.do("GET", "/api/v1/me", "", basic("admin", "wrong"))
	want(t, res, 401, "bad credentials never fall back to anonymous")
}

func TestPasswordHash(t *testing.T) {
	h := auth.HashPassword("s3cret")
	if !strings.HasPrefix(h, "$argon2id$v=19$m=19456,t=2,p=1$") || h == auth.HashPassword("s3cret") {
		t.Fatalf("hash %q", h)
	}
	if ok, _ := auth.VerifyPassword(h, "s3cret"); !ok {
		t.Error("verify")
	}
	if ok, _ := auth.VerifyPassword(h, "other"); ok {
		t.Error("wrong password verified")
	}
	if _, err := auth.VerifyPassword("$bcrypt$x", "a"); err == nil {
		t.Error("foreign hash accepted")
	}
}
