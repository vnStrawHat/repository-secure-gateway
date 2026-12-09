package helm_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"rsg/internal/repository/cleanup"
	"rsg/internal/repository/format/formattest"
	"rsg/internal/repository/format/helm"
	"rsg/internal/repository/repo"
	"rsg/internal/security/audit"
)

// chart packages a chart whose Chart.yaml is chartYAML.
func chart(t *testing.T, dir, chartYAML string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for name, body := range map[string]string{dir + "/Chart.yaml": chartYAML, dir + "/values.yaml": "replicas: 1\n"} {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg})
		tw.Write([]byte(body))
	}
	tw.Close()
	zw.Close()
	return buf.Bytes()
}

func simple(name, ver string) string {
	return fmt.Sprintf("apiVersion: v2\nname: %s\nversion: %s\nappVersion: 1.10\ndescription: demo\n", name, ver)
}

type index struct {
	Entries map[string][]map[string]any
}

func readIndex(t *testing.T, e *formattest.Env, repo string, hdr ...string) index {
	t.Helper()
	code, body, _ := e.Do("GET", "/repo/"+repo+"/index.yaml", "", hdr...)
	if code != 200 {
		t.Fatalf("%s index: %d %s", repo, code, body)
	}
	var idx index
	if err := json.Unmarshal([]byte(body), &idx); err != nil {
		t.Fatalf("index: %v\n%s", err, body)
	}
	return idx
}

func versions(idx index, name string) string {
	var vs []string
	for _, e := range idx.Entries[name] {
		vs = append(vs, e["version"].(string))
	}
	return strings.Join(vs, ",")
}

