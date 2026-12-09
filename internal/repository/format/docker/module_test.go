package docker_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"rsg/internal/repository/format"
	"rsg/internal/repository/format/docker"
	"rsg/internal/repository/format/formattest"
	"rsg/internal/repository/repo"
	"rsg/internal/security/auth"
)

func digest(s string) string {
	h := sha256.Sum256([]byte(s))
	return "sha256:" + hex.EncodeToString(h[:])
}

func manifest(config, layer string) string {
	return fmt.Sprintf(`{"schemaVersion":2,"mediaType":"application/vnd.oci.image.manifest.v1+json",`+
		`"config":{"mediaType":"application/vnd.oci.image.config.v1+json","digest":%q,"size":%d},`+
		`"layers":[{"mediaType":"application/vnd.oci.image.layer.v1.tar+gzip","digest":%q,"size":%d}]}`,
		digest(config), len(config), digest(layer), len(layer))
}

const ociType = "application/vnd.oci.image.manifest.v1+json"

// upstream is a registry that wants a bearer token from its own realm.
func upstream() http.Handler {
	up := manifest("up-config", "up-layer")
	var realm string
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		realm = "http://" + r.Host + "/token"
		if r.URL.Path == "/token" {
			io.WriteString(w, `{"token":"up-token"}`)
			return
		}
		if r.Header.Get("Authorization") != "Bearer up-token" {
			w.Header().Set("WWW-Authenticate", `Bearer realm="`+realm+`",service="up"`)
			http.Error(w, "unauthorized", 401)
			return
		}
		switch r.URL.Path {
		case "/v2/lib/x/manifests/3", "/v2/lib/x/manifests/" + digest(up):
			w.Header().Set("Content-Type", ociType)
			io.WriteString(w, up)
		case "/v2/lib/multi/manifests/2": // a multi-arch tag (spec 034)
			w.Header().Set("Content-Type", indexType)
			io.WriteString(w, index(up))
		case "/v2/lib/multi/manifests/" + digest(up):
			w.Header().Set("Content-Type", ociType)
			io.WriteString(w, up)
		case "/v2/lib/x/blobs/" + digest("up-layer"):
			io.WriteString(w, "up-layer")
		case "/v2/lib/x/blobs/" + digest("tampered"):
			io.WriteString(w, "not what the digest says")
		case "/v2/lib/x/tags/list":
			io.WriteString(w, `{"name":"lib/x","tags":["3","latest"]}`)
		default:
			http.NotFound(w, r)
		}
	})
}

type env struct {
	*formattest.Env
	mod *docker.Module
}

