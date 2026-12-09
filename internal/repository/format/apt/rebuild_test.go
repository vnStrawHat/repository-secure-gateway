package apt

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"rsg/internal/repository/format"
)

func TestRebuildHosted(t *testing.T) {
	e, _ := setup(t)
	ctx := t.Context()
	rp, err := e.Svc.Repos.Get(ctx, "apt-hosted")
	if err != nil {
		t.Fatal(err)
	}
	rebuild := func() {
		t.Helper()
		if err := Rebuild(ctx, e.Svc, rp, format.RebuildOptions{}, t.Logf); err != nil {
			t.Fatal(err)
		}
	}
	served := func() map[string]Paragraph {
		t.Helper()
		return packages(t, e, "apt-hosted", "bookworm", "main/binary-amd64/Packages", release(t, e, "apt-hosted", "bookworm"))
	}
	indexSum := func() string {
		t.Helper()
		a, err := e.Svc.Assets.Get(ctx, rp.ID, indexPath)
		if err != nil {
			t.Fatal(err)
		}
		return a.SHA256
	}
	hello, doc := "pool/main/h/hello/hello_1.0-1_amd64.deb", "pool/main/libd/libdoc/libdoc_1.0-1_all.deb"
	e.Want("PUT", "/repo/apt-hosted/hello.deb", string(deb("hello", "1.0-1", "amd64", false, "hello")), 201)
	e.Want("PUT", "/repo/apt-hosted/doc.deb", string(deb("libdoc", "1.0-1", "all", true, "doc")), 201)
	uploaded := string(Render([]Paragraph{served()[hello]}))

	// An entry removed from the index is added again, as upload wrote it.
	ps, _, err := loadIndex(ctx, e.Svc, rp)
	if err != nil {
		t.Fatal(err)
	}
	var kept []Paragraph
	for _, p := range ps {
		if p.Get("Filename") != hello {
			kept = append(kept, p)
		}
	}
	if err := saveIndex(ctx, e.Svc, rp, kept); err != nil {
		t.Fatal(err)
	}
	if got := served(); len(got) != 1 {
		t.Fatalf("before rebuild: %v", got)
	}
	rebuild()
	got := served()
	if len(got) != 2 || got[doc] == nil || string(Render([]Paragraph{got[hello]})) != uploaded {
		t.Fatalf("after rebuild: %v", got)
	}

	// A missing index is created, the same bytes each time.
	var sums []string
	for range 2 {
		if err := e.Svc.Assets.Delete(ctx, rp.ID, indexPath); err != nil {
			t.Fatal(err)
		}
		rebuild()
		if got := served(); len(got) != 2 {
			t.Fatalf("recreated index: %v", got)
		}
		sums = append(sums, indexSum())
	}
	if sums[0] != sums[1] {
		t.Fatal("recreated index differs between runs")
	}

	// An entry whose package is gone is dropped.
	if err := e.Svc.Assets.Delete(ctx, rp.ID, "/"+doc); err != nil {
		t.Fatal(err)
	}
	rebuild()
	if got := served(); len(got) != 1 || got[hello] == nil {
		t.Fatalf("after the package was deleted: %v", got)
	}

	// Nothing changed: the index asset is not rewritten.
	before, _ := e.Svc.Assets.Get(ctx, rp.ID, indexPath)
	rebuild()
	after, _ := e.Svc.Assets.Get(ctx, rp.ID, indexPath)
	if after.ID != before.ID || after.SHA256 != before.SHA256 || !after.LastVerified.Equal(before.LastVerified) {
		t.Fatal("a rebuild with nothing to change rewrote the index")
	}

	group, _ := e.Svc.Repos.Get(ctx, "apt-all")
	if err := Rebuild(ctx, e.Svc, group, format.RebuildOptions{}, t.Logf); err == nil {
		t.Fatal("group rebuild: no error")
	}
}

