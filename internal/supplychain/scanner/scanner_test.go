package scanner

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsg/internal/platform/dbtest"
	"rsg/internal/security/audit"
)

func layer(files map[string]string) []byte {
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	tw := tar.NewWriter(zw)
	for name, body := range files {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg})
		io.WriteString(tw, body)
	}
	tw.Close()
	zw.Close()
	return b.Bytes()
}

// fakeRegistry serves one artifact per repository behind a Bearer challenge.
type fakeRegistry struct {
	blobs  map[string][]byte // repo → layer
	digest map[string]string // repo → digest named in the manifest
	media  map[string]string
	pulls  int
}

func (f *fakeRegistry) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/token" {
		io.WriteString(w, `{"token":"t0k"}`)
		return
	}
	if r.Header.Get("Authorization") != "Bearer t0k" {
		w.Header().Set("WWW-Authenticate", `Bearer realm="http://`+r.Host+`/token",service="fake"`)
		w.WriteHeader(401)
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/v2/")
	if repo, _, ok := strings.Cut(rest, "/manifests/"); ok {
		fmt.Fprintf(w, `{"layers":[{"mediaType":%q,"digest":%q}]}`, f.media[repo], f.digest[repo])
		return
	}
	if repo, _, ok := strings.Cut(rest, "/blobs/"); ok {
		f.pulls++
		w.Write(f.blobs[repo])
		return
	}
	w.WriteHeader(404)
}

func (f *fakeRegistry) set(repo, media string, l []byte) {
	s := sha256.Sum256(l)
	f.blobs[repo], f.digest[repo], f.media[repo] = l, "sha256:"+hex.EncodeToString(s[:]), media
}

func TestSync(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.Pool(t)
	fr := &fakeRegistry{blobs: map[string][]byte{}, digest: map[string]string{}, media: map[string]string{}}
	srv := httptest.NewServer(fr)
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	s, err := New(pool, slog.Default(), "trivy", filepath.Join(dir, "scanner"), filepath.Join(dir, "tmp"),
		func() (*http.Client, error) { return srv.Client(), nil })
	if err != nil {
		t.Fatal(err)
	}
	host := strings.TrimPrefix(srv.URL, "http://")
	if _, err := s.Save(ctx, Settings{DBRepository: host + "/a/db:2", JavaDBRepository: host + "/a/java:1"}, audit.Entry{}); err != nil {
		t.Fatal(err)
	}
	logf := func(string, ...any) {}
	db := layer(map[string]string{"trivy.db": "v1", "metadata.json": `{"Version":2}`, "../../evil": "x"})
	java := layer(map[string]string{"trivy-java.db": "j1", "metadata.json": `{"Version":1}`})
	fr.set("a/db", artifacts[0].mediaType, db)
	fr.set("a/java", artifacts[1].mediaType, java)

	changed, err := s.Sync(ctx, logf)
	if err != nil || !changed || !s.Ready() {
		t.Fatalf("first sync: %v %v %v", changed, err, s.Ready())
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "scanner", "db", "trivy.db")); string(b) != "v1" {
		t.Fatalf("db: %q", b)
	}
	if _, err := os.Stat(filepath.Join(dir, "evil")); err == nil {
		t.Fatal("a path outside the database was written")
	}
	if ok, at := s.DBState(); !ok || at == nil {
		t.Fatalf("state: %v %v", ok, at)
	}

	// Unchanged: nothing downloaded.
	pulls := fr.pulls
	if changed, err := s.Sync(ctx, logf); err != nil || changed || fr.pulls != pulls {
		t.Fatalf("unchanged sync: %v %v %d", changed, err, fr.pulls-pulls)
	}

	// A wrong schema version or a corrupt layer keeps the database in use.
	fr.set("a/db", artifacts[0].mediaType, layer(map[string]string{"trivy.db": "v3", "metadata.json": `{"Version":3}`}))
	if _, err := s.Sync(ctx, logf); err == nil || !strings.Contains(err.Error(), "schema version 3") {
		t.Fatalf("version: %v", err)
	}
	good := layer(map[string]string{"trivy.db": "v2", "metadata.json": `{"Version":2}`})
	fr.set("a/db", artifacts[0].mediaType, good)
	fr.blobs["a/db"] = layer(map[string]string{"trivy.db": "tampered", "metadata.json": `{"Version":2}`})
	if _, err := s.Sync(ctx, logf); err == nil || !strings.Contains(err.Error(), "digest") {
		t.Fatalf("digest: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "scanner", "db", "trivy.db")); string(b) != "v1" {
		t.Fatalf("db after failures: %q", b)
	}
	st, _ := s.syncStatus(ctx)
	if st.Status != "failed" {
		t.Fatalf("status: %+v", st)
	}

	// A good update replaces it.
	fr.blobs["a/db"] = good
	if changed, err := s.Sync(ctx, logf); err != nil || !changed {
		t.Fatalf("update: %v %v", changed, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "scanner", "db", "trivy.db")); string(b) != "v2" {
		t.Fatalf("db: %q", b)
	}

	// Another replica (spec 054) lacks the recorded databases: it is stale,
	// downloads them, and that is no change worth a rescan.
	s2, err := New(pool, slog.Default(), "trivy", filepath.Join(dir, "scanner2"), filepath.Join(dir, "tmp"),
		func() (*http.Client, error) { return srv.Client(), nil })
	if err != nil {
		t.Fatal(err)
	}
	if stale, err := s2.Stale(ctx); err != nil || !stale {
		t.Fatalf("new replica: %v %v", stale, err)
	}
	if changed, err := s2.Sync(ctx, logf); err != nil || changed || !s2.Ready() {
		t.Fatalf("new replica sync: %v %v %v", changed, err, s2.Ready())
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "scanner2", "db", "trivy.db")); string(b) != "v2" {
		t.Fatalf("new replica db: %q", b)
	}
	for _, sc := range []*Scanner{s, s2} {
		if stale, err := sc.Stale(ctx); err != nil || stale {
			t.Fatalf("after sync: %v %v", stale, err)
		}
	}

	// Another artifact type is refused.
	fr.set("a/java", "application/vnd.oci.image.layer.v1.tar+gzip", java)
	if _, err := s.Sync(ctx, logf); err == nil || !strings.Contains(err.Error(), "not a java-db artifact") {
		t.Fatalf("media type: %v", err)
	}
}

