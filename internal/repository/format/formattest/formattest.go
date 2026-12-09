// Package formattest runs a format module against a real database, blob
// store and fake upstream, for module tests.
package formattest

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
	"github.com/jackc/pgx/v5/pgxpool"

	"rsg/internal/platform/dbtest"
	"rsg/internal/repository/format"
	"rsg/internal/repository/repo"
	"rsg/internal/repository/upstream"
	"rsg/internal/security/access"
	"rsg/internal/security/audit"
	"rsg/internal/security/auth"
	"rsg/internal/security/authz"
	"rsg/internal/security/secret"
	"rsg/internal/security/signing"
	"rsg/internal/storage/asset"
	"rsg/internal/storage/blob"
	"rsg/internal/storage/blob/stores"
	"rsg/internal/supplychain/policy"
)

const (
	key = "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="
	// AdminPassword signs in as "admin".
	AdminPassword = "admin-password-123"
	// Upstream at the start of a proxy URL is replaced with the fake upstream's address.
	Upstream = "UPSTREAM"
)

// BlockVersion blocks one version everywhere (stands in for the M13 evaluator).
type BlockVersion string

func (b BlockVersion) Check(_ context.Context, _ policy.Target, c asset.Coord) (policy.Decision, error) {
	if c.Version == string(b) {
		return policy.Decision{Action: policy.Block, Reasons: []string{"TEST-1"}}, nil
	}
	return policy.Decision{Action: policy.Allow}, nil
}

func (BlockVersion) CheckImage(context.Context, policy.Target, string, []policy.ImageMatch) (policy.Decision, error) {
	return policy.Decision{Action: policy.Allow}, nil
}

func (b BlockVersion) Filter(ctx context.Context, t policy.Target, _, _ string, vs []string) (map[string]policy.Decision, error) {
	out := map[string]policy.Decision{}
	for _, v := range vs {
		out[v], _ = b.Check(ctx, t, asset.Coord{Version: v})
	}
	return out, nil
}

// client returns redirects as they are, so tests can check them.
var client = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// Env is a running gateway with one module mounted.
type Env struct {
	T     *testing.T
	URL   string
	Pool  *pgxpool.Pool
	Authn *auth.Service
	Svc   *format.Services
	Hits  atomic.Int32 // requests the fake upstream received
}

// New starts the gateway with mod, blocking version blocked, and creates
// repos (in order; a proxy URL of Upstream points at the fake upstream).
func New(t *testing.T, mod format.Module, blocked string, up http.Handler, repos ...*repo.Repository) *Env {
	return NewWith(t, func(svc *format.Services, authn *auth.Service, mux *http.ServeMux) {
		format.NewRouter(svc, authn, mod).Routes(mux)
	}, blocked, up, repos...)
}

