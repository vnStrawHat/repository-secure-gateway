//go:build e2e

package e2e

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsg/internal/e2e/harness"
	"rsg/internal/repository/format/apt"
	"rsg/internal/repository/repo"
)

// debPackage builds a .deb with one script in /usr/bin.
func debPackage(name, ver, arch, script string) []byte {
	tgz := func(files ...string) []byte {
		var b bytes.Buffer
		zw := gzip.NewWriter(&b)
		tw := tar.NewWriter(zw)
		for i := 0; i < len(files); i += 2 {
			h := &tar.Header{Name: files[i], Mode: 0o755, Typeflag: tar.TypeDir}
			if files[i+1] != "/" {
				h.Typeflag, h.Size = tar.TypeReg, int64(len(files[i+1]))
			}
			tw.WriteHeader(h)
			if files[i+1] != "/" {
				tw.Write([]byte(files[i+1]))
			}
		}
		tw.Close()
		zw.Close()
		return b.Bytes()
	}
	control := fmt.Sprintf("Package: %s\nVersion: %s\nArchitecture: %s\nMaintainer: e2e <e2e@example.com>\nDescription: e2e fixture\n installed by the real apt\n", name, ver, arch)
	var b bytes.Buffer
	b.WriteString("!<arch>\n")
	for _, m := range []struct {
		name string
		body []byte
	}{
		{"debian-binary", []byte("2.0\n")},
		{"control.tar.gz", tgz("./control", control)},
		{"data.tar.gz", tgz("./usr/", "/", "./usr/bin/", "/", "./usr/bin/"+name, script)},
	} {
		fmt.Fprintf(&b, "%-16s%-12d%-6d%-6d%-8s%-10d`\n", m.name, 0, 0, 0, "100644", len(m.body))
		b.Write(m.body)
		if len(m.body)%2 == 1 {
			b.WriteByte('\n')
		}
	}
	return b.Bytes()
}