func TestRebuildProxy(t *testing.T) {
	e, _ := setup(t)
	ctx := t.Context()
	rp, _ := e.Svc.Repos.Get(ctx, "apt-proxy")
	group, _ := e.Svc.Repos.Get(ctx, "apt-all")
	packages(t, e, "apt-proxy", "bookworm", "main/binary-amd64/Packages.gz", release(t, e, "apt-proxy", "bookworm"))
	release(t, e, "apt-all", "bookworm")
	held := func() (rel, ix, signed, groupSigned bool) {
		caches.mu.Lock()
		defer caches.mu.Unlock()
		_, rel = caches.releases[proxyKey(rp)+"/dists/bookworm/InRelease"]
		_, ix = caches.indexes[proxyKey(rp)]
		_, signed = caches.signed[strconv.FormatInt(rp.ID, 10)+"/bookworm"]
		_, groupSigned = caches.signed[strconv.FormatInt(group.ID, 10)+"/bookworm"]
		return
	}
	if rel, ix, signed, g := held(); !rel || !ix || !signed || !g {
		t.Fatalf("not cached before rebuild: %t %t %t %t", rel, ix, signed, g)
	}
	if err := Rebuild(ctx, e.Svc, rp, format.RebuildOptions{}, t.Logf); err != nil {
		t.Fatal(err)
	}
	if rel, ix, signed, g := held(); rel || ix || signed || !g {
		t.Fatalf("after rebuild (release, index, signed, group): %t %t %t %t", rel, ix, signed, g)
	}
	e.Want("GET", "/repo/apt-proxy/pool/main/c/curl/curl_8.0-1_amd64.deb", "", 200) // derived again from the stored copies
	if _, ix, _, _ := held(); !ix {
		t.Fatal("index not derived again")
	}
}