func sum(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func setup(t *testing.T) (*formattest.Env, map[string][]byte) {
	files := map[string][]byte{
		"web-1.0.0": chart(t, "web", simple("web", "1.0.0")),
		"web-6.6.6": chart(t, "web", simple("web", "6.6.6")),
		"db-2.0.0":  chart(t, "db", simple("db", "2.0.0")),
	}
	// Charts on another host than the index, as public repositories often do.
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if b, ok := files[strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/dl/"), ".tgz")]; ok {
			w.Write(b)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(cdn.Close)
	up := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/index.yaml" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `apiVersion: v1
entries:
  web:
  - name: web
    version: 1.0.0
    appVersion: 1.10
    x-custom: keep
    deprecated: false
    urls: [%[1]s/dl/web-1.0.0.tgz]
    digest: %[2]s
  - name: web
    version: 6.6.6
    urls: [%[1]s/dl/web-6.6.6.tgz]
  db:
  - name: db
    version: 2.0.0
    urls: [%[1]s/dl/db-2.0.0.tgz]
    digest: %[3]s
  broken:
  - name: broken
    version: latest
    urls: [x.tgz]
  - name: broken
    version: 1.0.0
`, cdn.URL, sum(files["web-1.0.0"]), strings.Repeat("0", 64))
	})
	e := formattest.New(t, helm.New(), "6.6.6", up,
		&repo.Repository{Name: "helm-hosted", Format: "helm", Type: "hosted", Hosted: &repo.Hosted{WritePolicy: "allow_once"}},
		&repo.Repository{Name: "helm-proxy", Format: "helm", Type: "proxy", Proxy: &repo.Proxy{URL: formattest.Upstream}},
		&repo.Repository{Name: "helm-all", Format: "helm", Type: "group", Members: []string{"helm-hosted", "helm-proxy"}},
	)
	return e, files
}

func TestHosted(t *testing.T) {
	e, _ := setup(t)
	app := chart(t, "app", simple("app", "0.1.0"))
	if got := e.Want("PUT", "/repo/helm-hosted/app-0.1.0.tgz", string(app), 201); !strings.Contains(got, "/charts/app/app-0.1.0.tgz") {
		t.Fatalf("upload: %s", got)
	}
	e.Want("PUT", "/repo/helm-hosted/again.tgz", string(app), 409)
	e.Want("PUT", "/repo/helm-hosted/charts/app/app-9.9.9.tgz", string(app), 400) // path and archive disagree
	for _, bad := range []string{
		string(chart(t, "x", "apiVersion: v2\nname: bad/name\nversion: 1.0.0\n")),
		string(chart(t, "x", "apiVersion: v2\nname: x\nversion: latest\n")),
		string(chart(t, "x", "name: x\nversion: 1.0.0\n")),
		string(chart(t, "x/sub", simple("x", "1.0.0"))), // not in the top directory
		"not a chart",
	} {
		e.Want("PUT", "/repo/helm-hosted/x.tgz", bad, 400)
	}
	e.Want("PUT", "/repo/helm-hosted/app-0.2.0.tgz", string(chart(t, "app", simple("app", "0.2.0"))), 201)

	idx := readIndex(t, e, "helm-hosted")
	if versions(idx, "app") != "0.2.0,0.1.0" {
		t.Fatalf("index: %+v", idx)
	}
	first := idx.Entries["app"][1]
	if first["digest"] != sum(app) || first["urls"].([]any)[0] != "charts/app/app-0.1.0.tgz" || first["appVersion"] != "1.10" {
		t.Fatalf("entry: %v", first)
	}
	if got := e.Want("GET", "/repo/helm-hosted/charts/app/app-0.1.0.tgz", "", 200); got != string(app) {
		t.Fatal("download differs")
	}
	e.Want("DELETE", "/repo/helm-hosted/charts/app/app-0.1.0.tgz", "", 204)
	e.Want("DELETE", "/repo/helm-hosted/charts/app/app-0.1.0.tgz", "", 404)
	if v := versions(readIndex(t, e, "helm-hosted"), "app"); v != "0.2.0" {
		t.Fatalf("after delete: %s", v)
	}
	e.Want("PUT", "/repo/helm-proxy/a.tgz", string(app), 405)

	// Cleanup drops the entry with the archive.
	store := cleanup.New(e.Pool)
	store.Reindex = map[string]func(context.Context, string, cleanup.Removed) error{
		"helm": func(ctx context.Context, r string, rm cleanup.Removed) error { return helm.Reindex(ctx, e.Svc, r, rm) },
	}
	ctx := context.Background()
	re := "/app-"
	if err := store.Save(ctx, cleanup.Policy{Name: "all", Format: "helm", PathRegex: &re, Repositories: []string{"helm-hosted"}}, true, audit.Entry{Actor: "t"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Run(ctx, func(string, ...any) {}); err != nil {
		t.Fatal(err)
	}
	if v := versions(readIndex(t, e, "helm-hosted"), "app"); v != "" {
		t.Fatalf("after cleanup: %s", v)
	}
}

func TestProxyGroup(t *testing.T) {
	e, files := setup(t)
	idx := readIndex(t, e, "helm-proxy")
	if versions(idx, "web") != "1.0.0" || idx.Entries["broken"] != nil {
		t.Fatalf("proxy index: %+v", idx.Entries)
	}
	web := idx.Entries["web"][0]
	if web["appVersion"] != "1.10" || web["x-custom"] != "keep" || web["deprecated"] != false || web["urls"].([]any)[0] != "charts/web/web-1.0.0.tgz" {
		t.Fatalf("entry fidelity: %v", web)
	}
	if got := e.Want("GET", "/repo/helm-proxy/charts/web/web-1.0.0.tgz", "", 200); got != string(files["web-1.0.0"]) {
		t.Fatal("proxied chart differs")
	}
	e.Want("GET", "/repo/helm-proxy/charts/web/web-6.6.6.tgz", "", 403) // blocked by policy
	e.Want("GET", "/repo/helm-proxy/charts/db/db-2.0.0.tgz", "", 502)   // digest mismatch
	e.Want("GET", "/repo/helm-proxy/charts/web/web-9.0.0.tgz", "", 404)

	e.Want("PUT", "/repo/helm-hosted/web.tgz", string(chart(t, "web", simple("web", "1.1.0"))), 201)
	if v := versions(readIndex(t, e, "helm-all"), "web"); v != "1.1.0,1.0.0" {
		t.Fatalf("group index: %s", v)
	}
	e.Want("GET", "/repo/helm-all/charts/web/web-1.0.0.tgz", "", 200)
	e.Want("GET", "/repo/helm-all/charts/web/web-1.1.0.tgz", "", 200)

	// A scoped user reads the index and sees only charts in scope.
	e.ScopedUser("dev", "dev-password-1", "helm-*", "helm", []string{"browse", "read"}, []string{"/index.yaml", "/charts/db/**"})
	auth := formattest.Basic("dev", "dev-password-1")
	scoped := readIndex(t, e, "helm-all", "Authorization", auth)
	if scoped.Entries["web"] != nil || scoped.Entries["db"] == nil {
		t.Fatalf("scoped index: %+v", scoped.Entries)
	}
	if code, _, _ := e.Do("GET", "/repo/helm-all/charts/web/web-1.0.0.tgz", "", "Authorization", auth); code != 403 {
		t.Fatalf("chart out of scope: %d", code)
	}
}

func TestParseIndex(t *testing.T) {
	if _, err := helm.ParseIndex([]byte("a: &a [x, x]\nb: [*a, *a]")); err == nil {
		t.Error("aliases accepted")
	}
	idx, err := helm.ParseIndex([]byte(`{"apiVersion":"v1","entries":{"x":[{"name":"x","version":"v1.2.3","urls":["x.tgz"]}]}}`))
	if err != nil || idx["x"][0].Version != "v1.2.3" {
		t.Fatalf("json index: %v %v", idx, err)
	}
	_ = io.Discard
}
