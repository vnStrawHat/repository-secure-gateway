package apt

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/clearsign"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
	"github.com/ulikunitz/xz"

	"rsg/internal/repository/format/formattest"
	"rsg/internal/repository/repo"
	"rsg/internal/security/audit"
)

func tarOf(files ...string) []byte {
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	for i := 0; i < len(files); i += 2 {
		tw.WriteHeader(&tar.Header{Name: files[i], Mode: 0o644, Size: int64(len(files[i+1])), Typeflag: tar.TypeReg})
		tw.Write([]byte(files[i+1]))
	}
	tw.Close()
	return b.Bytes()
}

func gzOf(b []byte) []byte {
	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	zw.Write(b)
	zw.Close()
	return out.Bytes()
}

func xzOf(b []byte) []byte {
	var out bytes.Buffer
	zw, _ := xz.NewWriter(&out)
	zw.Write(b)
	zw.Close()
	return out.Bytes()
}

func arOf(files ...[]byte) []byte {
	var b bytes.Buffer
	b.WriteString("!<arch>\n")
	for i := 0; i < len(files); i += 2 {
		fmt.Fprintf(&b, "%-16s%-12d%-6d%-6d%-8s%-10d`\n", files[i], 0, 0, 0, "100644", len(files[i+1]))
		b.Write(files[i+1])
		if len(files[i+1])%2 == 1 {
			b.WriteByte('\n')
		}
	}
	return b.Bytes()
}

// deb builds a package; useXZ compresses the control member with xz.
func deb(name, ver, arch string, useXZ bool, payload string) []byte {
	control := fmt.Sprintf("Package: %s\nVersion: %s\nArchitecture: %s\nMaintainer: t <t@example.com>\nDescription: demo\n second line\n .\n end\n", name, ver, arch)
	ctl, member := gzOf(tarOf("./control", control)), "control.tar.gz"
	if useXZ {
		ctl, member = xzOf(tarOf("./control", control)), "control.tar.xz"
	}
	return arOf([]byte("debian-binary"), []byte("2.0\n"), []byte(member), ctl, []byte("data.tar.gz"), gzOf(tarOf("./usr/share/"+name, payload)))
}

func pgpKey(t *testing.T) *openpgp.Entity {
	e, err := openpgp.NewEntity("k", "", "", &packet.Config{RSABits: 2048})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func armoredPub(e *openpgp.Entity) string {
	var b bytes.Buffer
	w, _ := armor.Encode(&b, openpgp.PublicKeyType, nil)
	e.Serialize(w)
	w.Close()
	return b.String()
}

func clearsigned(t *testing.T, text string, keys ...*openpgp.Entity) []byte {
	var pks []*packet.PrivateKey
	for _, k := range keys {
		pks = append(pks, k.PrivateKey)
	}
	var b bytes.Buffer
	w, err := clearsign.EncodeMulti(&b, pks, nil)
	if err != nil {
		t.Fatal(err)
	}
	w.Write([]byte(text))
	w.Close()
	return b.Bytes()
}

type fakeUpstream struct{ files map[string][]byte }

func (u *fakeUpstream) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if b, ok := u.files[r.URL.Path]; ok {
		w.Write(b)
		return
	}
	http.NotFound(w, r)
}