// TestApt installs packages with the real apt in a Debian 12 container
// (spec 042): hosted and proxied packages through a group signed with the
// gateway's OpenPGP key; the proxy verifies an origin signed with another
// key. As in TestApk, the container reads a copy of what apt would fetch,
// at the same paths, because listeners stay on loopback.
func TestApt(t *testing.T) {
	harness.Need(t, "wslc")
	reg := os.Getenv("RSG_REGISTRY")
	if reg == "" {
		t.Skip("RSG_REGISTRY not set: no Debian image to run")
	}
	img := reg + "/library/debian:12"
	if r := wslc(t, "", "image", "inspect", img); !r.OK() {
		t.Skipf("image %s not present", img)
	}
	e := newEnv(t)
	for _, k := range []string{"origin-pgp", "gw-pgp"} {
		e.Must(t, 201, "POST", "/api/v1/signing-keys", map[string]any{"name": k, "kind": "openpgp"})
	}
	originPub := e.Must(t, 200, "GET", "/api/v1/signing-keys/origin-pgp", nil)["public_pem"]
	suite := map[string]any{"distribution": "bookworm", "architectures": []string{"amd64"}}
	e.Repo(t, map[string]any{"name": "apt-origin", "format": "apt", "type": "hosted", "hosted": hosted("apt"), "apt": suite, "signing": map[string]any{"key": "origin-pgp"}})
	up := harness.NewUpstream(t, e.URL)
	up.Prefix = "/repo/apt-origin"
	e.Repo(t, map[string]any{"name": "apt-proxy", "format": "apt", "type": "proxy", "signing": map[string]any{"key": "gw-pgp", "upstream_keys": []any{originPub}},
		"proxy": map[string]any{"url": up.URL + up.Prefix + "/", "username": "admin", "password": e.Password}})
	e.Repo(t, map[string]any{"name": "apt-hosted", "format": "apt", "type": "hosted", "hosted": hosted("apt"), "apt": suite, "signing": map[string]any{"key": "gw-pgp"}})
	e.rebuildChangesNothing(t, "apt-origin", "apt-hosted")
	e.Repo(t, map[string]any{"name": "apt-group", "format": "apt", "type": "group", "members": []string{"apt-hosted", "apt-proxy"},
		"apt": map[string]any{"architectures": []string{"amd64"}}, "signing": map[string]any{"key": "gw-pgp"}})

	for _, u := range []struct {
		repo string
		deb  []byte
	}{
		{"apt-origin", debPackage("e2e-tool", "2.0-1", "amd64", "#!/bin/sh\necho tool from upstream\n")},
		{"apt-hosted", debPackage("e2e-hello", "1:1.0~rc1+b1-1", "amd64", "#!/bin/sh\necho hello from hosted\n")},
		{"apt-hosted", debPackage("e2e-doc", "1.0-1", "all", "#!/bin/sh\necho doc\n")},
	} {
		if code := e.Put(t, "/repo/"+u.repo+"/p.deb", u.deb); code != 201 {
			t.Fatalf("upload to %s: %d", u.repo, code)
		}
	}

	mirror := filepath.Join(e.Dir, "apt-mirror")
	fetch := func(repoName, p string) []byte {
		t.Helper()
		code, b := e.Get(t, "/repo/"+repoName+"/"+p)
		if code != 200 {
			t.Fatalf("GET %s/%s: %d %s", repoName, p, code, b)
		}
		f := filepath.Join(mirror, repoName, filepath.FromSlash(p))
		os.MkdirAll(filepath.Dir(f), 0o750)
		if err := os.WriteFile(f, b, 0o640); err != nil {
			t.Fatal(err)
		}
		return b
	}
	keys, err := repo.ParsePGPKeys(string(fetch("apt-group", "gw-pgp.asc")))
	if err != nil {
		t.Fatal(err)
	}
	fetch("apt-origin", "origin-pgp.asc")
	text, err := apt.VerifyInRelease(fetch("apt-group", "dists/bookworm/InRelease"), keys)
	if err != nil {
		t.Fatalf("group InRelease: %v", err)
	}
	rel, err := apt.ParseRelease(text)
	if err != nil {
		t.Fatal(err)
	}
	for name := range rel.Files {
		b := fetch("apt-group", "dists/bookworm/"+name)
		if strings.HasSuffix(name, "/Packages") {
			for _, p := range apt.ParseParagraphs(b) {
				fetch("apt-group", p.Get("Filename"))
			}
		}
	}
	if up.Hits("/pool/main/e/e2e-tool/e2e-tool_2.0-1_amd64.deb") == 0 {
		t.Error("the proxied package did not come through the upstream")
	}

	script := strings.Join([]string{
		"echo 'deb [signed-by=/mirror/apt-group/gw-pgp.asc] file:/mirror/apt-group bookworm main' > /good.list",
		"echo 'deb [signed-by=/mirror/apt-origin/origin-pgp.asc] file:/mirror/apt-group bookworm main' > /wrong.list",
		"apt='apt-get -q -o Dir::Etc::SourceParts=/dev/null'",
		"$apt -o Dir::Etc::SourceList=/wrong.list update 2>&1",
		"if $apt -o Dir::Etc::SourceList=/wrong.list install -y e2e-hello 2>&1; then echo WRONG-KEY-ACCEPTED; fi",
		"$apt -o Dir::Etc::SourceList=/good.list update 2>&1 || exit 3",
		"$apt -o Dir::Etc::SourceList=/good.list install -y e2e-hello e2e-tool e2e-doc 2>&1 || exit 4",
		"e2e-hello && e2e-tool && e2e-doc",
	}, "\n")
	r := wslc(t, "", "run", "--rm", "-v", mirror+":/mirror:ro", img, "sh", "-c", script)
	out := r.Output
	if !r.OK() || strings.Contains(out, "WRONG-KEY-ACCEPTED") || !strings.Contains(out, "NO_PUBKEY") {
		t.Fatalf("container (exit %d):\n%s", r.Code, out)
	}
	for _, want := range []string{"hello from hosted", "tool from upstream", "doc"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}
