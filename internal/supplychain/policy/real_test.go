package policy

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"rsg/internal/platform/dbtest"
	"rsg/internal/repository/repo"
	"rsg/internal/security/audit"
	"rsg/internal/storage/asset"
	"rsg/internal/supplychain/intel"
	"rsg/internal/supplychain/version"
)

func TestRealOS(t *testing.T) {
	dir := os.Getenv("OS_REAL")
	if dir == "" {
		t.Skip()
	}
	ctx := context.Background()
	pool := dbtest.Pool(t)
	in, _ := intel.New(ctx, pool, slog.New(slog.NewTextHandler(io.Discard, nil)), func() (*http.Client, error) { return nil, nil }, t.TempDir())
	for _, z := range [][2]string{{"Alpine", "osvreal/Alpine.zip"}, {"Debian", "osvreal/Debian.zip"}, {"Rocky Linux", "osvreal/Rocky_Linux.zip"}, {"AlmaLinux", "osvreal/AlmaLinux.zip"}} {
		f, _ := os.Open(dir + "/" + z[1])
		start := time.Now()
		snap, err := in.Import(ctx, "osv", z[0], f, audit.Entry{Actor: "t"})
		f.Close()
		t.Logf("%s: %+v %v in %s", z[0], snap, err, time.Since(start).Round(time.Millisecond))
	}
	var store int64
	pool.QueryRow(ctx, `INSERT INTO blob_store (name, type, config) VALUES ('t', 'file', '{}') RETURNING id`).Scan(&store)
	for _, r := range [][3]string{{"alp", "apk", `{"intel":{"ecosystem":"Alpine","release":"v3.20"}}`}, {"deb", "apt", `{"intel":{"ecosystem":"Debian","release":"12"}}`},
		{"deb-wl", "apt", `{"intel":{"ecosystem":"Debian","release":"12"},"whitelist_enabled":true}`}, {"el", "yum", `{"intel":{"ecosystem":"Rocky Linux","release":"9"}}`}} {
		pool.Exec(ctx, `INSERT INTO repository (name, format, type, blob_store_id, config) VALUES ($1, $2, 'proxy', $3, $4)`, r[0], r[1], store, r[2])
	}
	e, _ := NewEngine(ctx, pool, in, repo.NewStore(pool, nil))
	e.SaveRule(ctx, 0, Rule{Name: "block-high", MinSeverity: ptr("HIGH"), Fix: "available", Action: Block, Enabled: true}, audit.Entry{Actor: "t"})

	run := func(name, repoName, format string, cs []asset.Coord) {
		start := time.Now()
		affected, fixable, blocked := 0, 0, 0
		var ex []string
		for _, c := range cs {
			x, err := e.Explain(ctx, Target{RepoName: repoName, Format: format}, c)
			if err != nil {
				t.Fatal(err)
			}
			if len(x.Advisories) > 0 {
				affected++
			}
			for _, m := range x.Advisories {
				if m.HasFix {
					fixable++
					if len(ex) < 6 {
						ex = append(ex, c.Name+" "+c.Version+" "+m.ID)
					}
					break
				}
			}
			if x.Action == Block {
				blocked++
			}
		}
		t.Logf("%s: %d packages in %s; with advisories %d, with a fixed one %d, blocked %d; e.g. %v", name, len(cs), time.Since(start).Round(time.Millisecond), affected, fixable, blocked, ex)
	}
	// Alpine 3.20 index
	b, _ := os.ReadFile(dir + "/apkreal/APKINDEX.tar.gz")
	zr, _ := gzip.NewReader(bytes.NewReader(b))
	zr.Multistream(true)
	tr := tar.NewReader(zr)
	var cs []asset.Coord
	for {
		h, err := tr.Next()
		if err != nil {
			break
		}
		if h.Name != "APKINDEX" {
			continue
		}
		text, _ := io.ReadAll(tr)
		for _, para := range strings.Split(string(text), "\n\n") {
			f := map[string]string{}
			for _, l := range strings.Split(para, "\n") {
				if len(l) > 2 && l[1] == ':' {
					f[l[:1]] = l[2:]
				}
			}
			if f["V"] != "" {
				o := f["o"]
				if o == "" {
					o = f["P"]
				}
				cs = append(cs, asset.Coord{Namespace: o, Name: f["P"], Version: f["V"]})
			}
		}
	}
	run("alpine v3.20", "alp", "apk", cs)
	run("alpine old zlib", "alp", "apk", []asset.Coord{{Namespace: "zlib", Name: "zlib", Version: "1.2.11-r0"}})
	// Debian 12
	pz, _ := os.ReadFile(dir + "/aptreal/Packages.gz")
	zr, _ = gzip.NewReader(bytes.NewReader(pz))
	text, _ := io.ReadAll(zr)
	cs = nil
	for _, para := range strings.Split(string(text), "\n\n") {
		f := map[string]string{}
		for _, l := range strings.Split(para, "\n") {
			if k, v, ok := strings.Cut(l, ": "); ok && !strings.HasPrefix(l, " ") {
				f[k] = v
			}
		}
		if f["Version"] != "" {
			src, _, _ := strings.Cut(f["Source"], " ")
			if src == "" {
				src = f["Package"]
			}
			cs = append(cs, asset.Coord{Namespace: src, Name: f["Package"], Version: f["Version"]})
		}
	}
	run("debian 12", "deb", "apt", cs)
	run("debian 12, whitelist on", "deb-wl", "apt", cs)
	run("debian 12 again (cached)", "deb", "apt", cs)
	// Rocky 9 BaseOS
	pz, _ = os.ReadFile(dir + "/yumreal/primary.xml.gz")
	zr, _ = gzip.NewReader(bytes.NewReader(pz))
	text, _ = io.ReadAll(zr)
	cs = nil
	re := regexp.MustCompile(`<name>([^<]+)</name>\s*<arch>([^<]+)</arch>\s*<version epoch="(\d+)" ver="([^"]+)" rel="([^"]+)"/>`)
	for _, m := range re.FindAllStringSubmatch(string(text), -1) {
		v := m[4] + "-" + m[5]
		if m[3] != "0" {
			v = m[3] + ":" + v
		}
		cs = append(cs, asset.Coord{Namespace: m[2], Name: m[1], Version: v})
	}
	run("rocky 9 baseos", "el", "yum", cs)
	newest := map[string]asset.Coord{} // the repository keeps older builds next to their fixes
	for _, c := range cs {
		k := c.Namespace + "/" + c.Name
		if n, ok := newest[k]; !ok || version.CompareRPM(c.Version, n.Version) > 0 {
			newest[k] = c
		}
	}
	cs = cs[:0]
	for _, c := range newest {
		cs = append(cs, c)
	}
	run("rocky 9 baseos, newest builds", "el", "yum", cs)
	run("rocky old openssl-libs", "el", "yum", []asset.Coord{{Namespace: "x86_64", Name: "openssl-libs", Version: "1:3.0.1-41.el9_0"}})
}

