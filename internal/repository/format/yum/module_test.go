package yum

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"

	"rsg/internal/repository/format/formattest"
	"rsg/internal/repository/format/yum/rpmtest"
	"rsg/internal/repository/repo"
	"rsg/internal/security/audit"
	"rsg/internal/security/signing"
)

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

func pkg(name string, signer *openpgp.Entity) []byte {
	return rpmtest.Build(rpmtest.Spec{Name: name, Version: "1.0", Release: "1", Arch: "x86_64", Summary: name,
		File: "/usr/bin/" + name, Content: "#!/bin/sh\necho " + name + "\n", Requires: []string{"/bin/sh"}, Signer: signer})
}

type fakeUpstream struct {
	files map[string][]byte
	once  map[string][]byte // served once in place of files
}

func (u *fakeUpstream) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if b, ok := u.once[r.URL.Path]; ok {
		delete(u.once, r.URL.Path)
		w.Write(b)
		return
	}
	if b, ok := u.files[r.URL.Path]; ok {
		w.Write(b)
		return
	}
	http.NotFound(w, r)
}

// listed is a package as an upstream primary lists it.
type listed struct {
	loc    string
	body   []byte // what primary describes
	served []byte // what the upstream serves (nil: body)
	name   string // a different name in primary
}

// tree puts a repository under prefix: packages, primary, a bad "other"
// entry, and repomd.xml, signed by signer when not nil.
func (u *fakeUpstream) tree(t *testing.T, prefix string, signer *openpgp.Entity, pkgs ...listed) {
	var entries []string
	for _, p := range pkgs {
		served := p.served
		if served == nil {
			served = p.body
		}
		u.files[prefix+"/"+p.loc] = served
		r, err := ReadRPM(p.body)
		if err != nil {
			t.Fatal(err)
		}
		m, err := Metadata(r)
		if err != nil {
			t.Fatal(err)
		}
		if p.name != "" {
			m.Name = p.name
		}
		prim, _, _ := m.Entries(sha256hex(p.body), p.loc, 0, int64(len(p.body)))
		entries = append(entries, prim)
	}
	open := Wrap("primary", entries)
	body := gz(open)
	loc := "repodata/" + sha256hex(body) + "-primary.xml.gz"
	u.files[prefix+"/"+loc] = body
	other := MetaFile{Type: "other", Location: "repodata/other.xml.gz", Body: []byte("listed"), Open: []byte("x")}
	u.files[prefix+"/"+other.Location] = []byte("served differs")
	repomd := RenderRepomd([]MetaFile{{Type: "primary", Location: loc, Body: body, Open: open}, other}, time.Unix(1700000000, 0))
	u.files[prefix+"/repodata/repomd.xml"] = repomd
	if signer != nil {
		asc, err := Sign(repomd, &signing.Private{PGP: signer})
		if err != nil {
			t.Fatal(err)
		}
		u.files[prefix+"/repodata/repomd.xml.asc"] = asc
	}
}

func setup(t *testing.T) (*formattest.Env, *fakeUpstream, *openpgp.Entity) {
	trusted := pgpKey(t)
	u := &fakeUpstream{files: map[string][]byte{}, once: map[string][]byte{}}
	curl := pkg("curl", nil)
	u.tree(t, "/signed", trusted,
		listed{loc: "Packages/c/curl-1.0-1.x86_64.rpm", body: curl},
		listed{loc: "Packages/e/evil-1.0-1.x86_64.rpm", body: pkg("evil", nil), served: pkg("evil", pgpKey(t))})
	patch := pkg("patch", trusted)
	patch = append(patch[:len(patch)-8:len(patch)-8], 1, 2, 3, 4, 5, 6, 7, 8) // the payload changed after signing
	tool := pkg("tool", trusted)
	u.tree(t, "/plain", nil,
		listed{loc: "Packages/t/tool-1.0-1.x86_64.rpm", body: tool},
		listed{loc: "Packages/a/alias-1.0-1.x86_64.rpm", body: tool, name: "alias"}, // the same signed bytes under another name
		listed{loc: "Packages/n/nosig-1.0-1.x86_64.rpm", body: pkg("nosig", nil)},
		listed{loc: "Packages/p/patch-1.0-1.x86_64.rpm", body: patch},
		listed{loc: "Packages/f/fake-1.0-1.x86_64.rpm", body: pkg("real", trusted), name: "fake"})
	sign := func(check string, keys ...string) *repo.Signing {
		return &repo.Signing{Key: "test-key", UpstreamKeys: keys, UpstreamCheck: check}
	}
	proxy := func(name, path string, s *repo.Signing) *repo.Repository {
		return &repo.Repository{Name: name, Format: "yum", Type: "proxy", Proxy: &repo.Proxy{URL: formattest.Upstream + path}, Signing: s}
	}
	e := formattest.New(t, New(), "", u,
		&repo.Repository{Name: "yum-hosted", Format: "yum", Type: "hosted", Hosted: &repo.Hosted{WritePolicy: "allow_once"}, Signing: sign("")},
		proxy("yum-proxy", "/signed", sign("", armoredPub(trusted))),
		proxy("yum-untrusted", "/signed", sign("", armoredPub(pgpKey(t)))),
		proxy("yum-unsigned", "/plain", sign("", armoredPub(trusted))),
		proxy("yum-pkgs", "/plain/", sign("packages", armoredPub(trusted))),
		&repo.Repository{Name: "yum-all", Format: "yum", Type: "group", Members: []string{"yum-hosted", "yum-proxy", "yum-pkgs"}, Signing: sign("")},
	)
	return e, u, trusted
}

