package apk_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"rsg/internal/repository/cleanup"
	"rsg/internal/repository/format/apk"
	"rsg/internal/repository/format/formattest"
	"rsg/internal/repository/repo"
	"rsg/internal/security/audit"
)

func gz(files ...string) []byte { // name, body pairs
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	tw := tar.NewWriter(zw)
	for i := 0; i < len(files); i += 2 {
		tw.WriteHeader(&tar.Header{Name: files[i], Mode: 0o644, Size: int64(len(files[i+1])), Typeflag: tar.TypeReg})
		tw.Write([]byte(files[i+1]))
	}
	tw.Flush() // cut, as abuild writes the control part
	zw.Close()
	return b.Bytes()
}

// pkg builds an .apk: signature, control (.PKGINFO) and data members.
func pkg(name, ver, arch, extra string) []byte {
	info := fmt.Sprintf("# generated\npkgname = %s\npkgver = %s\narch = %s\nsize = 4096\npkgdesc = demo package\ndepend = so:libc.musl-x86_64.so.1\n%s", name, ver, arch, extra)
	out := gz(".SIGN.RSA.packager.rsa.pub", "sig")
	out = append(out, gz(".PKGINFO", info)...)
	return append(out, gz("usr/bin/"+name, "#!/bin/sh\necho "+name+"\n")...)
}

func pubPEM(k *rsa.PublicKey) string {
	der, _ := x509.MarshalPKIXPublicKey(k)
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
}

func record(t *testing.T, p []byte) apk.Record {
	t.Helper()
	r, err := apk.ReadPackage(p)
	if err != nil {
		t.Fatal(err)
	}
	return r.Record
}

// index fetches and verifies a repository's index with its own public key.
func index(t *testing.T, e *formattest.Env, repoName, arch string) map[string]apk.Record {
	t.Helper()
	pub, err := repo.ParsePublicKey(e.Want("GET", "/repo/"+repoName+"/test-key.rsa.pub", "", 200))
	if err != nil {
		t.Fatal(err)
	}
	b := e.Want("GET", "/repo/"+repoName+"/"+arch+"/APKINDEX.tar.gz", "", 200)
	_, text, err := apk.ReadArchive([]byte(b), []*rsa.PublicKey{pub})
	if err != nil {
		t.Fatalf("%s index: %v", repoName, err)
	}
	m := map[string]apk.Record{}
	for _, r := range apk.ParseText(text) {
		m[r.File()] = r
	}
	return m
}

func signing(key string) *repo.Signing { return &repo.Signing{Key: key} }

type upstreamFiles struct {
	key   *rsa.PrivateKey
	files map[string][]byte
}

func newUpstream(t *testing.T) *upstreamFiles {
	k, _ := rsa.GenerateKey(rand.Reader, 2048)
	u := &upstreamFiles{key: k, files: map[string][]byte{}}
	curl := pkg("curl", "8.0-r0", "x86_64", "")
	evil := pkg("evil", "1.0-r0", "x86_64", "")
	recs := []apk.Record{record(t, curl), record(t, evil)}
	u.files["/x86_64/curl-8.0-r0.apk"] = curl
	u.files["/x86_64/evil-1.0-r0.apk"] = pkg("evil", "1.0-r0", "x86_64", "install_if = backdoor\n") // differs from the index
	idx, err := apk.WriteArchive("upstream", apk.RenderText(recs), k, "upstream.rsa.pub")
	if err != nil {
		t.Fatal(err)
	}
	u.files["/x86_64/APKINDEX.tar.gz"] = idx
	return u
}

func (u *upstreamFiles) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if b, ok := u.files[r.URL.Path]; ok {
		w.Write(b)
		return
	}
	http.NotFound(w, r)
}