// debCoords reads the packages of a Packages.gz as components.
func debCoords(t *testing.T, path string) []asset.Coord {
	pz, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	zr, _ := gzip.NewReader(bytes.NewReader(pz))
	text, _ := io.ReadAll(zr)
	var cs []asset.Coord
	for _, para := range strings.Split(string(text), "\n\n") {
		f := map[string]string{}
		for _, l := range strings.Split(para, "\n") {
			if k, v, ok := strings.Cut(l, ": "); ok && !strings.HasPrefix(l, " ") {
				f[k] = v
			}
		}
		if f["Version"] != "" {
			src, _, _ := strings.Cut(f["Source"], " ")
			if src == "" {
				src = f["Package"]
			}
			cs = append(cs, asset.Coord{Namespace: src, Name: f["Package"], Version: f["Version"]})
		}
	}
	return cs
}

// newestOf keeps the newest build of each (namespace, name).
func newestOf(cs []asset.Coord, cmp func(a, b string) int) []asset.Coord {
	newest := map[string]asset.Coord{}
	for _, c := range cs {
		k := c.Namespace + "/" + c.Name
		if n, ok := newest[k]; !ok || cmp(c.Version, n.Version) > 0 {
			newest[k] = c
		}
	}
	out := make([]asset.Coord, 0, len(newest))
	for _, c := range newest {
		out = append(out, c)
	}
	return out
}