// repomd fetches repomd.xml, checks its signature with the repository's key, and lists its files.
func repomd(t *testing.T, e *formattest.Env, repoName string) ([]Data, string) {
	t.Helper()
	keys, err := repo.ParsePGPKeys(e.Want("GET", "/repo/"+repoName+"/test-key.asc", "", 200))
	if err != nil {
		t.Fatal(err)
	}
	text := e.Want("GET", "/repo/"+repoName+"/repodata/repomd.xml", "", 200)
	if err := VerifyRepomd([]byte(text), []byte(e.Want("GET", "/repo/"+repoName+"/repodata/repomd.xml.asc", "", 200)), keys); err != nil {
		t.Fatalf("%s: %v", repoName, err)
	}
	data, err := ParseRepomd([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return data, text
}

// metadata fetches a listed file, checks its checksum and returns it uncompressed.
func metadata(t *testing.T, e *formattest.Env, repoName string, data []Data, typ string) string {
	t.Helper()
	for _, d := range data {
		if d.Type != typ {
			continue
		}
		b := []byte(e.Want("GET", "/repo/"+repoName+"/"+d.Location, "", 200))
		if sha256hex(b) != d.SHA256 {
			t.Fatalf("%s %s does not match repomd.xml", repoName, typ)
		}
		zr, err := gzip.NewReader(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		open, _ := io.ReadAll(zr)
		return string(open)
	}
	t.Fatalf("%s lists no %s", repoName, typ)
	return ""
}

func locations(t *testing.T, primary string) map[string]pkgRef {
	t.Helper()
	m := map[string]pkgRef{}
	if err := scanPrimary(strings.NewReader(primary), nil, func(loc string, ref pkgRef, _ []byte) { m[loc] = ref }); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestHosted(t *testing.T) {
	e, _, _ := setup(t)
	hello := rpmtest.Build(rpmtest.Spec{Name: "hello", Version: "2.0~rc1", Release: "1.el9", Arch: "x86_64", Epoch: 3, Summary: "a & b",
		File: "/usr/bin/hello", Content: "hi", Requires: []string{"/bin/sh"}})
	loc := "Packages/h/hello-2.0~rc1-1.el9.x86_64.rpm"
	if got := e.Want("PUT", "/repo/yum-hosted/hello.rpm", string(hello), 201); !strings.Contains(got, loc) || !strings.Contains(got, "3:2.0~rc1-1.el9") {
		t.Fatalf("upload: %s", got)
	}
	e.Want("PUT", "/repo/yum-hosted/again.rpm", string(hello), 409)
	for _, bad := range []string{"not an rpm", string(pkg("Bad/Name", nil)), string(pkg(".hidden", nil)), string(hello[:200])} {
		e.Want("PUT", "/repo/yum-hosted/bad.rpm", bad, 400)
	}
	if c, _, _ := e.Do("PUT", "/repo/yum-hosted/x.rpm", string(hello), "Authorization", ""); c != 401 {
		t.Fatalf("anonymous upload: %d", c)
	}
	odd := rpmtest.Build(rpmtest.Spec{Name: "tool", Version: "1.0", Release: "1", Arch: "x86_64", Summary: "bell\a, latin-1 \xe9, <tag>",
		File: "/usr/bin/tool", Content: "x"})
	e.Want("PUT", "/repo/yum-hosted/tool.rpm", string(odd), 201) // text that is not valid XML as it stands

	data, _ := repomd(t, e, "yum-hosted")
	if len(data) != 3 {
		t.Fatalf("hosted repomd: %v", data)
	}
	prim := metadata(t, e, "yum-hosted", data, "primary")
	ref := locations(t, prim)[loc]
	if ref.sum != sha256hex(hello) || ref.epoch != "3" || ref.ver != "2.0~rc1" || len(locations(t, prim)) != 2 {
		t.Fatalf("primary: %s", prim)
	}
	for _, want := range []string{"<summary>bell, latin-1 \ufffd, &lt;tag&gt;</summary>", `<rpm:entry name="/bin/sh"/>`, `<file>/usr/bin/hello</file>`, `<summary>a &amp; b</summary>`, `packages="2"`} {
		if !strings.Contains(prim, want) {
			t.Fatalf("primary lacks %s: %s", want, prim)
		}
	}
	if strings.Contains(prim, "rpmlib(") {
		t.Fatal("rpmlib dependencies listed")
	}
	if fl := metadata(t, e, "yum-hosted", data, "filelists"); !strings.Contains(fl, `<file>/usr/bin/hello</file>`) {
		t.Fatalf("filelists: %s", fl)
	}
	if got := e.Want("GET", "/repo/yum-hosted/"+loc, "", 200); got != string(hello) {
		t.Fatal("download differs")
	}
	e.Want("GET", "/repo/yum-hosted/Packages/h/hello-2.0%7Erc1-1.el9.x86_64.rpm", "", 200)
	e.Want("GET", "/repo/yum-hosted/repodata/nosuch.xml.gz", "", 404)

	e.Want("DELETE", "/repo/yum-hosted/"+loc, "", 204)
	data, _ = repomd(t, e, "yum-hosted")
	if _, ok := locations(t, metadata(t, e, "yum-hosted", data, "primary"))[loc]; ok {
		t.Fatal("deleted package still listed")
	}
	if n := e.Count(`SELECT count(*) FROM audit_log WHERE action IN ('content.upload', 'content.delete') AND target_id LIKE 'yum-hosted/%'`); n != 3 {
		t.Fatalf("audit rows: %d", n)
	}
}

func TestProxyGroup(t *testing.T) {
	e, u, _ := setup(t)
	// A signature from another upstream update is dropped and fetched again.
	stale, _ := Sign([]byte("an older repomd.xml"), &signing.Private{PGP: pgpKey(t)})
	u.once["/signed/repodata/repomd.xml.asc"] = stale
	data, text := repomd(t, e, "yum-proxy") // the upstream's repomd.xml unchanged, signed by the gateway
	if text != string(u.files["/signed/repodata/repomd.xml"]) {
		t.Fatal("proxy repomd.xml differs from the upstream's")
	}
	if len(locations(t, metadata(t, e, "yum-proxy", data, "primary"))) != 2 {
		t.Fatal("proxy primary")
	}
	e.Want("GET", "/repo/yum-proxy/repodata/other.xml.gz", "", 502) // checksum differs from repomd.xml
	e.Want("GET", "/repo/yum-proxy/repodata/unlisted.xml.gz", "", 404)
	curl := "/Packages/c/curl-1.0-1.x86_64.rpm"
	if got := e.Want("GET", "/repo/yum-proxy"+curl, "", 200); got != string(u.files["/signed"+curl]) {
		t.Fatal("proxied package differs")
	}
	e.Want("GET", "/repo/yum-proxy/Packages/e/evil-1.0-1.x86_64.rpm", "", 502) // checksum differs from primary
	u.files["/signed/Packages/x/x.rpm"] = []byte("unlisted")
	e.Want("GET", "/repo/yum-proxy/Packages/x/x.rpm", "", 404)
	e.Want("GET", "/repo/yum-untrusted/repodata/repomd.xml", "", 502)
	if got := e.Want("GET", "/repo/yum-unsigned/repodata/repomd.xml", "", 502); !strings.Contains(got, "packages") {
		t.Fatalf("unsigned upstream: %s", got)
	}

	// packages mode: an unsigned repomd.xml, each package's signature checked.
	repomd(t, e, "yum-pkgs")
	e.Want("GET", "/repo/yum-pkgs/Packages/t/tool-1.0-1.x86_64.rpm", "", 200)
	for name, why := range map[string]string{"nosig": "no header signature", "patch": "payload", "fake": "not what primary lists", "alias": "not what primary lists"} {
		if got := e.Want("GET", "/repo/yum-pkgs/Packages/"+name[:1]+"/"+name+"-1.0-1.x86_64.rpm", "", 502); !strings.Contains(got, why) {
			t.Fatalf("%s: %s", name, got)
		}
	}

	// After a restart the package map is rebuilt from what is stored.
	caches.mu.Lock()
	caches.primary, caches.repomd = map[string]*primaryIndex{}, map[string]keyed[*proxyState]{}
	caches.mu.Unlock()
	e.Want("GET", "/repo/yum-proxy"+curl, "", 200)

	hello := pkg("hello", nil)
	e.Want("PUT", "/repo/yum-hosted/hello.rpm", string(hello), 201)
	gdata, _ := repomd(t, e, "yum-all")
	if len(gdata) != 1 || gdata[0].Type != "primary" {
		t.Fatalf("group repomd: %v", gdata)
	}
	all := locations(t, metadata(t, e, "yum-all", gdata, "primary"))
	if len(all) != 8 || all["Packages/h/hello-1.0-1.x86_64.rpm"].sum != sha256hex(hello) || all[curl[1:]].sum == "" {
		t.Fatalf("group primary: %v", all)
	}
	e.Want("GET", "/repo/yum-all"+curl, "", 200)
	e.Want("GET", "/repo/yum-all/Packages/h/hello-1.0-1.x86_64.rpm", "", 200)
	e.Want("GET", "/repo/yum-all/Packages/t/tool-1.0-1.x86_64.rpm", "", 200)
	e.Want("PUT", "/repo/yum-all/x.rpm", "x", 405)

	// Dropping the trusted upstream key takes effect at once.
	ctx := t.Context()
	rp, _ := e.Svc.Repos.Get(ctx, "yum-proxy")
	rp.Signing.UpstreamKeys = []string{armoredPub(pgpKey(t))}
	if err := e.Svc.Repos.Update(ctx, "yum-proxy", rp, audit.Entry{Actor: "t"}); err != nil {
		t.Fatal(err)
	}
	e.Want("GET", "/repo/yum-proxy/repodata/repomd.xml", "", 502)
	if c, _, _ := e.Do("GET", "/repo/yum-proxy"+curl, ""); c == 200 {
		t.Fatal("package served after its upstream key was removed")
	}
}

// TestPolicy: a blocked package stays listed and answers 403 (specs 044,
// 045), from a hosted and a proxy member.
func TestPolicy(t *testing.T) {
	trusted := pgpKey(t)
	u := &fakeUpstream{files: map[string][]byte{}, once: map[string][]byte{}}
	build := func(name, rel string) []byte {
		return rpmtest.Build(rpmtest.Spec{Name: name, Version: "1.0", Release: rel, Arch: "x86_64", Summary: name, File: "/usr/bin/" + name, Content: "x"})
	}
	u.tree(t, "/signed", trusted,
		listed{loc: "Packages/c/curl-1.0-1.x86_64.rpm", body: build("curl", "1")},
		listed{loc: "Packages/c/curl-1.0-2.x86_64.rpm", body: build("curl", "2")})
	e := formattest.New(t, New(), "1.0-2", u,
		&repo.Repository{Name: "yum-hosted", Format: "yum", Type: "hosted", Hosted: &repo.Hosted{WritePolicy: "allow"}, Signing: &repo.Signing{Key: "test-key"}},
		&repo.Repository{Name: "yum-proxy", Format: "yum", Type: "proxy", Proxy: &repo.Proxy{URL: formattest.Upstream + "/signed"},
			Signing: &repo.Signing{Key: "test-key", UpstreamKeys: []string{armoredPub(trusted)}}},
		&repo.Repository{Name: "yum-all", Format: "yum", Type: "group", Members: []string{"yum-hosted", "yum-proxy"}, Signing: &repo.Signing{Key: "test-key"}},
	)
	e.Want("PUT", "/repo/yum-hosted/a.rpm", string(build("hello", "1")), 201)
	e.Want("PUT", "/repo/yum-hosted/b.rpm", string(build("hello", "2")), 201)
	data, _ := repomd(t, e, "yum-hosted")
	if locs := locations(t, metadata(t, e, "yum-hosted", data, "primary")); len(locs) != 2 {
		t.Fatalf("hosted primary: %v", locs)
	}
	data, _ = repomd(t, e, "yum-all")
	locs := locations(t, metadata(t, e, "yum-all", data, "primary"))
	if len(locs) != 4 || locs["Packages/h/hello-1.0-2.x86_64.rpm"].sum == "" || locs["Packages/c/curl-1.0-2.x86_64.rpm"].sum == "" {
		t.Fatalf("group primary: %v", locs)
	}
	for _, p := range []string{"yum-hosted/Packages/h/hello-1.0-2.x86_64.rpm", "yum-all/Packages/h/hello-1.0-2.x86_64.rpm", "yum-all/Packages/c/curl-1.0-2.x86_64.rpm", "yum-proxy/Packages/c/curl-1.0-2.x86_64.rpm"} {
		e.Want("GET", "/repo/"+p, "", 403)
	}
	e.Want("GET", "/repo/yum-all/Packages/c/curl-1.0-1.x86_64.rpm", "", 200)
	pdata, _ := repomd(t, e, "yum-proxy")
	if len(locations(t, metadata(t, e, "yum-proxy", pdata, "primary"))) != 2 {
		t.Fatal("proxy primary changed")
	}
}