// newUpstream is a Debian-like archive whose InRelease carries two
// signatures, one by trusted; indexes are served by hash, and the plain
// Packages.gz path already holds a newer file the Release does not list.
func newUpstream(t *testing.T, trusted *openpgp.Entity) *fakeUpstream {
	u := &fakeUpstream{files: map[string][]byte{}}
	curl := deb("curl", "8.0-1", "amd64", false, "curl")
	u.files["/pool/main/c/curl/curl_8.0-1_amd64.deb"] = curl
	u.files["/pool/main/e/evil/evil_1.0-1_amd64.deb"] = deb("evil", "1.0-1", "amd64", false, "tampered")
	vendor := deb("vendor", "3.0-1", "amd64", false, "vendor") // some archives keep packages below dists/
	u.files["/dists/bookworm/pool/stable/amd64/vendor_3.0-1_amd64.deb"] = vendor
	pkgs := fmt.Sprintf("Package: curl\nVersion: 8.0-1\nArchitecture: amd64\nDescription: tool\n more\nFilename: pool/main/c/curl/curl_8.0-1_amd64.deb\nSize: %d\nSHA256: %s\n\n", len(curl), sha256hex(curl)) +
		fmt.Sprintf("Package: evil\nVersion: 1.0-1\nArchitecture: amd64\nDescription: x\nFilename: pool/main/e/evil/evil_1.0-1_amd64.deb\nSize: 1\nSHA256: %s\n\n", sha256hex(deb("evil", "1.0-1", "amd64", false, "original")))
	pkgs += fmt.Sprintf("Package: vendor\nVersion: 3.0-1\nArchitecture: amd64\nDescription: v\nFilename: dists/bookworm/pool/stable/amd64/vendor_3.0-1_amd64.deb\nSize: %d\nSHA256: %s\n\n", len(vendor), sha256hex(vendor))
	pz := gzOf([]byte(pkgs))
	u.files["/dists/bookworm/main/binary-amd64/by-hash/SHA256/"+sha256hex(pz)] = pz
	u.files["/dists/bookworm/main/binary-amd64/Packages.gz"] = gzOf([]byte("Package: newer\n"))
	rel := fmt.Sprintf("Origin: Up\nSuite: bookworm\nAcquire-By-Hash: yes\nArchitectures: amd64\nComponents: main\nSHA256:\n %s %d main/binary-amd64/Packages.gz\n %s %d main/binary-amd64/Packages\n",
		sha256hex(pz), len(pz), sha256hex([]byte(pkgs)), len(pkgs))
	u.files["/dists/bookworm/InRelease"] = clearsigned(t, rel, pgpKey(t), trusted)
	u.files["/dists/junk/InRelease"] = append(clearsigned(t, rel, trusted), []byte("\nOrigin: injected\n")...)
	u.files["/dists/unsigned/InRelease"] = []byte(rel)
	return u
}

func setup(t *testing.T) (*formattest.Env, *fakeUpstream) {
	trusted := pgpKey(t)
	up := newUpstream(t, trusted)
	sign := func(keys ...string) *repo.Signing { return &repo.Signing{Key: "test-key", UpstreamKeys: keys} }
	e := formattest.New(t, New(), "", up,
		&repo.Repository{Name: "apt-hosted", Format: "apt", Type: "hosted", Hosted: &repo.Hosted{WritePolicy: "allow_once"}, Signing: sign(),
			Apt: &repo.Apt{Distribution: "bookworm", Architectures: []string{"amd64", "arm64"}}},
		&repo.Repository{Name: "apt-proxy", Format: "apt", Type: "proxy", Proxy: &repo.Proxy{URL: formattest.Upstream}, Signing: sign(armoredPub(trusted))},
		&repo.Repository{Name: "apt-untrusted", Format: "apt", Type: "proxy", Proxy: &repo.Proxy{URL: formattest.Upstream}, Signing: sign(armoredPub(pgpKey(t)))},
		&repo.Repository{Name: "apt-all", Format: "apt", Type: "group", Members: []string{"apt-hosted", "apt-proxy"}, Signing: sign()},
	)
	return e, up
}

// release fetches InRelease, checks Release.gpg too, and returns the parsed Release.
func release(t *testing.T, e *formattest.Env, repoName, suite string) *Release {
	t.Helper()
	keys, err := repo.ParsePGPKeys(e.Want("GET", "/repo/"+repoName+"/test-key.asc", "", 200))
	if err != nil {
		t.Fatal(err)
	}
	base := "/repo/" + repoName + "/dists/" + suite + "/"
	text, err := VerifyInRelease([]byte(e.Want("GET", base+"InRelease", "", 200)), keys)
	if err != nil {
		t.Fatalf("%s InRelease: %v", repoName, err)
	}
	plain := e.Want("GET", base+"Release", "", 200)
	if _, err := openpgp.CheckArmoredDetachedSignature(keys, strings.NewReader(plain), strings.NewReader(e.Want("GET", base+"Release.gpg", "", 200)), nil); err != nil {
		t.Fatalf("%s Release.gpg: %v", repoName, err)
	}
	rel, err := ParseRelease(text)
	if err != nil {
		t.Fatal(err)
	}
	return rel
}

