//go:build e2e

package e2e

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsg/internal/e2e/harness"
	"rsg/internal/repository/format/apk"
	"rsg/internal/repository/repo"
)

// apkPackage builds an unsigned .apk the real client installs when a
// trusted index lists it: a control member (.PKGINFO with the data hash,
// tar left open as abuild writes it) and a data member with one script.
func apkPackage(name, ver, arch, script string) []byte {
	member := func(close bool, files ...string) []byte {
		var b bytes.Buffer
		zw := gzip.NewWriter(&b)
		tw := tar.NewWriter(zw)
		if close { // the data part: apk needs the directories before their files
			for _, d := range []string{"usr/", "usr/bin/"} {
				tw.WriteHeader(&tar.Header{Name: d, Mode: 0o755, Typeflag: tar.TypeDir, Format: tar.FormatPAX})
			}
		}
		for i := 0; i < len(files); i += 2 {
			sum := sha1.Sum([]byte(files[i+1])) // the per-file checksum apk records
			tw.WriteHeader(&tar.Header{Name: files[i], Mode: 0o755, Size: int64(len(files[i+1])), Typeflag: tar.TypeReg, Format: tar.FormatPAX,
				PAXRecords: map[string]string{"APK-TOOLS.checksum.SHA1": hex.EncodeToString(sum[:])}})
			tw.Write([]byte(files[i+1]))
		}
		if close {
			tw.Close()
		} else {
			tw.Flush()
		}
		zw.Close()
		return b.Bytes()
	}
	data := member(true, "usr/bin/"+name, script)
	sum := sha256.Sum256(data)
	info := fmt.Sprintf("pkgname = %s\npkgver = %s\npkgdesc = e2e fixture\nurl = https://example.com/\narch = %s\nlicense = MIT\nsize = %d\ndatahash = %s\n",
		name, ver, arch, len(script), hex.EncodeToString(sum[:]))
	return append(member(false, ".PKGINFO", info), data...)
}