func TestParse(t *testing.T) {
	if _, err := parse([]byte(`{"Results":[]}`)); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("empty: %v", err)
	}
	r, err := parse([]byte(`{"Metadata":{"OS":{"Family":"debian","Name":"9.13","EOSL":true}},"Results":[{"Target":"t","Packages":[{}],
		"Vulnerabilities":[{"VulnerabilityID":"CVE-1","PkgName":"p","Severity":"","SeveritySource":"nvd","CVSS":{"nvd":{"V3Score":0}}}]}]}`))
	if err != nil || r.OS != "debian 9.13" || !r.EOSL || r.Packages != 1 || r.Findings[0].Severity != "UNKNOWN" || r.Findings[0].CVSS != nil {
		t.Fatalf("parse: %+v %v", r, err)
	}
}

func TestScoreAndMatches(t *testing.T) {
	type v3 = struct {
		V3Score float64 `json:"V3Score"`
	}
	for _, c := range []struct {
		cvss   map[string]v3
		source string
		want   float64
	}{
		{map[string]v3{"debian": {9.1}, "nvd": {9.8}}, "debian", 9.1},
		{map[string]v3{"nvd": {7.5}, "redhat": {8.0}}, "debian", 7.5},
		{map[string]v3{"redhat": {6.1}, "ghsa": {5.0}}, "debian", 6.1},
		{map[string]v3{}, "debian", 0},
	} {
		got := score(c.cvss, c.source)
		if (got == nil) != (c.want == 0) || (got != nil && *got != c.want) {
			t.Errorf("%v from %s: %v, want %v", c.cvss, c.source, got, c.want)
		}
	}
	ms := Matches(&Result{Findings: []Finding{
		{ID: "CVE-1", Package: "a", Version: "1"},
		{ID: "CVE-1", Package: "b", Version: "1", Fixed: "2"},
		{ID: "CVE-1", Package: "c", Version: "1", Fixed: "3"},
		{ID: "CVE-2", Package: "d", Version: "1"},
	}})
	if len(ms) != 2 || ms[0].Package != "b 1" || !ms[0].HasFix || ms[1].Package != "d 1" || ms[1].HasFix {
		t.Fatalf("matches: %+v", ms)
	}
}
