package helm_test

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"rsg/internal/repository/format"
	"rsg/internal/repository/format/formattest"
	"rsg/internal/repository/format/helm"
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
	if err := helm.Rebuild(ctx, e.Svc, rp, opt, func(f string, a ...any) { fmt.Fprintf(&log, f+"\n", a...) }); err != nil {
		t.Fatal(err)
	}
	return log.String()
}

func TestRebuildHosted(t *testing.T) {
	e, _ := setup(t)
	ctx := context.Background()
	rp, _ := e.Svc.Repos.Get(ctx, "helm-hosted")
	e.Want("PUT", "/repo/helm-hosted/a.tgz", string(chart(t, "app", simple("app", "0.1.0"))), 201)
	e.Want("PUT", "/repo/helm-hosted/b.tgz", string(chart(t, "app", simple("app", "0.2.0"))), 201)

	// Drop 0.1.0 from the stored index and mark 0.2.0 with a field only the index holds.
	a, _ := e.Svc.Assets.Get(ctx, rp.ID, "/index.yaml")
	b, _ := e.Svc.ReadAll(ctx, a)
	idx, err := helm.ParseIndex(b)
	if err != nil {
		t.Fatal(err)
	}
	idx["app"] = idx["app"][:1]
	idx["app"][0].Fields["x-note"] = "kept"
	if idx["app"][0].Version != "0.2.0" {
		t.Fatalf("index order: %v", idx["app"][0].Version)
	}
	b, _ = helm.Render(idx, time.Now())
	if _, err := e.Svc.Store(ctx, rp, "/index.yaml", "metadata", "application/json", nil, bytes.NewReader(b)); err != nil {
		t.Fatal(err)
	}
	if v := versions(readIndex(t, e, "helm-hosted"), "app"); v != "0.2.0" {
		t.Fatalf("tampered index: %s", v)
	}

	if log := rebuild(t, e, "helm-hosted"); !strings.Contains(log, "2 charts checked, 1 entries added, 0 dropped, 0 index created") {
		t.Fatalf("log: %s", log)
	}
	got := readIndex(t, e, "helm-hosted")
	if versions(got, "app") != "0.2.0,0.1.0" || got.Entries["app"][0]["x-note"] != "kept" {
		t.Fatalf("rebuilt: %+v", got.Entries)
	}
	chartAsset, _ := e.Svc.Assets.Get(ctx, rp.ID, "/charts/app/app-0.1.0.tgz")
	if old := got.Entries["app"][1]; old["created"] != chartAsset.CreatedAt.UTC().Format(time.RFC3339) || old["digest"] != chartAsset.SHA256 {
		t.Fatalf("re-added entry: %v", old)
	}
	e.Want("GET", "/repo/helm-hosted/charts/app/app-0.1.0.tgz", "", 200)

	// A missing index is created with both charts.
	if err := e.Svc.Assets.Delete(ctx, rp.ID, "/index.yaml"); err != nil {
		t.Fatal(err)
	}
	if log := rebuild(t, e, "helm-hosted"); !strings.Contains(log, "2 charts checked, 2 entries added, 0 dropped, 1 index created") {
		t.Fatalf("log: %s", log)
	}
	if v := versions(readIndex(t, e, "helm-hosted"), "app"); v != "0.2.0,0.1.0" {
		t.Fatalf("recreated: %s", v)
	}

	// An entry whose chart is gone is dropped.
	if err := e.Svc.Assets.Delete(ctx, rp.ID, "/charts/app/app-0.2.0.tgz"); err != nil {
		t.Fatal(err)
	}
	if log := rebuild(t, e, "helm-hosted"); !strings.Contains(log, "1 charts checked, 0 entries added, 1 dropped, 0 index created") {
		t.Fatalf("log: %s", log)
	}
	if v := versions(readIndex(t, e, "helm-hosted"), "app"); v != "0.1.0" {
		t.Fatalf("after drop: %s", v)
	}

	// A second run leaves the index untouched.
	first, _ := e.Svc.Assets.Get(ctx, rp.ID, "/index.yaml")
	if log := rebuild(t, e, "helm-hosted"); !strings.Contains(log, "0 entries added, 0 dropped, 0 index created") {
		t.Fatalf("log: %s", log)
	}
	second, _ := e.Svc.Assets.Get(ctx, rp.ID, "/index.yaml")
	if first.SHA256 != second.SHA256 || !first.LastVerified.Equal(second.LastVerified) {
		t.Fatal("a second rebuild rewrote the index")
	}
}

func TestRebuildProxy(t *testing.T) {
	e, _ := setup(t)
	readIndex(t, e, "helm-proxy")
	if log := rebuild(t, e, "helm-proxy"); !strings.Contains(log, "dropped 1 parsed") {
		t.Fatalf("log: %s", log)
	}
	if log := rebuild(t, e, "helm-proxy"); !strings.Contains(log, "dropped 0 parsed") {
		t.Fatalf("log: %s", log)
	}
	if v := versions(readIndex(t, e, "helm-proxy"), "web"); v != "1.0.0" {
		t.Fatalf("proxy index after rebuild: %s", v)
	}
	group, _ := e.Svc.Repos.Get(context.Background(), "helm-all")
	if err := helm.Rebuild(context.Background(), e.Svc, group, format.RebuildOptions{}, func(string, ...any) {}); err == nil {
		t.Fatal("group rebuilt")
	}
}