func setup(t *testing.T) (*formattest.Env, *upstreamFiles) {
	up := newUpstream(t)
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	e := formattest.New(t, apk.New(), "", up,
		&repo.Repository{Name: "apk-hosted", Format: "apk", Type: "hosted", Hosted: &repo.Hosted{WritePolicy: "allow_once"}, Signing: signing("test-key")},
		&repo.Repository{Name: "apk-proxy", Format: "apk", Type: "proxy", Proxy: &repo.Proxy{URL: formattest.Upstream},
			Signing: &repo.Signing{Key: "test-key", UpstreamKeys: []string{pubPEM(&other.PublicKey), pubPEM(&up.key.PublicKey)}}},
		&repo.Repository{Name: "apk-untrusted", Format: "apk", Type: "proxy", Proxy: &repo.Proxy{URL: formattest.Upstream},
			Signing: &repo.Signing{Key: "test-key", UpstreamKeys: []string{pubPEM(&other.PublicKey)}}},
		&repo.Repository{Name: "apk-all", Format: "apk", Type: "group", Members: []string{"apk-hosted", "apk-proxy"}, Signing: signing("test-key")},
	)
	return e, up
}

func TestHosted(t *testing.T) {
	e, _ := setup(t)
	hello := pkg("hello", "1.0-r0", "x86_64", "")
	if got := e.Want("PUT", "/repo/apk-hosted/hello.apk", string(hello), 201); !strings.Contains(got, "/x86_64/hello-1.0-r0.apk") {
		t.Fatalf("upload: %s", got)
	}
	e.Want("PUT", "/repo/apk-hosted/x86_64/hello-1.0-r0.apk", string(hello), 409)
	e.Want("PUT", "/repo/apk-hosted/aarch64/hello-1.0-r0.apk", string(pkg("hello", "1.1-r0", "x86_64", "")), 400)
	for _, bad := range [][]byte{[]byte("not gzip"), gz("data", "x"), pkg("bad/name", "1", "x86_64", ""), pkg("x", "", "x86_64", "")} {
		e.Want("PUT", "/repo/apk-hosted/bad.apk", string(bad), 400)
	}
	e.Want("PUT", "/repo/apk-hosted/doc.apk", string(pkg("hello-doc", "1.0-r0", "noarch", "")), 201)
	if c, _, _ := e.Do("PUT", "/repo/apk-hosted/x.apk", string(hello), "Authorization", ""); c != 401 {
		t.Fatalf("anonymous upload: %d", c)
	}

	idx := index(t, e, "apk-hosted", "x86_64")
	h := idx["hello-1.0-r0.apk"]
	if h.Get("C") != record(t, hello).Get("C") || h.Get("T") != "demo package" || h.Get("D") != "so:libc.musl-x86_64.so.1" {
		t.Fatalf("record: %v", h)
	}
	if d := idx["hello-doc-1.0-r0.apk"]; d.Get("A") != "x86_64" { // noarch is listed under the index's architecture
		t.Fatalf("noarch record: %v", d)
	}
	if got := e.Want("GET", "/repo/apk-hosted/x86_64/hello-1.0-r0.apk", "", 200); got != string(hello) {
		t.Fatal("download differs")
	}
	e.Want("GET", "/repo/apk-hosted/x86_64/hello-doc-1.0-r0.apk", "", 200)
	e.Want("GET", "/repo/apk-hosted/aarch64/hello-1.0-r0.apk", "", 404)
	e.Want("GET", "/repo/apk-hosted/x86_64/other.txt", "", 404)

	e.Want("DELETE", "/repo/apk-hosted/x86_64/hello-1.0-r0.apk", "", 204)
	if _, ok := index(t, e, "apk-hosted", "x86_64")["hello-1.0-r0.apk"]; ok {
		t.Fatal("deleted package still listed")
	}
	if n := e.Count(`SELECT count(*) FROM audit_log WHERE action IN ('content.upload', 'content.delete') AND target_id LIKE 'apk-hosted/%'`); n != 3 {
		t.Fatalf("audit rows: %d", n)
	}

	// A cleanup run removes the asset; the reindexer drops its record.
	ctx := context.Background()
	rp, _ := e.Svc.Repos.Get(ctx, "apk-hosted")
	e.Svc.Assets.Delete(ctx, rp.ID, "/noarch/hello-doc-1.0-r0.apk")
	if err := apk.Reindex(ctx, e.Svc, "apk-hosted", cleanup.Removed{Names: [][2]string{{"noarch", "hello-doc"}}}); err != nil {
		t.Fatal(err)
	}
	if len(index(t, e, "apk-hosted", "x86_64")) != 0 {
		t.Fatal("cleanup left records")
	}
}

