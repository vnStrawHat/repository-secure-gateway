//go:build e2e

package e2e

import (
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"

	"rsg/internal/e2e/harness"
	"rsg/internal/repository/format/yum"
	"rsg/internal/repository/format/yum/rpmtest"
	"rsg/internal/repository/repo"
)

// TestYum installs packages with the real dnf in an EL 9 container (spec
// 043): hosted and proxied packages through a group whose repomd.xml the
// gateway signs; the proxy verifies an origin signed with another key. The
// packages carry a publisher's signature, so gpgcheck=1 works too. As in
// TestApt, the container reads a copy of what dnf would fetch.
func TestYum(t *testing.T) {
	harness.Need(t, "wslc")
	reg := os.Getenv("RSG_REGISTRY")
	if reg == "" {
		t.Skip("RSG_REGISTRY not set: no EL image to run")
	}
	img := reg + "/library/almalinux:9"
	if r := wslc(t, "", "image", "inspect", img); !r.OK() {
		t.Skipf("image %s not present", img)
	}
	e := newEnv(t)
	for _, k := range []string{"origin-rpm", "gw-rpm"} {
		e.Must(t, 201, "POST", "/api/v1/signing-keys", map[string]any{"name": k, "kind": "openpgp"})
	}
	originPub := e.Must(t, 200, "GET", "/api/v1/signing-keys/origin-rpm", nil)["public_pem"]
	e.Repo(t, map[string]any{"name": "yum-origin", "format": "yum", "type": "hosted", "hosted": hosted("yum"), "signing": map[string]any{"key": "origin-rpm"}})
	up := harness.NewUpstream(t, e.URL)
	up.Prefix = "/repo/yum-origin"
	e.Repo(t, map[string]any{"name": "yum-proxy", "format": "yum", "type": "proxy", "signing": map[string]any{"key": "gw-rpm", "upstream_keys": []any{originPub}},
		"proxy": map[string]any{"url": up.URL + up.Prefix + "/", "username": "admin", "password": e.Password}})
	e.Repo(t, map[string]any{"name": "yum-hosted", "format": "yum", "type": "hosted", "hosted": hosted("yum"), "signing": map[string]any{"key": "gw-rpm"}})
	e.rebuildChangesNothing(t, "yum-origin", "yum-hosted")
	e.Repo(t, map[string]any{"name": "yum-group", "format": "yum", "type": "group", "members": []string{"yum-hosted", "yum-proxy"}, "signing": map[string]any{"key": "gw-rpm"}})

	// Backdated: the container's clock can run behind the host's, and its
	// GnuPG skips a key created "in the future".
	publisher, err := openpgp.NewEntity("e2e publisher", "", "", &packet.Config{RSABits: 2048, Time: func() time.Time { return time.Now().Add(-time.Hour) }})
	if err != nil {
		t.Fatal(err)
	}
	build := func(name, ver, arch string, epoch int) []byte {
		return rpmtest.Build(rpmtest.Spec{Name: name, Version: ver, Release: "1.el9", Arch: arch, Epoch: epoch, Summary: name,
			File: "/usr/bin/" + name, Content: "#!/bin/sh\necho " + name + " works\n", Requires: []string{"/bin/sh"}, Signer: publisher})
	}
	for _, u := range []struct {
		repo string
		rpm  []byte
	}{
		{"yum-origin", build("e2e-tool", "2.0", "x86_64", 0)},
		{"yum-hosted", build("e2e-hello", "1.0~rc1", "x86_64", 1)},
		{"yum-hosted", build("e2e-doc", "1.0", "noarch", 0)},
	} {
		if code := e.Put(t, "/repo/"+u.repo+"/p.rpm", u.rpm); code != 201 {
			t.Fatalf("upload to %s: %d", u.repo, code)
		}
	}

	mirror := filepath.Join(e.Dir, "yum-mirror")
	write := func(p string, b []byte) {
		f := filepath.Join(mirror, filepath.FromSlash(p))
		os.MkdirAll(filepath.Dir(f), 0o750)
		if err := os.WriteFile(f, b, 0o640); err != nil {
			t.Fatal(err)
		}
	}
	fetch := func(repoName, p string) []byte {
		t.Helper()
		code, b := e.Get(t, "/repo/"+repoName+"/"+p)
		if code != 200 {
			t.Fatalf("GET %s/%s: %d %s", repoName, p, code, b)
		}
		write(repoName+"/"+p, b)
		return b
	}
	var pub bytes.Buffer
	w, _ := armor.Encode(&pub, openpgp.PublicKeyType, nil)
	publisher.Serialize(w)
	w.Close()
	write("publisher.asc", pub.Bytes())
	keys, err := repo.ParsePGPKeys(string(fetch("yum-group", "gw-rpm.asc")))
	if err != nil {
		t.Fatal(err)
	}
	fetch("yum-origin", "origin-rpm.asc")
	repomd := fetch("yum-group", "repodata/repomd.xml")
	if err := yum.VerifyRepomd(repomd, fetch("yum-group", "repodata/repomd.xml.asc"), keys); err != nil {
		t.Fatalf("group repomd.xml: %v", err)
	}
	data, err := yum.ParseRepomd(repomd)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range data {
		b := fetch("yum-group", d.Location)
		if d.Type == "primary" {
			zr, err := gzip.NewReader(bytes.NewReader(b))
			if err != nil {
				t.Fatal(err)
			}
			open, _ := io.ReadAll(zr)
			for _, m := range regexp.MustCompile(`<location href="([^"]+)"`).FindAllSubmatch(open, -1) {
				fetch("yum-group", string(m[1]))
			}
		}
	}
	if up.Hits("/Packages/e/e2e-tool-2.0-1.el9.x86_64.rpm") == 0 {
		t.Error("the proxied package did not come through the upstream")
	}

	repoFile := func(gpgkey string) string {
		return "[e2e]\nname=e2e\nbaseurl=file:///mirror/yum-group\nrepo_gpgcheck=1\ngpgcheck=1\nenabled=1\ngpgkey=" + gpgkey + "\n"
	}
	script := strings.Join([]string{
		"mkdir -p /good /wrong",
		"cat > /good/e2e.repo <<'EOF'\n" + repoFile("file:///mirror/yum-group/gw-rpm.asc file:///mirror/publisher.asc") + "EOF",
		"cat > /wrong/e2e.repo <<'EOF'\n" + repoFile("file:///mirror/yum-origin/origin-rpm.asc file:///mirror/publisher.asc") + "EOF",
		"dnf='dnf -y -q --setopt=install_weak_deps=0'",
		"if $dnf --setopt=reposdir=/wrong install e2e-hello 2>&1; then echo WRONG-KEY-ACCEPTED; fi",
		"rpm -e gpg-pubkey >/dev/null 2>&1; dnf clean all >/dev/null 2>&1",
		"$dnf --setopt=reposdir=/good install e2e-hello e2e-tool e2e-doc 2>&1 || exit 4",
		"e2e-hello && e2e-tool && e2e-doc && rpm -q e2e-hello",
	}, "\n")
	r := wslc(t, "", "run", "--rm", "-v", mirror+":/mirror:ro", img, "sh", "-c", script)
	out := r.Output
	if !r.OK() || strings.Contains(out, "WRONG-KEY-ACCEPTED") || !strings.Contains(out, "repomd.xml GPG signature verification error") {
		t.Fatalf("container (exit %d):\n%s", r.Code, out)
	}
	for _, want := range []string{"e2e-hello works", "e2e-tool works", "e2e-doc works", "e2e-hello-1.0~rc1-1.el9.x86_64"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}