// TestApk installs packages with the real apk client in an Alpine container
// (spec 041): hosted and proxied packages through a group signed with the
// gateway's key, the only key the client trusts. Listeners stay on loopback,
// which containers cannot reach, so the test copies what the client fetches
// (the group's key, index and the packages it lists, at the same paths) from
// the gateway into a directory the container reads as its repository.
func TestApk(t *testing.T) {
	harness.Need(t, "wslc")
	reg := os.Getenv("RSG_REGISTRY")
	if reg == "" {
		t.Skip("RSG_REGISTRY not set: no Alpine image to run")
	}
	img := reg + "/library/alpine:3.20"
	if r := wslc(t, "", "image", "inspect", img); !r.OK() {
		t.Skipf("image %s not present", img)
	}
	e := newEnv(t)
	// Air-gapped intel: naming Alpine below must not queue a download over the imported advisory (spec 046).
	e.Must(t, 200, "PUT", "/api/v1/intel/sources/osv", map[string]any{"mode": "import", "schedule": "0 4 * * *", "base_url": "https://storage.googleapis.com/osv-vulnerabilities"})
	for _, k := range []string{"origin-key", "gw-key"} {
		e.Must(t, 201, "POST", "/api/v1/signing-keys", map[string]any{"name": k})
	}
	originPub := e.Must(t, 200, "GET", "/api/v1/signing-keys/origin-key", nil)["public_pem"]
	e.Repo(t, map[string]any{"name": "apk-origin", "format": "apk", "type": "hosted", "hosted": hosted("apk"), "signing": map[string]any{"key": "origin-key"}})
	up := harness.NewUpstream(t, e.URL)
	up.Prefix = "/repo/apk-origin"
	e.Repo(t, map[string]any{"name": "apk-proxy", "format": "apk", "type": "proxy", "signing": map[string]any{"key": "gw-key", "upstream_keys": []any{originPub}},
		"proxy": map[string]any{"url": up.URL + up.Prefix + "/", "username": "admin", "password": e.Password}})
	e.Repo(t, map[string]any{"name": "apk-hosted", "format": "apk", "type": "hosted", "hosted": hosted("apk"), "signing": map[string]any{"key": "gw-key"},
		"intel": map[string]any{"ecosystem": "Alpine", "release": "v3.20"}})
	e.rebuildChangesNothing(t, "apk-origin", "apk-hosted")
	// spec 044: an advisory of the release blocks e2e-hello 1.1-r0, fixed in 1.1-r1.
	e.ImportOSV(t, "Alpine", map[string]string{"ALPINE-CVE-2099-0001": `{"id":"ALPINE-CVE-2099-0001","modified":"2099-01-01T00:00:00Z",
		"severity":[{"type":"CVSS_V3","score":"CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H"}],
		"affected":[{"package":{"ecosystem":"Alpine:v3.20","name":"e2e-hello"},"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"1.1-r0"},{"fixed":"1.1-r1"}]}]}]}`})
	e.Must(t, 201, "POST", "/api/v1/policy/rules", map[string]any{"name": "no-high", "min_severity": "HIGH", "action": "block", "enabled": true})
	e.Repo(t, map[string]any{"name": "apk-group", "format": "apk", "type": "group", "members": []string{"apk-hosted", "apk-proxy"}, "signing": map[string]any{"key": "gw-key"}})

	for repo, p := range map[string][]byte{
		"apk-origin": apkPackage("e2e-tool", "2.0-r0", "x86_64", "#!/bin/sh\necho tool from upstream\n"),
		"apk-hosted": apkPackage("e2e-hello", "1.0-r0", "x86_64", "#!/bin/sh\necho hello from hosted\n"),
	} {
		if code := e.Put(t, "/repo/"+repo+"/p.apk", p); code != 201 {
			t.Fatalf("upload to %s: %d", repo, code)
		}
	}
	if code := e.Put(t, "/repo/apk-hosted/d.apk", apkPackage("e2e-doc", "1.0-r0", "noarch", "#!/bin/sh\necho doc\n")); code != 201 {
		t.Fatalf("noarch upload: %d", code)
	}
	if code := e.Put(t, "/repo/apk-hosted/v.apk", apkPackage("e2e-hello", "1.1-r0", "x86_64", "#!/bin/sh\necho vulnerable\n")); code != 201 {
		t.Fatalf("vulnerable upload: %d", code)
	}
	if code, b := e.Get(t, "/repo/apk-group/x86_64/e2e-hello-1.1-r0.apk"); code != 403 {
		t.Fatalf("blocked download: %d %s", code, b)
	}

	repoDir := filepath.Join(e.Dir, "apk-mirror")
	fetch := func(repo, p string) []byte {
		t.Helper()
		code, b := e.Get(t, "/repo/"+repo+"/"+p)
		if code != 200 {
			t.Fatalf("GET %s/%s: %d %s", repo, p, code, b)
		}
		f := filepath.Join(repoDir, repo, filepath.FromSlash(p))
		os.MkdirAll(filepath.Dir(f), 0o750)
		if err := os.WriteFile(f, b, 0o640); err != nil {
			t.Fatal(err)
		}
		return b
	}
	pub, err := repo.ParsePublicKey(string(fetch("apk-group", "gw-key.rsa.pub")))
	if err != nil {
		t.Fatal(err)
	}
	fetch("apk-origin", "origin-key.rsa.pub")
	_, text, err := apk.ReadArchive(fetch("apk-group", "x86_64/APKINDEX.tar.gz"), []*rsa.PublicKey{pub})
	if err != nil {
		t.Fatalf("group index: %v", err)
	}
	listed := false
	for _, rec := range apk.ParseText(text) {
		if rec.File() == "e2e-hello-1.1-r0.apk" { // listed, refused on download (spec 045): not copied
			listed = true
			continue
		}
		fetch("apk-group", "x86_64/"+rec.File())
	}
	if !listed {
		t.Fatal("the blocked build is not listed")
	}
	script := strings.Join([]string{
		"mkdir -p /k /wrong",
		"cp /mirror/apk-group/gw-key.rsa.pub /k/",
		"cp /mirror/apk-origin/origin-key.rsa.pub /wrong/",
		"apk='apk --repositories-file /dev/null -X /mirror/apk-group'",
		"if $apk --keys-dir /wrong add e2e-hello 2>&1; then echo WRONG-KEY-ACCEPTED; fi",
		"if $apk --keys-dir /k add e2e-hello 2>&1; then echo BLOCKED-INSTALLED; fi",
		"$apk --keys-dir /k add e2e-hello=1.0-r0 e2e-tool e2e-doc 2>&1 || exit 3",
		"e2e-hello && e2e-tool && e2e-doc",
	}, "\n")
	r := wslc(t, "", "run", "--rm", "-v", repoDir+":/mirror:ro", img, "sh", "-c", script)
	out := r.Output
	if !r.OK() || strings.Contains(out, "WRONG-KEY-ACCEPTED") || !strings.Contains(out, "UNTRUSTED") {
		t.Fatalf("container (exit %d):\n%s\ngateway log:\n%s", r.Code, out, tail(e.Log()))
	}
	if strings.Contains(out, "vulnerable") || strings.Contains(out, "BLOCKED-INSTALLED") {
		t.Errorf("the blocked build was installed:\n%s", out)
	}
	for _, want := range []string{"hello from hosted", "tool from upstream", "doc", "Installing e2e-hello (1.0-r0)"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if up.Hits("/x86_64/e2e-tool-2.0-r0.apk") == 0 {
		t.Error("the proxied package did not come through the upstream")
	}
}