// TestRealUbuntuRedHat: real Ubuntu 24.04 and Rocky 9 indexes against the
// real Ubuntu and Red Hat advisories (spec 046). OS_REAL holds
// osvreal/{Ubuntu,Red_Hat}.zip, ubureal/noble{,-updates,-security}-Packages.gz
// and yumreal/primary.xml.gz.
func TestRealUbuntuRedHat(t *testing.T) {
	dir := os.Getenv("OS_REAL")
	if dir == "" {
		t.Skip()
	}
	ctx := context.Background()
	pool := dbtest.Pool(t)
	in, _ := intel.New(ctx, pool, slog.New(slog.NewTextHandler(io.Discard, nil)), func() (*http.Client, error) { return nil, nil }, t.TempDir())
	for _, z := range [][2]string{{"Red Hat", "osvreal/Red_Hat.zip"}, {"Ubuntu", "osvreal/Ubuntu.zip"}} {
		f, _ := os.Open(dir + "/" + z[1])
		start := time.Now()
		snap, err := in.Import(ctx, "osv", z[0], f, audit.Entry{Actor: "t"})
		f.Close()
		t.Logf("%s: %+v %v in %s", z[0], snap, err, time.Since(start).Round(time.Second))
	}
	var store int64
	pool.QueryRow(ctx, `INSERT INTO blob_store (name, type, config) VALUES ('t', 'file', '{}') RETURNING id`).Scan(&store)
	for _, r := range [][3]string{{"ubu", "apt", `{"intel":{"ecosystem":"Ubuntu","release":"24.04:LTS"}}`}, {"rh", "yum", `{"intel":{"ecosystem":"Red Hat","release":"enterprise_linux:9"}}`}} {
		pool.Exec(ctx, `INSERT INTO repository (name, format, type, blob_store_id, config) VALUES ($1, $2, 'proxy', $3, $4)`, r[0], r[1], store, r[2])
	}
	e, _ := NewEngine(ctx, pool, in, repo.NewStore(pool, nil))
	e.SaveRule(ctx, 0, Rule{Name: "block-high", MinSeverity: ptr("HIGH"), Fix: "available", Action: Block, Enabled: true}, audit.Entry{Actor: "t"})
	run := func(name, repoName, format string, cs []asset.Coord) {
		start := time.Now()
		affected, fixable, blocked := 0, 0, 0
		var ex []string
		for _, c := range cs {
			x, err := e.Explain(ctx, Target{RepoName: repoName, Format: format}, c)
			if err != nil {
				t.Fatal(err)
			}
			if len(x.Advisories) > 0 {
				affected++
			}
			for _, m := range x.Advisories {
				if m.HasFix {
					fixable++
					if len(ex) < 6 {
						ex = append(ex, c.Namespace+"/"+c.Name+" "+c.Version+" "+m.ID)
					}
					break
				}
			}
			if x.Action == Block {
				blocked++
			}
		}
		t.Logf("%s: %d packages in %s; with advisories %d, with a fixed one %d, blocked %d; e.g. %v", name, len(cs), time.Since(start).Round(time.Millisecond), affected, fixable, blocked, ex)
	}
	release := debCoords(t, dir+"/ubureal/noble-Packages.gz")
	all := append(append(append([]asset.Coord{}, release...), debCoords(t, dir+"/ubureal/noble-updates-Packages.gz")...), debCoords(t, dir+"/ubureal/noble-security-Packages.gz")...)
	run("ubuntu 24.04 release pocket", "ubu", "apt", release)
	run("ubuntu 24.04 newest across pockets", "ubu", "apt", newestOf(all, version.CompareDpkg))
	// Kernel binaries carry their ABI in the name, so old ABIs stay "newest": keep each source's newest version only.
	bySource := map[string]string{}
	for _, c := range all {
		if v, ok := bySource[c.Namespace]; !ok || version.CompareDpkg(c.Version, v) > 0 {
			bySource[c.Namespace] = c.Version
		}
	}
	var current []asset.Coord
	for _, c := range newestOf(all, version.CompareDpkg) {
		if c.Version == bySource[c.Namespace] {
			current = append(current, c)
		}
	}
	run("ubuntu 24.04 newest version of each source", "ubu", "apt", current)
	for _, src := range []string{"linux", "linux-aws", "openssl", "glibc"} {
		start := time.Now()
		m, err := in.Lookup(ctx, "Ubuntu", "24.04:LTS/"+src, "0")
		t.Logf("cold lookup %s: %d advisories in %s %v", src, len(m), time.Since(start).Round(time.Millisecond), err)
		start = time.Now()
		in.Lookup(ctx, "Ubuntu", "24.04:LTS/"+src, "0")
		t.Logf("warm lookup %s in %s", src, time.Since(start).Round(time.Microsecond))
	}
	run("ubuntu old openssl", "ubu", "apt", []asset.Coord{{Namespace: "openssl", Name: "libssl3t64", Version: "3.0.13-0ubuntu3"}})

	pz, _ := os.ReadFile(dir + "/yumreal/primary.xml.gz")
	zr, _ := gzip.NewReader(bytes.NewReader(pz))
	text, _ := io.ReadAll(zr)
	var cs []asset.Coord
	re := regexp.MustCompile(`<name>([^<]+)</name>\s*<arch>([^<]+)</arch>\s*<version epoch="(\d+)" ver="([^"]+)" rel="([^"]+)"/>`)
	for _, m := range re.FindAllStringSubmatch(string(text), -1) {
		cs = append(cs, asset.Coord{Namespace: m[2], Name: m[1], Version: m[3] + ":" + m[4] + "-" + m[5]})
	}
	run("rocky 9 baseos newest, against RHEL 9 (plausibility only)", "rh", "yum", newestOf(cs, version.CompareRPM))
	run("rhel 9 old openssl-libs", "rh", "yum", []asset.Coord{{Namespace: "x86_64", Name: "openssl-libs", Version: "1:3.0.1-41.el9_0"}})
}