// packages fetches a Packages index, checks it against the Release, and maps Filename to entry.
func packages(t *testing.T, e *formattest.Env, repoName, suite, name string, rel *Release) map[string]Paragraph {
	t.Helper()
	b := []byte(e.Want("GET", "/repo/"+repoName+"/dists/"+suite+"/"+name, "", 200))
	if fh := rel.Files[name]; fh.SHA256 != sha256hex(b) || fh.Size != int64(len(b)) {
		t.Fatalf("%s %s does not match its Release entry", repoName, name)
	}
	b, err := decompress(name, b, maxIndex)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]Paragraph{}
	for _, p := range ParseParagraphs(b) {
		m[p.Get("Filename")] = p
	}
	return m
}

func TestHosted(t *testing.T) {
	e, _ := setup(t)
	hello := deb("hello", "1:2.0~rc1+b1-1", "amd64", false, "hello")
	if got := e.Want("PUT", "/repo/apt-hosted/hello.deb", string(hello), 201); !strings.Contains(got, "pool/main/h/hello/hello_2.0~rc1+b1-1_amd64.deb") {
		t.Fatalf("upload: %s", got)
	}
	e.Want("PUT", "/repo/apt-hosted/again.deb", string(hello), 409)
	if got := e.Want("PUT", "/repo/apt-hosted/r.deb", string(deb("hello", "1.0-1", "riscv64", false, "")), 400); !strings.Contains(got, "riscv64") {
		t.Fatalf("unlisted architecture: %s", got)
	}
	doc := deb("libdoc", "1.0-1", "all", true, "doc")
	e.Want("PUT", "/repo/apt-hosted/doc.deb", string(doc), 201)
	for _, bad := range [][]byte{[]byte("not ar"), deb("Bad_Name", "1", "amd64", false, ""), deb("x", "v1", "amd64", false, ""), arOf([]byte("debian-binary"), []byte("2.0\n"))} {
		e.Want("PUT", "/repo/apt-hosted/bad.deb", string(bad), 400)
	}
	if c, _, _ := e.Do("PUT", "/repo/apt-hosted/x.deb", string(hello), "Authorization", ""); c != 401 {
		t.Fatalf("anonymous upload: %d", c)
	}

	rel := release(t, e, "apt-hosted", "bookworm")
	if rel.Fields.Get("Architectures") != "amd64 arm64" || strings.Join(rel.Components, " ") != "main" {
		t.Fatalf("release: %s", rel.Text)
	}
	amd := packages(t, e, "apt-hosted", "bookworm", "main/binary-amd64/Packages.gz", rel)
	h := amd["pool/main/h/hello/hello_2.0~rc1+b1-1_amd64.deb"]
	if h == nil || h.Get("SHA256") != sha256hex(hello) || h.Get("Version") != "1:2.0~rc1+b1-1" || !strings.Contains(Paragraph(h).Get("Description"), "second line") {
		t.Fatalf("hello entry: %v", h)
	}
	arm := packages(t, e, "apt-hosted", "bookworm", "main/binary-arm64/Packages", rel)
	if len(arm) != 1 || arm["pool/main/libd/libdoc/libdoc_1.0-1_all.deb"] == nil { // all is in every architecture
		t.Fatalf("arm64: %v", arm)
	}
	if got := e.Want("GET", "/repo/apt-hosted/pool/main/h/hello/hello_2.0~rc1+b1-1_amd64.deb", "", 200); got != string(hello) {
		t.Fatal("download differs")
	}
	e.Want("GET", "/repo/apt-hosted/pool/main/h/hello/hello_2.0%7Erc1%2Bb1-1_amd64.deb", "", 200) // escaped by some clients
	e.Want("GET", "/repo/apt-hosted/dists/stable/InRelease", "", 404)

	e.Want("DELETE", "/repo/apt-hosted/pool/main/h/hello/hello_2.0~rc1+b1-1_amd64.deb", "", 204)
	rel = release(t, e, "apt-hosted", "bookworm")
	if _, ok := packages(t, e, "apt-hosted", "bookworm", "main/binary-amd64/Packages", rel)["pool/main/h/hello/hello_2.0~rc1+b1-1_amd64.deb"]; ok {
		t.Fatal("deleted package still listed")
	}
	if n := e.Count(`SELECT count(*) FROM audit_log WHERE action IN ('content.upload', 'content.delete') AND target_id LIKE 'apt-hosted/%'`); n != 3 {
		t.Fatalf("audit rows: %d", n)
	}
}

