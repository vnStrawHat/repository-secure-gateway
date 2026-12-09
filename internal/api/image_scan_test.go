package api_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsg/internal/platform/task"
	"rsg/internal/supplychain/scanner/scannertest"
)

// fakeReport is what the fake scanner prints: a critical advisory on two
// packages, and a medium one without a fix. The score is the severity
// source's (the vendor's, not the higher NVD one), else NVD's.
const fakeReport = `{"Metadata":{"OS":{"Family":"debian","Name":"12.15"}},"Results":[
 {"Target":"img (debian 12.15)","Class":"os-pkgs","Packages":[{},{},{}],"Vulnerabilities":[
  {"VulnerabilityID":"CVE-2024-0001","PkgName":"libssl3","InstalledVersion":"3.0.11-1~deb12u2","FixedVersion":"3.0.15-1~deb12u1","Status":"fixed",
   "Severity":"CRITICAL","SeveritySource":"debian","CVSS":{"debian":{"V3Score":9.1},"nvd":{"V3Score":9.8}}},
  {"VulnerabilityID":"CVE-2024-0001","PkgName":"openssl","InstalledVersion":"3.0.11-1~deb12u2","FixedVersion":"3.0.15-1~deb12u1","Status":"fixed",
   "Severity":"CRITICAL","SeveritySource":"debian"},
  {"VulnerabilityID":"CVE-2024-0002","PkgName":"zlib1g","InstalledVersion":"1:1.2.13.dfsg-1","Status":"will_not_fix",
   "Severity":"MEDIUM","SeveritySource":"debian","CVSS":{"nvd":{"V3Score":9.0}}}]}]}`

// scannerFiles writes the fake scanner's report (none when report is "")
// and, with db, both database metadata files.
func scannerFiles(t *testing.T, e *env, db bool, report string) {
	t.Helper()
	dir := filepath.Join(e.dir, "scanner")
	if db {
		for _, name := range []string{"db", "java-db"} {
			os.MkdirAll(filepath.Join(dir, name), 0o750)
			os.WriteFile(filepath.Join(dir, name, "metadata.json"), []byte(`{"Version":1,"DownloadedAt":"2026-01-01T00:00:00Z"}`), 0o640)
		}
	}
	os.Remove(filepath.Join(dir, scannertest.Report))
	if report != "" {
		os.WriteFile(filepath.Join(dir, scannertest.Report), []byte(report), 0o640)
	}
}

// registry pushes and pulls through the registry API with a token.
type registry struct {
	e     *env
	token string
}

func newRegistry(t *testing.T, e *env, scope string) *registry {
	t.Helper()
	req, _ := http.NewRequest("GET", e.url+"/auth/token?service=rsg&scope="+scope, nil)
	req.SetBasicAuth("admin", e.pw)
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("token: %v %v", res.Status, err)
	}
	defer res.Body.Close()
	var out struct{ Token string }
	json.NewDecoder(res.Body).Decode(&out)
	return &registry{e, out.Token}
}

// claims returns the payload of the registry token.
func (g *registry) claims(t *testing.T) string {
	parts := strings.Split(g.token, ".")
	b, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (g *registry) do(method, path, contentType string, body []byte) (int, []byte) {
	req, _ := http.NewRequest(method, g.e.url+path, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+g.token)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Accept", "application/vnd.docker.distribution.manifest.v2+json, application/vnd.oci.image.index.v1+json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		g.e.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, b
}

func digestOf(b []byte) string {
	s := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(s[:])
}

// pushImage pushes a one-layer image with files as its filesystem and
// returns the manifest digest.
func (g *registry) pushImage(t *testing.T, repoImage, tag string, files map[string]string) string {
	t.Helper()
	var lb bytes.Buffer
	zw := gzip.NewWriter(&lb)
	tw := tar.NewWriter(zw)
	for name, body := range files {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg})
		io.WriteString(tw, body)
	}
	tw.Close()
	zw.Close()
	layer, config := lb.Bytes(), []byte(`{"architecture":"amd64","os":"linux","rootfs":{"type":"layers"}}`)
	for _, b := range [][]byte{layer, config} {
		if code, out := g.do("POST", "/v2/"+repoImage+"/blobs/uploads/?digest="+digestOf(b), "application/octet-stream", b); code != 201 {
			t.Fatalf("blob upload: %d %s", code, out)
		}
	}
	mf := []byte(fmt.Sprintf(`{"schemaVersion":2,"mediaType":"application/vnd.docker.distribution.manifest.v2+json",
		"config":{"mediaType":"application/vnd.docker.container.image.v1+json","digest":%q,"size":%d},
		"layers":[{"mediaType":"application/vnd.docker.image.rootfs.diff.tar.gzip","digest":%q,"size":%d}]}`,
		digestOf(config), len(config), digestOf(layer), len(layer)))
	if code, out := g.do("PUT", "/v2/"+repoImage+"/manifests/"+tag, "application/vnd.docker.distribution.manifest.v2+json", mf); code != 201 {
		t.Fatalf("manifest: %d %s", code, out)
	}
	return digestOf(mf)
}

