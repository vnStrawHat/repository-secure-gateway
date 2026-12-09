package apk_test

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"rsg/internal/repository/format"
	"rsg/internal/repository/format/apk"
	"rsg/internal/repository/format/formattest"
)

func rebuild(t *testing.T, e *formattest.Env, name string) string {
	t.Helper()
	return rebuildWith(t, e, name, format.RebuildOptions{})
}

func rebuildWith(t *testing.T, e *formattest.Env, name string, opt format.RebuildOptions) string {
	t.Helper()
	ctx := context.Background()
	rp, err := e.Svc.Repos.Get(ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	var log strings.Builder
	if err := apk.Rebuild(ctx, e.Svc, rp, opt, func(f string, a ...any) { fmt.Fprintf(&log, f+"\n", a...) }); err != nil {
		t.Fatal(err)
	}
	return log.String()
}

func TestRebuildHosted(t *testing.T) {
	e, _ := setup(t)
	ctx := context.Background()
	rp, _ := e.Svc.Repos.Get(ctx, "apk-hosted")
	e.Want("PUT", "/repo/apk-hosted/a.apk", string(pkg("hello", "1.0-r0", "x86_64", "")), 201)
	e.Want("PUT", "/repo/apk-hosted/b.apk", string(pkg("tool", "1.0-r0", "x86_64", "")), 201)
	e.Want("PUT", "/repo/apk-hosted/c.apk", string(pkg("doc", "1.0-r0", "noarch", "")), 201)

	// Drop hello from the stored x86_64 index, edit tool's description, delete the noarch index.
	a, _ := e.Svc.Assets.Get(ctx, rp.ID, "/x86_64/APKINDEX")
	b, _ := e.Svc.ReadAll(ctx, a)
	var kept []apk.Record
	for _, r := range apk.ParseText(b) {
		if r.Get("P") == "tool" {
			for i := range r {
				if r[i].K == "T" {
					r[i].V = "edited"
				}
			}
			kept = append(kept, r)
		}
	}
	if _, err := e.Svc.Store(ctx, rp, "/x86_64/APKINDEX", "metadata", "text/plain", nil, bytes.NewReader(apk.RenderText(kept))); err != nil {
		t.Fatal(err)
	}
	if err := e.Svc.Assets.Delete(ctx, rp.ID, "/noarch/APKINDEX"); err != nil {
		t.Fatal(err)
	}
	if idx := index(t, e, "apk-hosted", "x86_64"); len(idx) != 1 {
		t.Fatalf("tampered index: %v", idx)
	}

	if log := rebuild(t, e, "apk-hosted"); !strings.Contains(log, "3 packages checked, 2 records added, 0 dropped, 1 indexes created") {
		t.Fatalf("log: %s", log)
	}
	idx := index(t, e, "apk-hosted", "x86_64")
	if len(idx) != 3 || idx["hello-1.0-r0.apk"] == nil || idx["doc-1.0-r0.apk"] == nil || idx["tool-1.0-r0.apk"].Get("T") != "edited" {
		t.Fatalf("rebuilt: %v", idx)
	}
	e.Want("GET", "/repo/apk-hosted/x86_64/hello-1.0-r0.apk", "", 200)

	// A missing index is created with both packages of its architecture.
	if err := e.Svc.Assets.Delete(ctx, rp.ID, "/x86_64/APKINDEX"); err != nil {
		t.Fatal(err)
	}
	if log := rebuild(t, e, "apk-hosted"); !strings.Contains(log, "3 packages checked, 2 records added, 0 dropped, 1 indexes created") {
		t.Fatalf("log: %s", log)
	}
	if idx := index(t, e, "apk-hosted", "x86_64"); len(idx) != 3 || idx["hello-1.0-r0.apk"] == nil || idx["tool-1.0-r0.apk"] == nil {
		t.Fatalf("recreated: %v", idx)
	}

	// A record whose package is gone is dropped.
	if err := e.Svc.Assets.Delete(ctx, rp.ID, "/x86_64/tool-1.0-r0.apk"); err != nil {
		t.Fatal(err)
	}
	if log := rebuild(t, e, "apk-hosted"); !strings.Contains(log, "2 packages checked, 0 records added, 1 dropped, 0 indexes created") {
		t.Fatalf("log: %s", log)
	}
	if idx := index(t, e, "apk-hosted", "x86_64"); len(idx) != 2 || idx["tool-1.0-r0.apk"] != nil {
		t.Fatalf("after drop: %v", idx)
	}

	// A second run leaves the indexes untouched.
	before := map[string]string{}
	for _, p := range []string{"/x86_64/APKINDEX", "/noarch/APKINDEX"} {
		a, _ := e.Svc.Assets.Get(ctx, rp.ID, p)
		before[p] = a.SHA256 + a.LastVerified.String()
	}
	if log := rebuild(t, e, "apk-hosted"); !strings.Contains(log, "0 records added, 0 dropped, 0 indexes created") {
		t.Fatalf("log: %s", log)
	}
	for p, was := range before {
		if a, _ := e.Svc.Assets.Get(ctx, rp.ID, p); a.SHA256+a.LastVerified.String() != was {
			t.Fatalf("a second rebuild rewrote %s", p)
		}
	}
}

func TestRebuildProxy(t *testing.T) {
	e, _ := setup(t)
	index(t, e, "apk-proxy", "x86_64")
	e.Want("GET", "/repo/apk-proxy/x86_64/curl-8.0-r0.apk", "", 200)
	if log := rebuild(t, e, "apk-proxy"); !strings.Contains(log, "dropped 2 derived") { // records and archive of x86_64
		t.Fatalf("log: %s", log)
	}
	if log := rebuild(t, e, "apk-proxy"); !strings.Contains(log, "dropped 0 derived") {
		t.Fatalf("log: %s", log)
	}
	if idx := index(t, e, "apk-proxy", "x86_64"); len(idx) != 2 {
		t.Fatalf("proxy index after rebuild: %v", idx)
	}
	e.Want("GET", "/repo/apk-proxy/x86_64/curl-8.0-r0.apk", "", 200)
	group, _ := e.Svc.Repos.Get(context.Background(), "apk-all")
	if err := apk.Rebuild(context.Background(), e.Svc, group, format.RebuildOptions{}, func(string, ...any) {}); err == nil {
		t.Fatal("group rebuilt")
	}
}

// An index whose blob is gone is recreated from the stored packages; junk
// records (a path no stored file can have) are dropped; the next run writes
// nothing.
func TestRebuildUnreadable(t *testing.T) {
	e, _ := setup(t)
	ctx := context.Background()
	rp, _ := e.Svc.Repos.Get(ctx, "apk-hosted")
	e.Want("PUT", "/repo/apk-hosted/a.apk", string(pkg("hello", "1.0-r0", "x86_64", "")), 201)
	e.Want("PUT", "/repo/apk-hosted/b.apk", string(pkg("tool", "1.0-r0", "x86_64", "")), 201)
	for _, c := range []struct {
		name   string
		want   []string
		break_ func()
	}{
		{"missing blob", []string{"recreating it", "2 records added, 0 dropped, 1 indexes created"}, func() {
			a, _ := e.Svc.Assets.Get(ctx, rp.ID, "/x86_64/APKINDEX")
			in, _ := e.Svc.Blobs.ByID(a.StoreID)
			if err := in.Store.Delete(ctx, a.SHA256); err != nil {
				t.Fatal(err)
			}
		}},
		{"corrupt", []string{"2 records added, 1 dropped"}, func() {
			if _, err := e.Svc.Store(ctx, rp, "/x86_64/APKINDEX", "metadata", "text/plain", nil, strings.NewReader("\x1f\x8b\x08\x00\nP:\xff\x00\nV:1\n\n")); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		c.break_()
		log := rebuild(t, e, "apk-hosted")
		for _, w := range c.want {
			if !strings.Contains(log, w) {
				t.Fatalf("%s: log: %s", c.name, log)
			}
		}
		if idx := index(t, e, "apk-hosted", "x86_64"); len(idx) != 2 || idx["hello-1.0-r0.apk"] == nil || idx["tool-1.0-r0.apk"] == nil {
			t.Fatalf("%s: served: %v", c.name, idx)
		}
		a, _ := e.Svc.Assets.Get(ctx, rp.ID, "/x86_64/APKINDEX")
		if log := rebuild(t, e, "apk-hosted"); !strings.Contains(log, "0 records added, 0 dropped, 0 indexes created") {
			t.Fatalf("%s: second run: %s", c.name, log)
		}
		if again, _ := e.Svc.Assets.Get(ctx, rp.ID, "/x86_64/APKINDEX"); again.SHA256 != a.SHA256 || !again.LastVerified.Equal(a.LastVerified) {
			t.Fatalf("%s: a second rebuild rewrote the index", c.name)
		}
	}
}

// A package whose stored content is gone is skipped and logged; the others
// are listed (spec 051).
func TestRebuildMissingContent(t *testing.T) {
	e, _ := setup(t)
	e.Want("PUT", "/repo/apk-hosted/a.apk", string(pkg("hello", "1.0-r0", "x86_64", "")), 201)
	e.Want("PUT", "/repo/apk-hosted/b.apk", string(pkg("tool", "1.0-r0", "x86_64", "")), 201)
	e.LoseContent(t, "apk-hosted", "tool-", "/x86_64/APKINDEX")
	log := rebuild(t, e, "apk-hosted")
	idx := e.StoredText(t, "apk-hosted", "/x86_64/APKINDEX")
	if !strings.Contains(log, "its stored content is missing") || !strings.Contains(idx, "P:hello") || strings.Contains(idx, "P:tool") {
		t.Fatalf("log: %s\nindex: %s", log, idx)
	}
}

// With a content check, a package whose content is gone counts as not
// stored: its record is dropped and logged; without one it stays (spec 052).
func TestRebuildContentCheck(t *testing.T) {
	e, _ := setup(t)
	ctx := context.Background()
	rp, _ := e.Svc.Repos.Get(ctx, "apk-hosted")
	e.Want("PUT", "/repo/apk-hosted/a.apk", string(pkg("hello", "1.0-r0", "x86_64", "")), 201)
	e.Want("PUT", "/repo/apk-hosted/b.apk", string(pkg("tool", "1.0-r0", "x86_64", "")), 201)
	const lost = "/x86_64/tool-1.0-r0.apk"
	a, _ := e.Svc.Assets.Get(ctx, rp.ID, lost)
	in, _ := e.Svc.Blobs.ByID(a.StoreID)
	if err := in.Store.Delete(ctx, a.SHA256); err != nil {
		t.Fatal(err)
	}

	if log := rebuild(t, e, "apk-hosted"); !strings.Contains(log, "0 records added, 0 dropped, 0 indexes created") {
		t.Fatalf("no check: log: %s", log)
	}
	if idx := index(t, e, "apk-hosted", "x86_64"); len(idx) != 2 || idx["tool-1.0-r0.apk"] == nil {
		t.Fatalf("no check: %v", idx)
	}

	check := format.RebuildOptions{Missing: func(_ context.Context, p string) bool { return p == lost }}
	if log := rebuildWith(t, e, "apk-hosted", check); !strings.Contains(log, "dropped "+lost+": content missing") || !strings.Contains(log, "2 packages checked, 0 records added, 1 dropped, 0 indexes created") {
		t.Fatalf("check: log: %s", log)
	}
	if idx := index(t, e, "apk-hosted", "x86_64"); len(idx) != 1 || idx["hello-1.0-r0.apk"] == nil {
		t.Fatalf("check: %v", idx)
	}

	first, _ := e.Svc.Assets.Get(ctx, rp.ID, "/x86_64/APKINDEX")
	if log := rebuildWith(t, e, "apk-hosted", check); !strings.Contains(log, lost+": content missing") || !strings.Contains(log, "0 records added, 0 dropped, 0 indexes created") {
		t.Fatalf("second check: log: %s", log)
	}
	if second, _ := e.Svc.Assets.Get(ctx, rp.ID, "/x86_64/APKINDEX"); first.SHA256 != second.SHA256 || !first.LastVerified.Equal(second.LastVerified) {
		t.Fatal("a second check rewrote the index")
	}
}
