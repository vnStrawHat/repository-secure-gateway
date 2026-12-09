package yum

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"rsg/internal/repository/format"
)

func TestRebuildHosted(t *testing.T) {
	e, _, _ := setup(t)
	ctx := t.Context()
	rp, err := e.Svc.Repos.Get(ctx, "yum-hosted")
	if err != nil {
		t.Fatal(err)
	}
	rebuild := func() {
		t.Helper()
		if err := Rebuild(ctx, e.Svc, rp, format.RebuildOptions{}, t.Logf); err != nil {
			t.Fatal(err)
		}
	}
	served := func() map[string]pkgRef {
		t.Helper()
		data, _ := repomd(t, e, "yum-hosted")
		return locations(t, metadata(t, e, "yum-hosted", data, "primary"))
	}
	indexSum := func() string {
		t.Helper()
		a, err := e.Svc.Assets.Get(ctx, rp.ID, indexPath)
		if err != nil {
			t.Fatal(err)
		}
		return a.SHA256
	}
	hello, tool := pkg("hello", nil), pkg("tool", nil)
	helloLoc, toolLoc := "Packages/h/hello-1.0-1.x86_64.rpm", "Packages/t/tool-1.0-1.x86_64.rpm"
	e.Want("PUT", "/repo/yum-hosted/hello.rpm", string(hello), 201)
	e.Want("PUT", "/repo/yum-hosted/tool.rpm", string(tool), 201)

	// An entry removed from the index is added again.
	es, _, err := loadIndex(ctx, e.Svc, rp)
	if err != nil {
		t.Fatal(err)
	}
	var kept []entry
	for _, x := range es {
		if x.Location != helloLoc {
			kept = append(kept, x)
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
	if len(got) != 2 || got[helloLoc].sum != sha256hex(hello) || got[toolLoc].sum != sha256hex(tool) {
		t.Fatalf("after rebuild: %v", got)
	}
	data, _ := repomd(t, e, "yum-hosted")
	if fl := metadata(t, e, "yum-hosted", data, "filelists"); !strings.Contains(fl, "<file>/usr/bin/hello</file>") {
		t.Fatalf("filelists: %s", fl)
	}

	// A missing index is created, the same bytes each time (file times are the stored times).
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
	pa, _ := e.Svc.Assets.Get(ctx, rp.ID, "/"+helloLoc)
	es, _, _ = loadIndex(ctx, e.Svc, rp)
	for _, x := range es {
		if x.Location == helloLoc && !strings.Contains(x.Primary, `<time file="`+strconv.FormatInt(pa.CreatedAt.Unix(), 10)+`"`) {
			t.Fatalf("file time is not the stored time: %s", x.Primary)
		}
	}

	// An entry whose package is gone is dropped.
	if err := e.Svc.Assets.Delete(ctx, rp.ID, "/"+toolLoc); err != nil {
		t.Fatal(err)
	}
	rebuild()
	if got := served(); len(got) != 1 || got[helloLoc].sum == "" {
		t.Fatalf("after the package was deleted: %v", got)
	}

	// Nothing changed: the index asset is not rewritten.
	before, _ := e.Svc.Assets.Get(ctx, rp.ID, indexPath)
	rebuild()
	after, _ := e.Svc.Assets.Get(ctx, rp.ID, indexPath)
	if after.ID != before.ID || after.SHA256 != before.SHA256 || !after.LastVerified.Equal(before.LastVerified) {
		t.Fatal("a rebuild with nothing to change rewrote the index")
	}

	group, _ := e.Svc.Repos.Get(ctx, "yum-all")
	if err := Rebuild(ctx, e.Svc, group, format.RebuildOptions{}, t.Logf); err == nil {
		t.Fatal("group rebuild: no error")
	}
}

func TestRebuildProxy(t *testing.T) {
	e, _, _ := setup(t)
	ctx := t.Context()
	rp, _ := e.Svc.Repos.Get(ctx, "yum-pkgs") // checks packages: verifiedPackages is used
	other, _ := e.Svc.Repos.Get(ctx, "yum-proxy")
	repomd(t, e, "yum-pkgs")
	repomd(t, e, "yum-proxy")
	e.Want("GET", "/repo/yum-pkgs/Packages/t/tool-1.0-1.x86_64.rpm", "", 200)
	held := func() (rpmd, primary, signed, verified, otherSigned bool) {
		caches.mu.Lock()
		_, rpmd = caches.repomd[proxyKey(rp)]
		_, primary = caches.primary[proxyKey(rp)]
		_, signed = caches.signed[rp.ID]
		_, otherSigned = caches.signed[other.ID]
		caches.mu.Unlock()
		verifiedPackages.Range(func(k, _ any) bool {
			verified = verified || strings.HasPrefix(k.(string), proxyKey(rp)+"/")
			return true
		})
		return
	}
	if a, b, c, d, o := held(); !a || !b || !c || !d || !o {
		t.Fatalf("not cached before rebuild: %t %t %t %t %t", a, b, c, d, o)
	}
	if err := Rebuild(ctx, e.Svc, rp, format.RebuildOptions{}, t.Logf); err != nil {
		t.Fatal(err)
	}
	if a, b, c, d, o := held(); a || b || c || d || !o {
		t.Fatalf("after rebuild (repomd, primary, signed, verified, other proxy): %t %t %t %t %t", a, b, c, d, o)
	}
	e.Want("GET", "/repo/yum-pkgs/Packages/t/tool-1.0-1.x86_64.rpm", "", 200) // derived again from the stored copies
	if _, b, _, d, _ := held(); !b || !d {
		t.Fatal("primary and package check not derived again")
	}
}

// An index whose blob is gone, or that does not parse, is recreated from the
// stored packages; the next run writes nothing.
func TestRebuildUnreadable(t *testing.T) {
	e, _, _ := setup(t)
	ctx := t.Context()
	rp, _ := e.Svc.Repos.Get(ctx, "yum-hosted")
	e.Want("PUT", "/repo/yum-hosted/hello.rpm", string(pkg("hello", nil)), 201)
	e.Want("PUT", "/repo/yum-hosted/tool.rpm", string(pkg("tool", nil)), 201)
	for _, c := range []struct {
		name   string
		break_ func()
	}{
		{"missing blob", func() {
			a, _ := e.Svc.Assets.Get(ctx, rp.ID, indexPath)
			in, _ := e.Svc.Blobs.ByID(a.StoreID)
			if err := in.Store.Delete(ctx, a.SHA256); err != nil {
				t.Fatal(err)
			}
		}},
		{"corrupt", func() {
			if _, err := e.Svc.Store(ctx, rp, indexPath, "metadata", "application/json", nil, strings.NewReader(`[{"location":`)); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		c.break_()
		var log strings.Builder
		if err := Rebuild(ctx, e.Svc, rp, format.RebuildOptions{}, func(f string, a ...any) { fmt.Fprintf(&log, f+"\n", a...) }); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if !strings.Contains(log.String(), "recreating it") || !strings.Contains(log.String(), "2 entries added, 0 entries dropped, index created: true") {
			t.Fatalf("%s: log: %s", c.name, log.String())
		}
		data, _ := repomd(t, e, "yum-hosted")
		if got := locations(t, metadata(t, e, "yum-hosted", data, "primary")); len(got) != 2 {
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

// A package whose stored content is gone is skipped and logged; the others
// are listed (spec 051).
func TestRebuildMissingContent(t *testing.T) {
	e, _, _ := setup(t)
	rp, _ := e.Svc.Repos.Get(t.Context(), "yum-hosted")
	e.Want("PUT", "/repo/yum-hosted/hello.rpm", string(pkg("hello", nil)), 201)
	e.Want("PUT", "/repo/yum-hosted/tool.rpm", string(pkg("tool", nil)), 201)
	e.LoseContent(t, "yum-hosted", "tool", indexPath)
	var log strings.Builder
	if err := Rebuild(t.Context(), e.Svc, rp, format.RebuildOptions{}, func(f string, a ...any) { fmt.Fprintf(&log, f+"\n", a...) }); err != nil {
		t.Fatal(err)
	}
	idx := e.StoredText(t, "yum-hosted", indexPath)
	if !strings.Contains(log.String(), "its stored content is missing") || !strings.Contains(idx, "hello") || strings.Contains(idx, "tool") {
		t.Fatalf("log: %s\nindex: %s", log.String(), idx)
	}
}

// With a content check, a package whose content is missing counts as not
// stored: its entry is dropped and logged; a second run writes nothing
// (spec 052). Without one, the entry stays.
func TestRebuildContentCheck(t *testing.T) {
	e, _, _ := setup(t)
	ctx := t.Context()
	rp, _ := e.Svc.Repos.Get(ctx, "yum-hosted")
	helloLoc, toolLoc := "Packages/h/hello-1.0-1.x86_64.rpm", "Packages/t/tool-1.0-1.x86_64.rpm"
	e.Want("PUT", "/repo/yum-hosted/hello.rpm", string(pkg("hello", nil)), 201)
	e.Want("PUT", "/repo/yum-hosted/tool.rpm", string(pkg("tool", nil)), 201)
	a, _ := e.Svc.Assets.Get(ctx, rp.ID, "/"+toolLoc)
	in, _ := e.Svc.Blobs.ByID(a.StoreID)
	if err := in.Store.Delete(ctx, a.SHA256); err != nil {
		t.Fatal(err)
	}
	served := func() map[string]pkgRef {
		t.Helper()
		data, _ := repomd(t, e, "yum-hosted")
		return locations(t, metadata(t, e, "yum-hosted", data, "primary"))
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
	check := format.RebuildOptions{Missing: func(_ context.Context, p string) bool { return p == "/"+toolLoc }}
	run(check)
	if got := served(); len(got) != 1 || got[helloLoc].sum == "" || !strings.Contains(log.String(), "/"+toolLoc+": content missing") || !strings.Contains(log.String(), "1 entries dropped") {
		t.Fatalf("served: %v\nlog: %s", got, log.String())
	}
	before, _ := e.Svc.Assets.Get(ctx, rp.ID, indexPath)
	run(check)
	if after, _ := e.Svc.Assets.Get(ctx, rp.ID, indexPath); after.SHA256 != before.SHA256 || !after.LastVerified.Equal(before.LastVerified) || !strings.Contains(log.String(), "0 entries added, 0 entries dropped") {
		t.Fatalf("a second run changed the index; log: %s", log.String())
	}
}
