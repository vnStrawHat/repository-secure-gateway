package policy

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"testing"

	"rsg/internal/platform/dbtest"
	"rsg/internal/repository/repo"
	"rsg/internal/security/audit"
	"rsg/internal/storage/asset"
	"rsg/internal/supplychain/intel"
)

// TestOSPackages: apk, apt and yum repositories match the advisories of the
// release they name, by source package for apt (spec 044).
func TestOSPackages(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.Pool(t)
	in, err := intel.New(ctx, pool, slog.New(slog.NewTextHandler(io.Discard, nil)), func() (*http.Client, error) { return nil, nil }, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	load := func(eco, rec string) {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		w, _ := zw.Create("1.json")
		io.WriteString(w, rec)
		zw.Close()
		if _, err := in.Import(ctx, "osv", eco, &buf, audit.Entry{Actor: "test"}); err != nil {
			t.Fatal(err)
		}
	}
	load("Debian", `{"id":"DEBIAN-CVE-2024-1","affected":[{"package":{"ecosystem":"Debian:12","name":"hello"},"ecosystem_specific":{"urgency":"high"},
		"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"},{"fixed":"1.1-1"}]}]}]}`)
	load("Rocky Linux", `{"id":"RLSA-2024:1","summary":"Important: curl security update","affected":[{"package":{"ecosystem":"Rocky Linux:9","name":"curl"},
		"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"},{"fixed":"0:7.76.1-29.el9_4"}]}]}]}`)
	var store int64
	pool.QueryRow(ctx, `INSERT INTO blob_store (name, type, config) VALUES ('t', 'file', '{}') RETURNING id`).Scan(&store)
	for _, r := range [][3]string{
		{"deb", "apt", `{"intel": {"ecosystem": "Debian", "release": "12"}}`},
		{"deb11", "apt", `{"intel": {"ecosystem": "Debian", "release": "11"}}`},
		{"deb-none", "apt", `{}`},
		{"el9", "yum", `{"intel": {"ecosystem": "Rocky Linux", "release": "9"}}`},
	} {
		if _, err := pool.Exec(ctx, `INSERT INTO repository (name, format, type, blob_store_id, config) VALUES ($1, $2, 'proxy', $3, $4)`, r[0], r[1], store, r[2]); err != nil {
			t.Fatal(err)
		}
	}
	e, err := NewEngine(ctx, pool, in, repo.NewStore(pool, nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.SaveRule(ctx, 0, Rule{Name: "block-high", MinSeverity: ptr("HIGH"), Action: Block, Enabled: true}, audit.Entry{Actor: "t"}); err != nil {
		t.Fatal(err)
	}
	check := func(repoName, format string, c asset.Coord, want string) {
		t.Helper()
		if d, err := e.Check(ctx, Target{RepoName: repoName, Format: format}, c); err != nil || d.Action != want {
			t.Fatalf("%s %+v: %+v %v, want %s", repoName, c, d, err, want)
		}
	}
	lib := func(v string) asset.Coord { return asset.Coord{Namespace: "hello", Name: "libhello1", Version: v} }
	check("deb", "apt", lib("1.0-1"), Block)
	check("deb", "apt", lib("1.0-1+b1"), Block)
	check("deb", "apt", lib("1.1-1"), Allow)
	check("deb11", "apt", lib("1.0-1"), Allow)    // another release
	check("deb-none", "apt", lib("1.0-1"), Allow) // no intel section
	check("el9", "yum", asset.Coord{Namespace: "x86_64", Name: "curl", Version: "7.76.1-29.el9_3"}, Block)
	check("el9", "yum", asset.Coord{Namespace: "x86_64", Name: "curl", Version: "7.76.1-29.el9_4"}, Allow)

	// Exceptions match the binary package and order versions as dpkg does.
	if _, err := e.CreateException(ctx, Exception{Format: "apt", Package: "libhello*", Versions: "<1.0-2", Reason: "backported"}, audit.Entry{Actor: "t"}); err != nil {
		t.Fatal(err)
	}
	check("deb", "apt", lib("1.0-1"), Allow)
	check("deb", "apt", lib("1.0-2~bpo1"), Allow) // ~ sorts before the release
	check("deb", "apt", lib("1.0-2"), Block)
}