// An index whose blob is gone, or that does not parse, is recreated from the
// stored charts; the next run writes nothing.
func TestRebuildUnreadable(t *testing.T) {
	e, _ := setup(t)
	ctx := context.Background()
	rp, _ := e.Svc.Repos.Get(ctx, "helm-hosted")
	e.Want("PUT", "/repo/helm-hosted/a.tgz", string(chart(t, "app", simple("app", "0.1.0"))), 201)
	e.Want("PUT", "/repo/helm-hosted/b.tgz", string(chart(t, "app", simple("app", "0.2.0"))), 201)
	for _, c := range []struct {
		name   string
		break_ func()
	}{
		{"missing blob", func() {
			a, _ := e.Svc.Assets.Get(ctx, rp.ID, "/index.yaml")
			in, _ := e.Svc.Blobs.ByID(a.StoreID)
			if err := in.Store.Delete(ctx, a.SHA256); err != nil {
				t.Fatal(err)
			}
		}},
		{"corrupt", func() {
			if _, err := e.Svc.Store(ctx, rp, "/index.yaml", "metadata", "application/json", nil, strings.NewReader("entries: [\x00")); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		c.break_()
		if log := rebuild(t, e, "helm-hosted"); !strings.Contains(log, "recreating it") || !strings.Contains(log, "2 entries added, 0 dropped, 1 index created") {
			t.Fatalf("%s: log: %s", c.name, log)
		}
		a, _ := e.Svc.Assets.Get(ctx, rp.ID, "/index.yaml")
		b, err := e.Svc.ReadAll(ctx, a)
		if err != nil {
			t.Fatalf("%s: stored index: %v", c.name, err)
		}
		if idx, err := helm.ParseIndex(b); err != nil || len(idx["app"]) != 2 {
			t.Fatalf("%s: stored index: %v %v", c.name, idx, err)
		}
		if v := versions(readIndex(t, e, "helm-hosted"), "app"); v != "0.2.0,0.1.0" {
			t.Fatalf("%s: served: %s", c.name, v)
		}
		if log := rebuild(t, e, "helm-hosted"); !strings.Contains(log, "0 entries added, 0 dropped, 0 index created") {
			t.Fatalf("%s: second run: %s", c.name, log)
		}
		if again, _ := e.Svc.Assets.Get(ctx, rp.ID, "/index.yaml"); again.SHA256 != a.SHA256 || !again.LastVerified.Equal(a.LastVerified) {
			t.Fatalf("%s: a second rebuild rewrote the index", c.name)
		}
	}
}

// A chart whose stored content is gone is skipped and logged; the others
// are listed (spec 051).
func TestRebuildMissingContent(t *testing.T) {
	e, _ := setup(t)
	e.Want("PUT", "/repo/helm-hosted/a.tgz", string(chart(t, "app", simple("app", "0.1.0"))), 201)
	e.Want("PUT", "/repo/helm-hosted/b.tgz", string(chart(t, "app", simple("app", "0.2.0"))), 201)
	e.LoseContent(t, "helm-hosted", "0.2.0", "/index.yaml")
	log := rebuild(t, e, "helm-hosted")
	idx := e.StoredText(t, "helm-hosted", "/index.yaml")
	if !strings.Contains(log, "its stored content is missing") || !strings.Contains(idx, "0.1.0") || strings.Contains(idx, "0.2.0") {
		t.Fatalf("log: %s\nindex: %s", log, idx)
	}
}

// With a content check, a chart whose content is gone counts as not stored:
// its entry is dropped and logged; without one it stays (spec 052).
func TestRebuildContentCheck(t *testing.T) {
	e, _ := setup(t)
	ctx := context.Background()
	rp, _ := e.Svc.Repos.Get(ctx, "helm-hosted")
	e.Want("PUT", "/repo/helm-hosted/a.tgz", string(chart(t, "app", simple("app", "0.1.0"))), 201)
	e.Want("PUT", "/repo/helm-hosted/b.tgz", string(chart(t, "app", simple("app", "0.2.0"))), 201)
	const lost = "/charts/app/app-0.2.0.tgz"
	a, _ := e.Svc.Assets.Get(ctx, rp.ID, lost)
	in, _ := e.Svc.Blobs.ByID(a.StoreID)
	if err := in.Store.Delete(ctx, a.SHA256); err != nil {
		t.Fatal(err)
	}

	if log := rebuild(t, e, "helm-hosted"); !strings.Contains(log, "0 entries added, 0 dropped, 0 index created") {
		t.Fatalf("no check: log: %s", log)
	}
	if v := versions(readIndex(t, e, "helm-hosted"), "app"); v != "0.2.0,0.1.0" {
		t.Fatalf("no check: %s", v)
	}

	check := format.RebuildOptions{Missing: func(_ context.Context, p string) bool { return p == lost }}
	if log := rebuildWith(t, e, "helm-hosted", check); !strings.Contains(log, "dropped "+lost+": content missing") || !strings.Contains(log, "2 charts checked, 0 entries added, 1 dropped, 0 index created") {
		t.Fatalf("check: log: %s", log)
	}
	if v := versions(readIndex(t, e, "helm-hosted"), "app"); v != "0.1.0" {
		t.Fatalf("check: %s", v)
	}

	first, _ := e.Svc.Assets.Get(ctx, rp.ID, "/index.yaml")
	if log := rebuildWith(t, e, "helm-hosted", check); !strings.Contains(log, lost+": content missing") || !strings.Contains(log, "0 entries added, 0 dropped, 0 index created") {
		t.Fatalf("second check: log: %s", log)
	}
	if second, _ := e.Svc.Assets.Get(ctx, rp.ID, "/index.yaml"); first.SHA256 != second.SHA256 || !first.LastVerified.Equal(second.LastVerified) {
		t.Fatal("a second check rewrote the index")
	}
}