// An index whose blob is gone is recreated from the stored packages; junk
// entries (a path no stored file can have) are dropped; the next run writes
// nothing.
func TestRebuildUnreadable(t *testing.T) {
	e, _ := setup(t)
	ctx := t.Context()
	rp, _ := e.Svc.Repos.Get(ctx, "apt-hosted")
	e.Want("PUT", "/repo/apt-hosted/hello.deb", string(deb("hello", "1.0-1", "amd64", false, "hello")), 201)
	e.Want("PUT", "/repo/apt-hosted/doc.deb", string(deb("libdoc", "1.0-1", "all", true, "doc")), 201)
	for _, c := range []struct {
		name   string
		want   []string
		break_ func()
	}{
		{"missing blob", []string{"recreating it", "2 entries added, 0 entries dropped, index created: true"}, func() {
			a, _ := e.Svc.Assets.Get(ctx, rp.ID, indexPath)
			in, _ := e.Svc.Blobs.ByID(a.StoreID)
			if err := in.Store.Delete(ctx, a.SHA256); err != nil {
				t.Fatal(err)
			}
		}},
		{"corrupt", []string{"2 entries added, 1 entries dropped"}, func() {
			if _, err := e.Svc.Store(ctx, rp, indexPath, "metadata", "text/plain", nil, strings.NewReader("\x1f\x8b\x08\x00\nPackage: x\nFilename: \xff\x00\n\n")); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		c.break_()
		var log strings.Builder
		if err := Rebuild(ctx, e.Svc, rp, format.RebuildOptions{}, func(f string, a ...any) { fmt.Fprintf(&log, f+"\n", a...) }); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		for _, w := range c.want {
			if !strings.Contains(log.String(), w) {
				t.Fatalf("%s: log: %s", c.name, log.String())
			}
		}
		if got := packages(t, e, "apt-hosted", "bookworm", "main/binary-amd64/Packages", release(t, e, "apt-hosted", "bookworm")); len(got) != 2 {
			t.Fatalf("%s: served: %v", c.name, got)
		}
		a, _ := e.Svc.Assets.Get(ctx, rp.ID, indexPath)
		if err := Rebuild(ctx, e.Svc, rp, format.RebuildOptions{}, t.Logf); err != nil {
			t.Fatal(err)
		}
		if again, _ := e.Svc.Assets.Get(ctx, rp.ID, indexPath); again.SHA256 != a.SHA256 || !again.LastVerified.Equal(a.LastVerified) {
			t.Fatalf("%s: a second rebuild rewrote the index", c.name)
		}
	}
}

// A package whose control holds text that is not UTF-8 (Latin-1) uploads,
// serves, and is left alone by rebuild.
func TestLatin1Control(t *testing.T) {
	e, _ := setup(t)
	ctx := t.Context()
	rp, _ := e.Svc.Repos.Get(ctx, "apt-hosted")
	control := "Package: latin\nVersion: 1.0-1\nArchitecture: amd64\nMaintainer: Jos\xe9 <j@example.com>\nDescription: caf\xe9\n"
	pkg := arOf([]byte("debian-binary"), []byte("2.0\n"), []byte("control.tar.gz"), gzOf(tarOf("./control", control)), []byte("data.tar.gz"), gzOf(tarOf("./usr/share/latin", "x")))
	e.Want("PUT", "/repo/apt-hosted/latin.deb", string(pkg), 201)
	e.Want("PUT", "/repo/apt-hosted/hello.deb", string(deb("hello", "1.0-1", "amd64", false, "hello")), 201)
	if got := packages(t, e, "apt-hosted", "bookworm", "main/binary-amd64/Packages", release(t, e, "apt-hosted", "bookworm")); len(got) != 2 {
		t.Fatalf("served: %v", got)
	}
	a, _ := e.Svc.Assets.Get(ctx, rp.ID, indexPath)
	for range 2 {
		if err := Rebuild(ctx, e.Svc, rp, format.RebuildOptions{}, t.Logf); err != nil {
			t.Fatal(err)
		}
	}
	if again, _ := e.Svc.Assets.Get(ctx, rp.ID, indexPath); again.SHA256 != a.SHA256 {
		t.Fatal("rebuild rewrote an index holding Latin-1 text")
	}
}

// A package whose stored content is gone is skipped and logged; the others
// are listed (spec 051).
func TestRebuildMissingContent(t *testing.T) {
	e, _ := setup(t)
	rp, _ := e.Svc.Repos.Get(t.Context(), "apt-hosted")
	e.Want("PUT", "/repo/apt-hosted/hello.deb", string(deb("hello", "1.0-1", "amd64", false, "hello")), 201)
	e.Want("PUT", "/repo/apt-hosted/doc.deb", string(deb("libdoc", "1.0-1", "all", true, "doc")), 201)
	e.LoseContent(t, "apt-hosted", "libdoc", indexPath)
	var log strings.Builder
	if err := Rebuild(t.Context(), e.Svc, rp, format.RebuildOptions{}, func(f string, a ...any) { fmt.Fprintf(&log, f+"\n", a...) }); err != nil {
		t.Fatal(err)
	}
	idx := e.StoredText(t, "apt-hosted", indexPath)
	if !strings.Contains(log.String(), "its stored content is missing") || !strings.Contains(idx, "Package: hello") || strings.Contains(idx, "libdoc") {
		t.Fatalf("log: %s\nindex: %s", log.String(), idx)
	}
}

// With a content check, a package whose content is missing counts as not
// stored: its entry is dropped and logged; a second run writes nothing
// (spec 052). Without one, the entry stays.
func TestRebuildContentCheck(t *testing.T) {
	e, _ := setup(t)
	ctx := t.Context()
	rp, _ := e.Svc.Repos.Get(ctx, "apt-hosted")
	hello, doc := "pool/main/h/hello/hello_1.0-1_amd64.deb", "pool/main/libd/libdoc/libdoc_1.0-1_all.deb"
	e.Want("PUT", "/repo/apt-hosted/hello.deb", string(deb("hello", "1.0-1", "amd64", false, "hello")), 201)
	e.Want("PUT", "/repo/apt-hosted/doc.deb", string(deb("libdoc", "1.0-1", "all", true, "doc")), 201)
	a, _ := e.Svc.Assets.Get(ctx, rp.ID, "/"+doc)
	in, _ := e.Svc.Blobs.ByID(a.StoreID)
	if err := in.Store.Delete(ctx, a.SHA256); err != nil {
		t.Fatal(err)
	}
	served := func() map[string]Paragraph {
		t.Helper()
		return packages(t, e, "apt-hosted", "bookworm", "main/binary-amd64/Packages", release(t, e, "apt-hosted", "bookworm"))
	}
	var log strings.Builder
	run := func(opt format.RebuildOptions) {
		t.Helper()
		log.Reset()
		if err := Rebuild(ctx, e.Svc, rp, opt, func(f string, a ...any) { fmt.Fprintf(&log, f+"\n", a...) }); err != nil {
			t.Fatal(err)
		}
	}
	run(format.RebuildOptions{})
	if got := served(); len(got) != 2 {
		t.Fatalf("without a content check: %v", got)
	}
	check := format.RebuildOptions{Missing: func(_ context.Context, p string) bool { return p == "/"+doc }}
	run(check)
	if got := served(); len(got) != 1 || got[hello] == nil || !strings.Contains(log.String(), "/"+doc+": content missing") || !strings.Contains(log.String(), "1 entries dropped") {
		t.Fatalf("served: %v\nlog: %s", got, log.String())
	}
	before, _ := e.Svc.Assets.Get(ctx, rp.ID, indexPath)
	run(check)
	if after, _ := e.Svc.Assets.Get(ctx, rp.ID, indexPath); after.SHA256 != before.SHA256 || !after.LastVerified.Equal(before.LastVerified) || !strings.Contains(log.String(), "0 entries added, 0 entries dropped") {
		t.Fatalf("a second run changed the index; log: %s", log.String())
	}
}
