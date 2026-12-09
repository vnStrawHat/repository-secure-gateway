package harness

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
)

// NewClient returns an HTTP client that keeps up to conns idle connections
// to one host, never uses a proxy (load tests need many keep-alive
// connections, or Windows runs out of ephemeral ports) and does not follow
// redirects (tests see them).
func NewClient(conns int) *http.Client {
	return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Transport: &http.Transport{
		Proxy:               nil,
		DialContext:         (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		MaxIdleConns:        conns,
		MaxIdleConnsPerHost: conns,
		IdleConnTimeout:     90 * time.Second,
		DisableCompression:  true,
	}}
}

// API calls the gateway as one user with basic auth.
type API struct {
	base, user, pw string
	c              *http.Client
}

// As returns the API signed in as another user (or token: pw is the token).
func (a *API) As(user, pw string) *API { return &API{base: a.base, user: user, pw: pw, c: a.c} }

// Client is the HTTP client used for calls.
func (a *API) Client() *http.Client { return a.c }

// Do sends a request; body is JSON-encoded unless it is []byte or nil.
func (a *API) Do(t testing.TB, method, path string, body any, hdr ...string) (*http.Response, []byte) {
	t.Helper()
	var r io.Reader
	ctype := "application/json"
	switch b := body.(type) {
	case nil:
	case []byte:
		r, ctype = bytes.NewReader(b), "application/octet-stream"
	case string:
		r = bytes.NewReader([]byte(b))
	default:
		j, err := json.Marshal(b)
		if err != nil {
			t.Fatal(err)
		}
		r = bytes.NewReader(j)
	}
	req, err := http.NewRequest(method, a.base+path, r)
	if err != nil {
		t.Fatal(err)
	}
	if r != nil {
		req.Header.Set("Content-Type", ctype)
	}
	if a.user != "" {
		req.SetBasicAuth(a.user, a.pw)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	res, err := a.c.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	out, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("%s %s: reading body: %v", method, path, err)
	}
	return res, out
}

// Must sends a request and fails the test unless the status is want; it
// decodes a JSON answer into a map (nil for other bodies).
func (a *API) Must(t testing.TB, want int, method, path string, body any) map[string]any {
	t.Helper()
	res, out := a.Do(t, method, path, body)
	if res.StatusCode != want {
		t.Fatalf("%s %s: %d, want %d: %s", method, path, res.StatusCode, want, out)
	}
	var m map[string]any
	json.Unmarshal(out, &m)
	return m
}

// Repo creates a repository from a JSON-able definition.
func (a *API) Repo(t testing.TB, def map[string]any) {
	t.Helper()
	if _, ok := def["blob_store"]; !ok && def["type"] != "group" {
		def["blob_store"] = "file-default"
	}
	a.Must(t, http.StatusCreated, "POST", "/api/v1/repositories", def)
}

// Token creates a personal token for the API's user and returns it.
func (a *API) Token(t testing.TB, name string) (id string, token string) {
	t.Helper()
	m := a.Must(t, http.StatusCreated, "POST", "/api/v1/me/tokens", map[string]any{"name": name})
	tok, _ := m["token"].(string)
	if tok == "" {
		t.Fatalf("token answer: %v", m)
	}
	return fmt.Sprint(m["id"]), tok
}

// User creates a local user with roles and returns an API signed in as it.
func (a *API) User(t testing.TB, name string, roles ...string) *API {
	t.Helper()
	pw := "Pw-" + name + "-12345678"
	a.Must(t, http.StatusCreated, "POST", "/api/v1/users", map[string]any{"username": name, "password": pw, "roles": roles, "email": name + "@example.org"})
	return a.As(name, pw)
}