func TestProxyGroup(t *testing.T) {
	e, up := setup(t)
	e.Want("PUT", "/repo/apk-hosted/hello.apk", string(pkg("hello", "1.0-r0", "x86_64", "")), 201)

	idx := index(t, e, "apk-proxy", "x86_64") // re-signed with the gateway key
	if len(idx) != 2 || idx["curl-8.0-r0.apk"].Get("C") != record(t, up.files["/x86_64/curl-8.0-r0.apk"]).Get("C") {
		t.Fatalf("proxy index: %v", idx)
	}
	if got := e.Want("GET", "/repo/apk-proxy/x86_64/curl-8.0-r0.apk", "", 200); got != string(up.files["/x86_64/curl-8.0-r0.apk"]) {
		t.Fatal("proxied package differs")
	}
	if got := e.Want("GET", "/repo/apk-proxy/x86_64/evil-1.0-r0.apk", "", 502); !strings.Contains(got, "index checksum") {
		t.Fatalf("mismatched package: %s", got)
	}
	e.Want("GET", "/repo/apk-proxy/x86_64/absent-1.0-r0.apk", "", 404)
	if got := e.Want("GET", "/repo/apk-untrusted/x86_64/APKINDEX.tar.gz", "", 502); !strings.Contains(got, "does not verify") {
		t.Fatalf("untrusted index: %s", got)
	}
	e.Want("GET", "/repo/apk-untrusted/x86_64/curl-8.0-r0.apk", "", 502)

	all := index(t, e, "apk-all", "x86_64")
	if len(all) != 3 || all["hello-1.0-r0.apk"] == nil || all["curl-8.0-r0.apk"] == nil {
		t.Fatalf("group index: %v", all)
	}
	e.Want("GET", "/repo/apk-all/x86_64/curl-8.0-r0.apk", "", 200)
	e.Want("GET", "/repo/apk-all/x86_64/hello-1.0-r0.apk", "", 200)
	e.Want("PUT", "/repo/apk-all/x.apk", "x", 405)

	// Dropping the trusted upstream key takes effect at once.
	ctx := context.Background()
	rp, _ := e.Svc.Repos.Get(ctx, "apk-proxy")
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	rp.Signing.UpstreamKeys = []string{pubPEM(&other.PublicKey)}
	if err := e.Svc.Repos.Update(ctx, "apk-proxy", rp, audit.Entry{Actor: "t"}); err != nil {
		t.Fatal(err)
	}
	e.Want("GET", "/repo/apk-proxy/x86_64/APKINDEX.tar.gz", "", 502)
	e.Want("GET", "/repo/apk-proxy/x86_64/curl-8.0-r0.apk", "", 502)
}

// TestPolicy: a blocked package stays listed and answers 403 (specs 044,
// 045); components are keyed by origin.
func TestPolicy(t *testing.T) {
	up := newUpstream(t)
	e := formattest.New(t, apk.New(), "1.1-r0", up,
		&repo.Repository{Name: "apk-hosted", Format: "apk", Type: "hosted", Hosted: &repo.Hosted{WritePolicy: "allow"}, Signing: signing("test-key")},
		&repo.Repository{Name: "apk-all", Format: "apk", Type: "group", Members: []string{"apk-hosted"}, Signing: signing("test-key")},
	)
	e.Want("PUT", "/repo/apk-hosted/a.apk", string(pkg("libhello", "1.0-r0", "x86_64", "origin = hello\n")), 201)
	e.Want("PUT", "/repo/apk-hosted/b.apk", string(pkg("libhello", "1.1-r0", "x86_64", "origin = hello\n")), 201)
	for _, name := range []string{"apk-hosted", "apk-all"} {
		idx := index(t, e, name, "x86_64")
		if _, ok := idx["libhello-1.1-r0.apk"]; !ok || len(idx) != 2 {
			t.Fatalf("%s index: %v", name, idx)
		}
		e.Want("GET", "/repo/"+name+"/x86_64/libhello-1.1-r0.apk", "", 403)
		e.Want("GET", "/repo/"+name+"/x86_64/libhello-1.0-r0.apk", "", 200)
	}
	if n := e.Count(`SELECT count(*) FROM component WHERE namespace = 'hello' AND name = 'libhello'`); n != 2 {
		t.Fatalf("components by origin: %d", n)
	}
}
