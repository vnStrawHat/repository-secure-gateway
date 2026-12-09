package npm_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"rsg/internal/repository/format"
	"rsg/internal/repository/format/npm"
	"rsg/internal/storage/asset"
)

// tgz is a package tarball holding package/package.json.
func tgz(t *testing.T, name, version string) string {
	t.Helper()
	pj, _ := json.Marshal(map[string]any{"name": name, "version": version, "description": "from the tarball"})
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	tw := tar.NewWriter(zw)
	tw.WriteHeader(&tar.Header{Name: "package/package.json", Mode: 0o644, Size: int64(len(pj))})
	tw.Write(pj)
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	zw.Close()
	return b.String()
}

// TestRebuild: entries removed from the stored packument, or the whole
// packument, come back from the stored tarballs; client-only fields stay;
// an entry without a tarball is dropped; a second run changes nothing
// (spec 050).
func TestRebuild(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	rp, err := e.Svc.Repos.Get(ctx, "npm-hosted")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"1.0.0", "1.1.0", "1.2.0"} {
		e.Want("PUT", "/repo/npm-hosted/is-thing", publishBody("is-thing", v, tgz(t, "is-thing", v)), 201)
	}
	e.Want("PUT", "/repo/npm-hosted/-/package/is-thing/dist-tags/beta", `"1.0.0"`, 200)
	// 1.0.0 leaves the index (its tag must survive), 1.2.0 its tarball.
	a, _ := e.Svc.Assets.Get(ctx, rp.ID, "/is-thing")
	b, _ := e.Svc.ReadAll(ctx, a)
	doc, err := npm.ParsePackument(b)
	if err != nil {
		t.Fatal(err)
	}
	published := doc.Versions["1.0.0"]["dist"].(map[string]any)
	delete(doc.Versions, "1.0.0")
	delete(doc.Time, "1.0.0")
	if _, err := e.Svc.Store(ctx, rp, "/is-thing", "metadata", "application/json", nil, bytes.NewReader(doc.Bytes())); err != nil {
		t.Fatal(err)
	}
	if err := e.Svc.Assets.Delete(ctx, rp.ID, "/is-thing/-/is-thing-1.2.0.tgz"); err != nil {
		t.Fatal(err)
	}

	rebuild := func(name string) {
		t.Helper()
		r, err := e.Svc.Repos.Get(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		if err := npm.Rebuild(ctx, e.Svc, r, format.RebuildOptions{}, t.Logf); err != nil {
			t.Fatal(err)
		}
	}
	type packument struct {
		DistTags map[string]string `json:"dist-tags"`
		Versions map[string]struct {
			Description string
			Dist        struct{ Tarball, Shasum, Integrity string }
		}
		Time map[string]string
	}
	get := func(path string) packument {
		t.Helper()
		var p packument
		if err := json.Unmarshal([]byte(e.Want("GET", "/repo/npm-hosted"+path, "", 200)), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	sha := func(path string) string {
		t.Helper()
		a, err := e.Svc.Assets.Get(ctx, rp.ID, path)
		if err != nil {
			t.Fatal(err)
		}
		return a.SHA256
	}

	rebuild("npm-hosted")
	p := get("/is-thing")
	if len(p.Versions) != 2 || p.Versions["1.0.0"].Description != "from the tarball" ||
		p.Versions["1.0.0"].Dist.Shasum != published["shasum"] || p.Versions["1.0.0"].Dist.Integrity != published["integrity"] ||
		p.DistTags["beta"] != "1.0.0" || p.DistTags["latest"] != "1.1.0" {
		t.Fatalf("packument after removing an entry: %+v", p)
	}
	tarball := p.Versions["1.0.0"].Dist.Tarball
	if got := e.Want("GET", tarball[len(e.URL):], "", 200); got != tgz(t, "is-thing", "1.0.0") {
		t.Fatal("the added entry's tarball URL does not serve it")
	}
	before := sha("/is-thing")
	rebuild("npm-hosted")
	if sha("/is-thing") != before {
		t.Fatal("a second rebuild rewrote the packument")
	}

	// The packument is gone: created from the tarballs, times from the stored assets.
	e.Want("PUT", "/repo/npm-hosted/@acme%2fui", publishBody("@acme/ui", "1.0.0", tgz(t, "@acme/ui", "1.0.0")), 201)
	for _, path := range []string{"/is-thing", "/@acme%2fui"} {
		if err := e.Svc.Assets.Delete(ctx, rp.ID, path); err != nil {
			t.Fatal(err)
		}
	}
	rebuild("npm-hosted")
	p = get("/is-thing")
	t1, _ := e.Svc.Assets.Get(ctx, rp.ID, "/is-thing/-/is-thing-1.1.0.tgz")
	if len(p.Versions) != 2 || p.DistTags["latest"] != "1.1.0" || p.Time["1.1.0"] != t1.CreatedAt.UTC().Format("2006-01-02T15:04:05.000Z") ||
		p.Time["modified"] != p.Time["1.1.0"] {
		t.Fatalf("recreated packument: %+v", p)
	}
	if p := get("/@acme%2fui"); p.Versions["1.0.0"].Description != "from the tarball" || p.DistTags["latest"] != "1.0.0" {
		t.Fatalf("recreated scoped packument: %+v", p)
	}
	before = sha("/is-thing")
	rebuild("npm-hosted")
	if sha("/is-thing") != before {
		t.Fatal("a second rebuild rewrote the recreated packument")
	}

	// A packument with no tarball left is deleted.
	for _, v := range []string{"1.0.0", "1.1.0"} {
		e.Svc.Assets.Delete(ctx, rp.ID, "/is-thing/-/is-thing-"+v+".tgz")
	}
	rebuild("npm-hosted")
	e.Want("GET", "/repo/npm-hosted/is-thing", "", 404)

	rebuild("npm-proxy") // nothing to do
	g, _ := e.Svc.Repos.Get(ctx, "npm-public")
	if npm.Rebuild(ctx, e.Svc, g, format.RebuildOptions{}, t.Logf) == nil {
		t.Fatal("a group was rebuilt")
	}
}

// TestRebuildRecover: a packument that is deleted, does not parse or whose
// blob is missing is recreated; the log names it and each re-added version;
// a second run writes nothing (spec 051).
func TestRebuildRecover(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	rp, err := e.Svc.Repos.Get(ctx, "npm-hosted")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"1.0.0", "1.1.0"} {
		e.Want("PUT", "/repo/npm-hosted/is-thing", publishBody("is-thing", v, tgz(t, "is-thing", v)), 201)
	}
	var logs []string
	rebuild := func() {
		t.Helper()
		logs = nil
		logf := func(f string, a ...any) { logs = append(logs, fmt.Sprintf(f, a...)) }
		if err := npm.Rebuild(ctx, e.Svc, rp, format.RebuildOptions{}, logf); err != nil {
			t.Fatal(err)
		}
	}
	stored := func() *asset.Asset {
		t.Helper()
		a, err := e.Svc.Assets.Get(ctx, rp.ID, "/is-thing")
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	check := func(what string, wantLogs ...string) {
		t.Helper()
		for _, l := range append(wantLogs,
			"is-thing: recreated: dist-tags other than latest and deprecations could not be recovered",
			"is-thing@1.0.0: re-added from its tarball", "is-thing@1.1.0: re-added from its tarball") {
			if !slices.ContainsFunc(logs, func(s string) bool { return strings.HasPrefix(s, l) }) {
				t.Fatalf("%s: no log line %q in %q", what, l, logs)
			}
		}
		var p struct {
			DistTags map[string]string `json:"dist-tags"`
			Versions map[string]struct{ Description string }
		}
		if err := json.Unmarshal([]byte(e.Want("GET", "/repo/npm-hosted/is-thing", "", 200)), &p); err != nil {
			t.Fatal(err)
		}
		if len(p.Versions) != 2 || p.Versions["1.0.0"].Description != "from the tarball" || p.DistTags["latest"] != "1.1.0" {
			t.Fatalf("%s: %+v", what, p)
		}
		before := stored().SHA256
		rebuild()
		if stored().SHA256 != before || len(logs) != 1 || !strings.HasSuffix(logs[0], "0 entries added, 0 entries dropped, 0 indexes created") {
			t.Fatalf("%s: a second rebuild rewrote the packument or logged more: %q", what, logs)
		}
	}

	if err := e.Svc.Assets.Delete(ctx, rp.ID, "/is-thing"); err != nil {
		t.Fatal(err)
	}
	rebuild()
	check("packument deleted")

	if _, err := e.Svc.Store(ctx, rp, "/is-thing", "metadata", "application/json", nil, strings.NewReader("{not json")); err != nil {
		t.Fatal(err)
	}
	rebuild()
	check("corrupt packument", "is-thing: unreadable packument")

	// The recreated packument has the same content as the lost one: the
	// blob must still be written again.
	a := stored()
	in, _ := e.Svc.Blobs.ByID(a.StoreID)
	if err := in.Store.Delete(ctx, a.SHA256); err != nil {
		t.Fatal(err)
	}
	rebuild()
	check("blob missing", "is-thing: unreadable packument")
}

// A version whose tarball content is gone is skipped and logged; the others
// are listed (spec 051).
func TestRebuildMissingContent(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	rp, _ := e.Svc.Repos.Get(ctx, "npm-hosted")
	for _, v := range []string{"1.0.0", "1.1.0"} {
		e.Want("PUT", "/repo/npm-hosted/is-lost", publishBody("is-lost", v, tgz(t, "is-lost", v)), 201)
	}
	e.LoseContent(t, "npm-hosted", "1.1.0", "/is-lost")
	var log strings.Builder
	if err := npm.Rebuild(ctx, e.Svc, rp, format.RebuildOptions{}, func(f string, a ...any) { fmt.Fprintf(&log, f+"\n", a...) }); err != nil {
		t.Fatal(err)
	}
	doc := e.StoredText(t, "npm-hosted", "/is-lost")
	if !strings.Contains(log.String(), "is-lost@1.1.0: its stored content is missing") || !strings.Contains(doc, `"1.0.0"`) || strings.Contains(doc, `"1.1.0"`) {
		t.Fatalf("log: %s\npackument: %s", log.String(), doc)
	}
}

// TestRebuildContentCheck: with a content check, a version whose tarball
// lost its content leaves the packument (latest repaired) and is logged;
// without one it stays (spec 052).
func TestRebuildContentCheck(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	rp, _ := e.Svc.Repos.Get(ctx, "npm-hosted")
	for _, v := range []string{"1.0.0", "1.1.0"} {
		e.Want("PUT", "/repo/npm-hosted/is-gone", publishBody("is-gone", v, tgz(t, "is-gone", v)), 201)
	}
	const lost = "/is-gone/-/is-gone-1.1.0.tgz"
	a, err := e.Svc.Assets.Get(ctx, rp.ID, lost)
	if err != nil {
		t.Fatal(err)
	}
	in, _ := e.Svc.Blobs.ByID(a.StoreID)
	if err := in.Store.Delete(ctx, a.SHA256); err != nil {
		t.Fatal(err)
	}
	var log strings.Builder
	var p struct {
		DistTags map[string]string `json:"dist-tags"`
		Versions map[string]any
	}
	rebuild := func(opt format.RebuildOptions) {
		t.Helper()
		log.Reset()
		if err := npm.Rebuild(ctx, e.Svc, rp, opt, func(f string, a ...any) { fmt.Fprintf(&log, f+"\n", a...) }); err != nil {
			t.Fatal(err)
		}
		p.Versions = nil
		if err := json.Unmarshal([]byte(e.Want("GET", "/repo/npm-hosted/is-gone", "", 200)), &p); err != nil {
			t.Fatal(err)
		}
	}

	rebuild(format.RebuildOptions{})
	if len(p.Versions) != 2 || p.DistTags["latest"] != "1.1.0" || strings.Contains(log.String(), "content missing") {
		t.Fatalf("without a content check: %+v\n%s", p, log.String())
	}
	rebuild(format.RebuildOptions{Missing: func(_ context.Context, p string) bool { return p == lost }})
	if len(p.Versions) != 1 || p.Versions["1.0.0"] == nil || p.DistTags["latest"] != "1.0.0" || !strings.Contains(log.String(), "is-gone@1.1.0: content missing") {
		t.Fatalf("with a content check: %+v\n%s", p, log.String())
	}
}