// NewWith is New for modules that mount their own routes.
func NewWith(t *testing.T, mount func(*format.Services, *auth.Service, *http.ServeMux), blocked string, up http.Handler, repos ...*repo.Repository) *Env {
	t.Helper()
	ctx := context.Background()
	e := &Env{T: t}
	upSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.Hits.Add(1)
		up.ServeHTTP(w, r)
	}))
	t.Cleanup(upSrv.Close)

	e.Pool = dbtest.Pool(t)
	dir := t.TempDir()
	tmp := filepath.Join(dir, "tmp")
	os.MkdirAll(tmp, 0o750)
	box, _ := secret.New(key)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	blobs, err := blob.NewManager(ctx, e.Pool, stores.Opener(box, tmp), filepath.Join(dir, "blobs"), tmp)
	if err != nil {
		t.Fatal(err)
	}
	store := repo.NewStore(e.Pool, box)
	keys := signing.New(e.Pool, box)
	for _, r := range repos {
		// Signing keys named by repositories are created (one test key per process).
		if r.Signing != nil {
			if _, err := keys.Get(ctx, r.Signing.Key); err == signing.ErrNotFound {
				k := signing.NewKey{Name: r.Signing.Key, Kind: "rsa", PrivatePEM: TestKeyPEM()}
				if repo.KeyKind(r.Format) == "openpgp" {
					k.Kind, k.PrivatePEM = "openpgp", TestPGPKey()
				}
				if err := keys.Create(ctx, k, audit.Entry{Actor: "test"}); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	for _, r := range repos {
		if r.Type != "group" && r.BlobStore == "" {
			r.BlobStore = blob.DefaultStore
		}
		if r.Proxy != nil && strings.HasPrefix(r.Proxy.URL, Upstream) {
			r.Proxy.URL = upSrv.URL + strings.TrimPrefix(r.Proxy.URL, Upstream)
		}
		if err := store.Create(ctx, r, audit.Entry{Actor: "test"}); err != nil {
			t.Fatal(err)
		}
	}
	assets := asset.NewStore(e.Pool, blobs)
	e.Authn = auth.New(e.Pool, authz.NewStore(e.Pool), log)
	e.Authn.AnonymousRepos = store.AnonymousRepos
	if _, _, err := e.Authn.EnsureInitialAdmin(ctx, "admin", AdminPassword, dir); err != nil {
		t.Fatal(err)
	}
	svc := &format.Services{Log: log, Pool: e.Pool, Repos: store, Assets: assets, Blobs: blobs,
		Fetcher: upstream.NewFetcher(log, store, assets, blobs, upstream.Outbound{}), Policy: BlockVersion(blocked), Auth: e.Authn,
		SigningKey: keys.Private}
	e.Svc = svc
	mux := http.NewServeMux()
	mount(svc, e.Authn, mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	e.URL = srv.URL
	return e
}

// Do sends a request as admin; hdr is name, value pairs. An "Authorization"
// pair replaces the admin credentials; "Authorization", "" sends none.
func (e *Env) Do(method, path, body string, hdr ...string) (int, string, http.Header) {
	e.T.Helper()
	req, _ := http.NewRequest(method, e.URL+path, strings.NewReader(body))
	req.SetBasicAuth("admin", AdminPassword)
	for i := 0; i+1 < len(hdr); i += 2 {
		if hdr[i+1] == "" {
			req.Header.Del(hdr[i])
			continue
		}
		req.Header.Set(hdr[i], hdr[i+1])
	}
	res, err := client.Do(req)
	if err != nil {
		e.T.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b), res.Header
}

// Want sends a request as admin and fails unless the status is code.
func (e *Env) Want(method, path, body string, code int) string {
	e.T.Helper()
	got, b, _ := e.Do(method, path, body)
	if got != code {
		e.T.Fatalf("%s %s: %d, want %d (%s)", method, path, got, code, b)
	}
	return b
}

// Count runs a count(*) query.
func (e *Env) Count(query string) int {
	e.T.Helper()
	var n int
	if err := e.Pool.QueryRow(context.Background(), query).Scan(&n); err != nil {
		e.T.Fatal(err)
	}
	return n
}

// InScope reports whether a stored asset of a component named name matches
// the content scope pattern, as search and browse decide (spec 034).
func (e *Env) InScope(name, pattern string) bool {
	e.T.Helper()
	re, ok := authz.PathRegex(pattern)
	var n int
	if err := e.Pool.QueryRow(context.Background(), `SELECT count(*) FROM asset a JOIN component c ON c.id = a.component_id
		WHERE c.name = $1 AND a.path ~ $2`, name, re).Scan(&n); err != nil || !ok {
		e.T.Fatal(err, ok)
	}
	return n > 0
}

// Eventually waits up to 5 s for a count(*) query to reach at least n
// (download log rows are written asynchronously).
func (e *Env) Eventually(query string, n int) {
	e.T.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for e.Count(query) < n {
		if time.Now().After(deadline) {
			e.T.Fatalf("%s: %d, want >= %d", query, e.Count(query), n)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// ScopedUser creates user (password pw) whose one role holds a repo privilege
// on repoGlob/format with actions, limited to paths when given (spec 024).
func (e *Env) ScopedUser(user, pw, repoGlob, fmt string, actions, paths []string) {
	e.T.Helper()
	ctx := context.Background()
	svc := access.New(e.Pool, e.Authn.Bump)
	ev := audit.Entry{Actor: "test"}
	for _, err := range []func() error{
		func() error {
			return svc.CreatePrivilege(ctx, access.Privilege{Name: user + "-p", Type: "repo", Repo: repoGlob, Format: fmt, Actions: actions, Paths: paths}, ev)
		},
		func() error {
			return svc.CreateRole(ctx, access.Role{Name: user + "-r", Privileges: []string{user + "-p"}}, ev)
		},
		func() error {
			return svc.CreateUser(ctx, access.UserInput{Username: user, Password: pw, Status: "active", Roles: []string{user + "-r"}}, ev)
		},
	} {
		if err := err(); err != nil {
			e.T.Fatal(err)
		}
	}
}

// Basic is an Authorization header value for Do.
func Basic(user, pw string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pw))
}

// TestKeyPEM is a 2048-bit RSA private key, generated once per test process.
var TestKeyPEM = sync.OnceValue(func() string {
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(k)}))
})

// TestPGPKey is an armored 2048-bit OpenPGP private key, generated once per test process.
var TestPGPKey = sync.OnceValue(func() string {
	e, err := openpgp.NewEntity("rsg test", "", "", &packet.Config{RSABits: 2048})
	if err != nil {
		panic(err)
	}
	var b bytes.Buffer
	w, _ := armor.Encode(&b, openpgp.PrivateKeyType, nil)
	e.SerializePrivate(w, nil)
	w.Close()
	return b.String()
})

// LoseContent deletes from the blob store the content of repo's stored
// artifacts whose path contains part, and the asset at index: the rows of
// the artifacts stay (a restore from mismatched backups, spec 051).
func (e *Env) LoseContent(t testing.TB, repo, part, index string) {
	t.Helper()
	ctx := context.Background()
	rp, err := e.Svc.Repos.Get(ctx, repo)
	if err != nil {
		t.Fatal(err)
	}
	lost := 0
	for after := ""; ; {
		page, err := e.Svc.Assets.List(ctx, rp.ID, "/", after, 1000)
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range page {
			if a.Kind == "artifact" && strings.Contains(a.Path, part) {
				in, _ := e.Svc.Blobs.ByID(a.StoreID)
				if err := in.Store.Delete(ctx, a.SHA256); err != nil {
					t.Fatal(err)
				}
				lost++
			}
		}
		if len(page) < 1000 {
			break
		}
		after = page[len(page)-1].Path
	}
	if lost == 0 {
		t.Fatalf("no artifact of %s matches %q", repo, part)
	}
	if err := e.Svc.Assets.Delete(ctx, rp.ID, index); err != nil {
		t.Fatal(err)
	}
}

// StoredText is the content of the asset at path of repo ("" if none).
func (e *Env) StoredText(t testing.TB, repo, path string) string {
	t.Helper()
	ctx := context.Background()
	rp, err := e.Svc.Repos.Get(ctx, repo)
	if err != nil {
		t.Fatal(err)
	}
	a, err := e.Svc.Assets.Get(ctx, rp.ID, path)
	if err != nil {
		return ""
	}
	b, err := e.Svc.ReadAll(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