func TestProxyGroup(t *testing.T) {
	e, up := setup(t)
	rel := release(t, e, "apt-proxy", "bookworm") // two upstream signatures, one trusted; re-signed by the gateway
	if !rel.ByHash || rel.Fields.Get("Origin") != "Up" {
		t.Fatalf("proxy release: %s", rel.Text)
	}
	pk := packages(t, e, "apt-proxy", "bookworm", "main/binary-amd64/Packages.gz", rel) // by hash upstream, not the newer plain file
	if len(pk) != 3 {
		t.Fatalf("proxy packages: %v", pk)
	}
	e.Want("GET", "/repo/apt-proxy/dists/bookworm/pool/stable/amd64/vendor_3.0-1_amd64.deb", "", 200)
	e.Want("GET", "/repo/apt-proxy/dists/bookworm/main/binary-amd64/by-hash/SHA256/"+rel.Files["main/binary-amd64/Packages.gz"].SHA256, "", 200)
	e.Want("GET", "/repo/apt-proxy/dists/bookworm/main/binary-amd64/by-hash/SHA256/"+strings.Repeat("0", 64), "", 404)
	e.Want("GET", "/repo/apt-proxy/dists/bookworm/main/binary-amd64/Packages.xz", "", 404) // not in the Release
	e.Want("GET", "/repo/apt-proxy/dists/bookworm/main/binary-amd64/Packages", "", 404)    // listed, not on the upstream

	curl := "/pool/main/c/curl/curl_8.0-1_amd64.deb"
	if got := e.Want("GET", "/repo/apt-proxy"+curl, "", 200); got != string(up.files[curl]) {
		t.Fatal("proxied package differs")
	}
	e.Want("GET", "/repo/apt-proxy/pool/main/e/evil/evil_1.0-1_amd64.deb", "", 502) // hash differs from the index
	up.files["/pool/main/x/x.deb"] = []byte("unlisted")
	e.Want("GET", "/repo/apt-proxy/pool/main/x/x.deb", "", 404)

	for _, suite := range []string{"junk", "unsigned"} {
		e.Want("GET", "/repo/apt-proxy/dists/"+suite+"/InRelease", "", 502)
	}
	if got := e.Want("GET", "/repo/apt-untrusted/dists/bookworm/Release", "", 502); !strings.Contains(got, "no InRelease signature verifies") {
		t.Fatalf("untrusted: %s", got)
	}

	// After a restart the package map is rebuilt from what is stored.
	caches.mu.Lock()
	caches.indexes = map[string]map[string]*index{}
	caches.mu.Unlock()
	e.Want("GET", "/repo/apt-proxy"+curl, "", 200)

	e.Want("PUT", "/repo/apt-hosted/hello.deb", string(deb("hello", "1.0-1", "amd64", false, "hello")), 201)
	grel := release(t, e, "apt-all", "bookworm")
	all := packages(t, e, "apt-all", "bookworm", "main/binary-amd64/Packages.gz", grel)
	if len(all) != 4 || all["pool/main/h/hello/hello_1.0-1_amd64.deb"] == nil || all[curl[1:]] == nil {
		t.Fatalf("group packages: %v", all)
	}
	e.Want("GET", "/repo/apt-all"+curl, "", 200)
	e.Want("GET", "/repo/apt-all/pool/main/h/hello/hello_1.0-1_amd64.deb", "", 200)
	e.Want("GET", "/repo/apt-all/dists/nosuch/InRelease", "", 404)
	e.Want("PUT", "/repo/apt-all/x.deb", "x", 405)
	e.Want("GET", "/repo/apt-all/dists/bookworm/pool/stable/amd64/vendor_3.0-1_amd64.deb", "", 200)

	// Dropping the trusted upstream key takes effect at once.
	ctx := t.Context()
	rp, _ := e.Svc.Repos.Get(ctx, "apt-proxy")
	rp.Signing.UpstreamKeys = []string{armoredPub(pgpKey(t))}
	if err := e.Svc.Repos.Update(ctx, "apt-proxy", rp, audit.Entry{Actor: "t"}); err != nil {
		t.Fatal(err)
	}
	e.Want("GET", "/repo/apt-proxy/dists/bookworm/InRelease", "", 502)
	if c, _, _ := e.Do("GET", "/repo/apt-proxy"+curl, ""); c == 200 {
		t.Fatal("package served after its upstream key was removed")
	}
}