func setup(t *testing.T) *env {
	e := &env{}
	e.Env = formattest.NewWith(t, func(svc *format.Services, authn *auth.Service, mux *http.ServeMux) {
		m, err := docker.New(svc, authn, []byte("test-secret-key-0123456789abcdef"), t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		e.mod = m
		m.Routes(mux)
	}, "blocked", upstream(),
		&repo.Repository{Name: "docker-hosted", Format: "docker", Type: "hosted"},
		&repo.Repository{Name: "docker-other", Format: "docker", Type: "hosted"},
		&repo.Repository{Name: "docker-proxy", Format: "docker", Type: "proxy", Proxy: &repo.Proxy{URL: formattest.Upstream}},
		&repo.Repository{Name: "docker-public", Format: "docker", Type: "group", Members: []string{"docker-hosted", "docker-proxy"}},
	)
	return e
}

// token gets a registry token for scopes as admin.
func (e *env) token(scopes ...string) string {
	e.T.Helper()
	q := "service=rsg"
	for _, s := range scopes {
		q += "&scope=" + s
	}
	code, body, _ := e.Do("GET", "/auth/token?"+q, "")
	var out struct{ Token string }
	if code != 200 || json.Unmarshal([]byte(body), &out) != nil || out.Token == "" {
		e.T.Fatalf("token: %d %s", code, body)
	}
	return out.Token
}

// reg sends a registry request with a bearer token.
func (e *env) reg(tok, method, path, body string, hdr ...string) (int, string, http.Header) {
	e.T.Helper()
	return e.Do(method, path, body, append([]string{"Authorization", "Bearer " + tok}, hdr...)...)
}

func (e *env) want(tok, method, path, body string, code int, hdr ...string) http.Header {
	e.T.Helper()
	got, b, h := e.reg(tok, method, path, body, hdr...)
	if got != code {
		e.T.Fatalf("%s %s: %d, want %d (%s)", method, path, got, code, b)
	}
	return h
}

func TestPushPull(t *testing.T) {
	e := setup(t)
	// Ping without a token: challenge pointing at the token service.
	code, _, h := e.Do("GET", "/v2/", "", "Authorization", "")
	if code != 401 || !strings.Contains(h.Get("WWW-Authenticate"), `/auth/token",service="rsg"`) {
		t.Fatalf("ping: %d %q", code, h.Get("WWW-Authenticate"))
	}
	if code, _, _ := e.Do("GET", "/auth/token?scope=repository:docker-hosted/demo/app:pull", "", "Authorization", ""); code != 401 {
		t.Fatalf("anonymous token with anonymous disabled: %d", code)
	}
	tok := e.token("repository:docker-hosted/demo/app:pull,push")
	e.want(tok, "GET", "/v2/", "", 200)

	// Config: monolithic upload. Layer: chunked upload.
	e.want(tok, "POST", "/v2/docker-hosted/demo/app/blobs/uploads/?digest="+digest("cfg"), "cfg", 201)
	h = e.want(tok, "POST", "/v2/docker-hosted/demo/app/blobs/uploads/", "", 202)
	loc := strings.TrimPrefix(h.Get("Location"), e.URL)
	e.want(tok, "PATCH", loc, "lay", 202, "Content-Range", "0-2")
	e.want(tok, "PATCH", loc, "XX", 416, "Content-Range", "9-10")
	h = e.want(tok, "PATCH", loc, "er", 202, "Content-Range", "3-4")
	if h.Get("Range") != "0-4" {
		t.Fatalf("range: %q", h.Get("Range"))
	}
	e.want(tok, "PUT", loc+"?digest="+digest("wrong"), "", 400)
	h = e.want(tok, "POST", "/v2/docker-hosted/demo/app/blobs/uploads/", "", 202)
	loc = strings.TrimPrefix(h.Get("Location"), e.URL)
	e.want(tok, "PATCH", loc, "lay", 202)
	e.want(tok, "PUT", loc+"?digest="+digest("layer"), "er", 201)
	if h := e.want(tok, "HEAD", "/v2/docker-hosted/demo/app/blobs/"+digest("layer"), "", 200); h.Get("Docker-Content-Digest") != digest("layer") {
		t.Fatalf("blob digest header: %v", h)
	}

	// Manifests.
	m1 := manifest("cfg", "layer")
	e.want(tok, "PUT", "/v2/docker-hosted/demo/app/manifests/1", manifest("cfg", "missing"), 400, "Content-Type", ociType)
	h = e.want(tok, "PUT", "/v2/docker-hosted/demo/app/manifests/1", m1, 201, "Content-Type", ociType)
	if h.Get("Docker-Content-Digest") != digest(m1) {
		t.Fatalf("manifest digest: %v", h)
	}
	e.want(tok, "PUT", "/v2/docker-hosted/demo/app/manifests/1", m1, 201, "Content-Type", ociType) // same content: fine
	e.want(tok, "POST", "/v2/docker-hosted/demo/app/blobs/uploads/?digest="+digest("cfg2"), "cfg2", 201)
	e.want(tok, "PUT", "/v2/docker-hosted/demo/app/manifests/1", manifest("cfg2", "layer"), 403, "Content-Type", ociType) // allow_once
	_, body, h := e.reg(tok, "GET", "/v2/docker-hosted/demo/app/manifests/1", "")
	if body != m1 || h.Get("Content-Type") != ociType || h.Get("Docker-Content-Digest") != digest(m1) {
		t.Fatalf("pull by tag: %q %v", body, h)
	}
	e.want(tok, "GET", "/v2/docker-hosted/demo/app/manifests/"+digest(m1), "", 200)
	e.want(tok, "GET", "/v2/docker-hosted/demo/app/manifests/2", "", 404)
	if _, body, _ := e.reg(tok, "GET", "/v2/docker-hosted/demo/app/tags/list", ""); body != `{"name":"docker-hosted/demo/app","tags":["1"]}`+"\n" {
		t.Fatalf("tags: %s", body)
	}

	// Scope enforcement: a pull token cannot push; another image needs its own scope.
	pull := e.token("repository:docker-hosted/demo/app:pull")
	if code, _, h := e.reg(pull, "POST", "/v2/docker-hosted/demo/app/blobs/uploads/", ""); code != 401 || !strings.Contains(h.Get("WWW-Authenticate"), "pull,push") {
		t.Fatalf("push with pull token: %d", code)
	}
	if code, _, _ := e.reg(tok, "GET", "/v2/docker-hosted/other/manifests/1", ""); code != 401 {
		t.Fatalf("other image: %d", code)
	}

	// Cross-repository mount.
	both := e.token("repository:docker-other/demo/app:pull,push", "repository:docker-hosted/demo/app:pull")
	e.want(both, "POST", "/v2/docker-other/demo/app/blobs/uploads/?mount="+digest("layer")+"&from=docker-hosted/demo/app", "", 201)
	e.want(both, "HEAD", "/v2/docker-other/demo/app/blobs/"+digest("layer"), "", 200)
	if n := e.Count(`SELECT count(*) FROM audit_log WHERE action = 'content.upload'`); n != 2 {
		t.Fatalf("upload audit rows: %d", n)
	}
}

func TestProxyGroupAndGC(t *testing.T) {
	e := setup(t)
	tok := e.token("repository:docker-public/lib/x:pull,push")
	up := manifest("up-config", "up-layer")
	_, body, h := e.reg(tok, "GET", "/v2/docker-public/lib/x/manifests/3", "")
	if body != up || h.Get("Docker-Content-Digest") != digest(up) {
		t.Fatalf("proxied manifest: %q %v", body, h)
	}
	e.want(tok, "GET", "/v2/docker-public/lib/x/manifests/"+digest(up), "", 200)
	e.want(tok, "GET", "/v2/docker-public/lib/x/blobs/"+digest("up-layer"), "", 200)
	e.want(tok, "GET", "/v2/docker-public/lib/x/blobs/"+digest("tampered"), "", 502)
	if _, body, _ := e.reg(tok, "GET", "/v2/docker-public/lib/x/tags/list?n=1", ""); !strings.Contains(body, `"tags":["3"]`) {
		t.Fatalf("group tags: %s", body)
	}
	// The group grants no push.
	if code, _, _ := e.reg(tok, "POST", "/v2/docker-public/lib/x/blobs/uploads/", ""); code != 401 {
		t.Fatalf("push to group: %d", code)
	}

	// GC: an old layer no manifest references goes; referenced ones stay.
	ht := e.token("repository:docker-hosted/demo/app:pull,push")
	e.want(ht, "POST", "/v2/docker-hosted/demo/app/blobs/uploads/?digest="+digest("c"), "c", 201)
	e.want(ht, "POST", "/v2/docker-hosted/demo/app/blobs/uploads/?digest="+digest("l"), "l", 201)
	e.want(ht, "POST", "/v2/docker-hosted/demo/app/blobs/uploads/?digest="+digest("orphan"), "orphan", 201)
	e.want(ht, "PUT", "/v2/docker-hosted/demo/app/manifests/1", manifest("c", "l"), 201, "Content-Type", ociType)
	e.Pool.Exec(context.Background(), `UPDATE asset SET created_at = now() - interval '2 days'`)
	_, removed, err := e.mod.GC(context.Background())
	if err != nil || removed != 1 {
		t.Fatalf("gc: %d %v", removed, err)
	}
	e.want(ht, "HEAD", "/v2/docker-hosted/demo/app/blobs/"+digest("l"), "", 200)
	e.want(ht, "HEAD", "/v2/docker-hosted/demo/app/blobs/"+digest("orphan"), "", 404)
}
