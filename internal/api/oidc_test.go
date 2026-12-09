package api_test

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
)

// fakeIssuer is a minimal OpenID provider: discovery, keys and a token
// endpoint that checks PKCE and returns an ID token built by claims.
type fakeIssuer struct {
	*httptest.Server
	key       *rsa.PrivateKey
	challenge string         // from the last authorization request
	claims    map[string]any // ID token claims for the next exchange
}

func newIssuer(t *testing.T) *fakeIssuer {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	f := &fakeIssuer{key: key}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"issuer": f.URL, "authorization_endpoint": f.URL + "/authorize",
			"token_endpoint": f.URL + "/token", "jwks_uri": f.URL + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"}})
	})
	mux.HandleFunc("GET /keys", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if base64.RawURLEncoding.EncodeToString(sum[:]) != f.challenge || r.Form.Get("code") != "good-code" {
			w.WriteHeader(400)
			json.NewEncoder(w).Encode(map[string]string{"error": "invalid_grant"})
			return
		}
		signer, _ := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: key, KeyID: "k1"}}, nil)
		payload, _ := json.Marshal(f.claims)
		jws, _ := signer.Sign(payload)
		idt, _ := jws.CompactSerialize()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"access_token": "at", "token_type": "Bearer", "id_token": idt})
	})
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)
	return f
}

func TestOIDC(t *testing.T) {
	e, _ := setup(t)
	iss := newIssuer(t)
	code, out := e.admin("POST", "/api/v1/roles", `{"name":"devs","privileges":["repo-all-read"]}`)
	expect(t, code, 201, "role", out)
	code, out = e.admin("POST", "/api/v1/auth-providers", `{"name":"sso","type":"oidc","enabled":true,
		"config":{"issuer":"`+iss.URL+`","client_id":"rsg","client_secret":"s3cret","display_name":"Corp SSO"},
		"mappings":[{"group":"developers","roles":["devs"]}]}`)
	expect(t, code, 201, "provider", out)
	code, out = e.admin("POST", "/api/v1/auth-providers", `{"name":"bad","type":"oidc","config":{"issuer":"http://idp.example.org","client_id":"x"}}`)
	expect(t, code, 422, "plain http issuer", out)
	if code, out, _ = e.do("GET", "/api/v1/auth/methods", "", "", ""); code != 200 || len(out["providers"].([]any)) != 1 {
		t.Fatalf("methods: %d %v", code, out)
	}

	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	// start returns the flow cookie, state and nonce.
	start := func() (*http.Cookie, url.Values) {
		res, err := noFollow.Get(e.url + "/api/v1/auth/oidc/sso/start?return=/browse/npm-public")
		if err != nil {
			t.Fatal(err)
		}
		loc, _ := url.Parse(res.Header.Get("Location"))
		if res.StatusCode != 302 || !strings.HasPrefix(loc.String(), iss.URL+"/authorize") || len(res.Cookies()) != 1 {
			t.Fatalf("start: %d %s", res.StatusCode, loc)
		}
		q := loc.Query()
		if q.Get("code_challenge_method") != "S256" || q.Get("client_id") != "rsg" || !strings.Contains(q.Get("scope"), "openid") {
			t.Fatalf("authorize query: %v", q)
		}
		iss.challenge = q.Get("code_challenge")
		return res.Cookies()[0], q
	}
	callback := func(c *http.Cookie, state string) (string, []*http.Cookie) {
		req, _ := http.NewRequest("GET", e.url+"/api/v1/auth/oidc/sso/callback?code=good-code&state="+url.QueryEscape(state), nil)
		req.AddCookie(&http.Cookie{Name: "rsg_session", Value: "stale"}) // a stale session must not block sign-in
		if c != nil {
			req.AddCookie(c)
		}
		res, err := noFollow.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return res.Header.Get("Location"), res.Cookies()
	}
	claims := func(q url.Values, over map[string]any) map[string]any {
		c := map[string]any{"iss": iss.URL, "aud": "rsg", "sub": "u-123", "exp": time.Now().Add(time.Minute).Unix(),
			"iat": time.Now().Unix(), "nonce": q.Get("nonce"), "preferred_username": "Dana", "email": "dana@example.org",
			"groups": []string{"Developers", "other"}}
		for k, v := range over {
			c[k] = v
		}
		return c
	}

	for _, c := range []struct {
		what  string
		over  map[string]any
		state string
		want  string
	}{
		{"wrong state", nil, "forged", "state mismatch"},
		{"wrong nonce", map[string]any{"nonce": "other"}, "", "nonce"},
		{"wrong audience", map[string]any{"aud": "someone-else"}, "", "audience"},
		{"expired", map[string]any{"exp": time.Now().Add(-time.Hour).Unix()}, "", "expired"},
		{"bad user name", map[string]any{"preferred_username": "dana smith"}, "", "username not allowed"},
	} {
		ck, q := start()
		iss.claims = claims(q, c.over)
		state := q.Get("state")
		if c.state != "" {
			state = c.state
		}
		loc, _ := callback(ck, state)
		if !strings.HasPrefix(loc, "/sign-in?error=") || !strings.Contains(strings.ToLower(mustUnescape(loc)), c.want) {
			t.Fatalf("%s: %s", c.what, mustUnescape(loc))
		}
	}
	// No flow cookie at all.
	if loc, _ := callback(nil, "x"); !strings.Contains(mustUnescape(loc), "expired") {
		t.Fatalf("no cookie: %s", loc)
	}

	ck, q := start()
	iss.claims = claims(q, nil)
	loc, cookies := callback(ck, q.Get("state"))
	var session *http.Cookie
	for _, c := range cookies {
		if c.Name == "rsg_session" {
			session = c
		}
	}
	if loc != "/browse/npm-public" || session == nil {
		t.Fatalf("success: %s %v", loc, cookies)
	}
	req, _ := http.NewRequest("GET", e.url+"/api/v1/me/tokens", nil)
	req.AddCookie(session)
	if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != 200 {
		t.Fatalf("session: %v %v", res, err)
	}
	code, out = e.admin("GET", "/api/v1/users/dana", "")
	if code != 200 || out["source"] != "oidc" || out["email"] != "dana@example.org" || len(out["managed_roles"].([]any)) != 1 {
		t.Fatalf("dana: %d %v", code, out)
	}
	// The name now belongs to subject u-123: another subject claiming it is refused.
	ck, q = start()
	iss.claims = claims(q, map[string]any{"sub": "u-999"})
	if loc, _ = callback(ck, q.Get("state")); !strings.Contains(mustUnescape(loc), "another account") {
		t.Fatalf("reassigned name: %s", mustUnescape(loc))
	}
	// OIDC users have no password here.
	if c, _, _ := e.do("GET", "/api/v1/me/tokens", "dana", "anything-at-all", ""); c != 401 {
		t.Fatalf("password for oidc user: %d", c)
	}
	if _, out = e.admin("GET", "/api/v1/audit?action=auth.login", ""); !strings.Contains(toJSON(out), `"provider":"sso"`) {
		t.Fatalf("audit: %v", out)
	}
}

func mustUnescape(s string) string { u, _ := url.QueryUnescape(s); return u }

func toJSON(v any) string { b, _ := json.Marshal(v); return string(b) }