// TestPolicy: a blocked package stays listed and answers 403 (specs 044,
// 045), from a hosted and a proxy member; components are keyed by source
// package.
func TestPolicy(t *testing.T) {
	trusted := pgpKey(t)
	e := formattest.New(t, New(), "8.0-1", newUpstream(t, trusted),
		&repo.Repository{Name: "apt-hosted", Format: "apt", Type: "hosted", Hosted: &repo.Hosted{WritePolicy: "allow"}, Signing: &repo.Signing{Key: "test-key"},
			Apt: &repo.Apt{Distribution: "stable", Architectures: []string{"amd64"}}},
		&repo.Repository{Name: "apt-proxy", Format: "apt", Type: "proxy", Proxy: &repo.Proxy{URL: formattest.Upstream},
			Signing: &repo.Signing{Key: "test-key", UpstreamKeys: []string{armoredPub(trusted)}}},
		&repo.Repository{Name: "apt-all", Format: "apt", Type: "group", Members: []string{"apt-hosted", "apt-proxy"}, Signing: &repo.Signing{Key: "test-key"},
			Apt: &repo.Apt{Architectures: []string{"amd64"}}},
	)
	withSource := func(ver string) []byte {
		control := "Package: libhello1\nSource: hello (" + ver + ")\nVersion: " + ver + "\nArchitecture: amd64\nMaintainer: t <t@example.com>\nDescription: demo\n"
		return arOf([]byte("debian-binary"), []byte("2.0\n"), []byte("control.tar.gz"), gzOf(tarOf("./control", control)), []byte("data.tar.gz"), gzOf(tarOf("./x", "x")))
	}
	e.Want("PUT", "/repo/apt-hosted/a.deb", string(withSource("1.0-1")), 201)
	e.Want("PUT", "/repo/apt-hosted/b.deb", string(withSource("8.0-1")), 201)
	for _, name := range []string{"apt-hosted", "apt-all"} {
		rel := release(t, e, name, "stable")
		pk := packages(t, e, name, "stable", "main/binary-amd64/Packages", rel)
		if len(pk) != 2 || pk["pool/main/libh/libhello1/libhello1_8.0-1_amd64.deb"] == nil {
			t.Fatalf("%s packages: %v", name, pk)
		}
		e.Want("GET", "/repo/"+name+"/pool/main/libh/libhello1/libhello1_8.0-1_amd64.deb", "", 403)
		e.Want("GET", "/repo/"+name+"/pool/main/libh/libhello1/libhello1_1.0-1_amd64.deb", "", 200)
	}
	if n := e.Count(`SELECT count(*) FROM component WHERE namespace = 'hello' AND name = 'libhello1'`); n != 2 {
		t.Fatalf("components by source: %d", n)
	}

	// Proxy member: curl 8.0-1 is listed by the group and the proxy, and refused.
	rel := release(t, e, "apt-all", "bookworm")
	pk := packages(t, e, "apt-all", "bookworm", "main/binary-amd64/Packages", rel)
	if len(pk) != 3 || pk["pool/main/c/curl/curl_8.0-1_amd64.deb"] == nil {
		t.Fatalf("group packages from the proxy: %v", pk)
	}
	prel := release(t, e, "apt-proxy", "bookworm")
	if len(packages(t, e, "apt-proxy", "bookworm", "main/binary-amd64/Packages.gz", prel)) != 3 {
		t.Fatal("proxy index changed")
	}
	for _, name := range []string{"apt-proxy", "apt-all"} {
		e.Want("GET", "/repo/"+name+"/pool/main/c/curl/curl_8.0-1_amd64.deb", "", 403)
	}
}