// runScans runs the queued scan jobs.
func runScans(t *testing.T, e *env) int {
	t.Helper()
	ctx := context.Background()
	rows, _ := e.pool.Query(ctx, `UPDATE job SET status = 'succeeded' WHERE type = 'docker-scan' AND status = 'queued' RETURNING payload`)
	var payloads [][]byte
	for rows.Next() {
		var p []byte
		rows.Scan(&p)
		payloads = append(payloads, p)
	}
	rows.Close()
	for _, p := range payloads {
		if err := e.reg.RunScan(ctx, &task.Job{Type: "docker-scan", Payload: p}); err != nil {
			t.Fatalf("scan: %v", err)
		}
	}
	return len(payloads)
}

func TestImageScan(t *testing.T) {
	e, _ := setup(t)
	code, out := e.admin("POST", "/api/v1/repositories", `{"name":"docker-hosted","format":"docker","type":"hosted","blob_store":"file-default"}`)
	expect(t, code, 201, "create", out)
	g := newRegistry(t, e, "repository:docker-hosted/app:push,pull&scope=repository:docker-hosted/old:push,pull")
	if strings.Contains(g.claims(t), "scn") {
		t.Fatal("a user token carries the scanner claim")
	}
	digest := g.pushImage(t, "docker-hosted/app", "1.0", map[string]string{"etc/os-release": "ID=debian\n"})

	report := func(image, ref string) map[string]any {
		t.Helper()
		code, out := e.admin("GET", "/api/v1/repositories/docker-hosted/image-scans?image="+image+"&ref="+ref, "")
		expect(t, code, 200, "report", out)
		return out["images"].([]any)[0].(map[string]any)
	}
	rescan := func(digest string) {
		t.Helper()
		code, out := e.admin("POST", "/api/v1/repositories/docker-hosted/image-scans/"+digest, "")
		expect(t, code, 202, "rescan", out)
		if n := runScans(t, e); n != 1 {
			t.Fatalf("rescan jobs: %d", n)
		}
	}

	// Pending until the job runs: served, and the report says so.
	if img := report("app", "1.0"); img["status"] != "pending" || img["digest"] != digest {
		t.Fatalf("pending: %v", img)
	}
	// Without the scanner databases: no-data, not clean.
	if n := runScans(t, e); n != 1 {
		t.Fatalf("queued scans: %d", n)
	}
	if img := report("app", digest); img["status"] != "no-data" {
		t.Fatalf("no database: %v", img)
	}
	scannerFiles(t, e, true, fakeReport)
	rescan(digest)
	img := report("app", digest)
	fs := img["findings"].([]any)
	if img["status"] != "scanned" || img["os"] != "debian 12.15" || img["packages"] != 3.0 || len(fs) != 2 {
		t.Fatalf("scanned: %v", img)
	}
	for _, f := range fs {
		f := f.(map[string]any)
		if want := map[string]any{"CVE-2024-0001": 9.1, "CVE-2024-0002": 9.0}[f["id"].(string)]; f["cvss"] != want {
			t.Fatalf("cvss of %s: %v, want %v", f["id"], f["cvss"], want)
		}
	}

	pull := func(method, ref string) int {
		code, _ := g.do(method, "/v2/docker-hosted/app/manifests/"+ref, "", nil)
		return code
	}
	// A package rule does not apply to images.
	code, out = e.admin("POST", "/api/v1/policy/rules", `{"name":"pkg-critical","min_severity":"CRITICAL","action":"block","enabled":true}`)
	expect(t, code, 201, "package rule", out)
	if c := pull("GET", "1.0"); c != 200 {
		t.Fatalf("package rule blocked an image: %d", c)
	}
	code, out = e.admin("POST", "/api/v1/policy/rules", `{"name":"img-critical","min_severity":"CRITICAL","action":"block","enabled":true,"scope":"images"}`)
	expect(t, code, 201, "image rule", out)
	for _, c := range []struct{ method, ref string }{{"GET", "1.0"}, {"GET", digest}, {"HEAD", digest}} {
		if got := pull(c.method, c.ref); got != 403 {
			t.Fatalf("%s %s: %d, want 403", c.method, c.ref, got)
		}
	}
	if _, body := g.do("GET", "/v2/docker-hosted/app/manifests/1.0", "", nil); !strings.Contains(string(body), "libssl3 3.0.11-1~deb12u2: CVE-2024-0001 (CRITICAL): rule img-critical") {
		t.Fatalf("reason: %s", body)
	}
	var audits int
	e.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = 'policy.block' AND target_type = 'image'`).Scan(&audits)
	if audits != 4 {
		t.Fatalf("image block audits: %d", audits)
	}
	// The scanner itself pulls a blocked image.
	rescan(digest)
	if img := report("app", digest); img["status"] != "scanned" {
		t.Fatalf("rescan of a blocked image: %v", img)
	}

	// An exception for the image and advisory lets digest pulls through too.
	code, out = e.admin("POST", "/api/v1/policy/exceptions", `{"format":"docker","package":"app","advisory_id":"CVE-2024-0001","reason":"patched in the app layer"}`)
	expect(t, code, 201, "exception", out)
	if a, b := pull("GET", digest), pull("GET", "1.0"); a != 200 || b != 200 {
		t.Fatalf("excepted pulls: %d %d", a, b)
	}

	// Findings of the tag, with the OS package.
	var n int
	var pkg string
	e.pool.QueryRow(context.Background(), `SELECT count(*), min(package) FROM finding f JOIN repository r ON r.id = f.repo_id WHERE r.name = 'docker-hosted'`).Scan(&n, &pkg)
	if n != 2 || pkg != "libssl3 3.0.11-1~deb12u2" {
		t.Fatalf("findings: %d %q", n, pkg)
	}

	// Nothing detected is not clean: unsupported. A scanner error: failed.
	old := g.pushImage(t, "docker-hosted/old", "11", map[string]string{"bin/sh": "x"})
	scannerFiles(t, e, false, `{"Results":[]}`)
	runScans(t, e)
	if img := report("old", "11"); img["status"] != "unsupported" {
		t.Fatalf("unsupported: %v", img)
	}
	scannerFiles(t, e, false, "")
	rescan(old)
	if img := report("old", "11"); img["status"] != "failed" || !strings.Contains(fmt.Sprint(img["error"]), "unable to inspect") {
		t.Fatalf("failed: %v", img)
	}
	scannerFiles(t, e, false, fakeReport)

	// An index is served; its child is checked on the digest pull.
	idx := []byte(fmt.Sprintf(`{"schemaVersion":2,"mediaType":"application/vnd.oci.image.index.v1+json",
		"manifests":[{"mediaType":"application/vnd.docker.distribution.manifest.v2+json","digest":%q,"size":1,"platform":{"architecture":"amd64","os":"linux"}}]}`, digest))
	if code, b := g.do("PUT", "/v2/docker-hosted/app/manifests/multi", "application/vnd.oci.image.index.v1+json", idx); code != 201 {
		t.Fatalf("index push: %d %s", code, b)
	}
	if c := pull("GET", "multi"); c != 200 {
		t.Fatalf("index pull: %d", c)
	}
	code, out = e.admin("GET", "/api/v1/repositories/docker-hosted/image-scans?image=app&ref=multi", "")
	if imgs := out["images"].([]any); code != 200 || len(imgs) != 1 || imgs[0].(map[string]any)["digest"] != digest {
		t.Fatalf("index report: %d %v", code, out)
	}

	// A new database rescans every image once; pending scans without a job
	// are queued again at startup.
	ctx := context.Background()
	queued := func() (n int) {
		e.pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE type = 'docker-scan' AND status = 'queued'`).Scan(&n)
		return n
	}
	for range 2 {
		if err := e.reg.RescanAll(ctx, &task.Job{}); err != nil {
			t.Fatal(err)
		}
	}
	if q := queued(); q != 2 {
		t.Fatalf("rescan-all jobs: %d", q)
	}
	runScans(t, e)
	e.pool.Exec(ctx, `UPDATE image_scan SET status = 'pending'`)
	if err := e.reg.ResumeScans(ctx); err != nil || queued() != 2 {
		t.Fatalf("resumed: %d %v", queued(), err)
	}
	runScans(t, e)

	// Rescan of an unknown digest.
	code, out = e.admin("POST", "/api/v1/repositories/docker-hosted/image-scans/sha256:"+strings.Repeat("0", 64), "")
	expect(t, code, 404, "rescan unknown", out)

	// Scanner settings: the binary's version, the databases, validation.
	code, out = e.admin("GET", "/api/v1/settings/scanner", "")
	expect(t, code, 200, "scanner settings", out)
	if out["trivy"].(map[string]any)["version"] != "0.0.0-fake" || out["db"] == nil || out["java_db"] == nil {
		t.Fatalf("scanner status: %v", out)
	}
	code, out = e.admin("PUT", "/api/v1/settings/scanner", `{"db_repository":"not a ref","java_db_repository":"mirror.example/a/b:1"}`)
	expect(t, code, 422, "invalid scanner settings", out)
	code, out = e.admin("PUT", "/api/v1/settings/scanner", `{"db_repository":"mirror.example/a/db:2","java_db_repository":"mirror.example/a/java:1"}`)
	expect(t, code, 200, "scanner settings update", out)
	if out["db_repository"] != "mirror.example/a/db:2" {
		t.Fatalf("saved: %v", out)
	}
}
