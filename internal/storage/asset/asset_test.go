package asset_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"rsg/internal/platform/dbtest"
	"rsg/internal/security/secret"
	"rsg/internal/storage/asset"
	"rsg/internal/storage/blob"
	"rsg/internal/storage/blob/stores"
)

const key = "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="

type env struct {
	s      *asset.Store
	m      *blob.Manager
	pool   *pgxpool.Pool
	in     *blob.Info
	repoID int64
	tmp    string
}

func setup(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	pool := dbtest.Pool(t)
	dir := t.TempDir()
	tmp := filepath.Join(dir, "tmp")
	os.MkdirAll(tmp, 0o750)
	box, _ := secret.New(key)
	m, err := blob.NewManager(ctx, pool, stores.Opener(box, tmp), filepath.Join(dir, "blobs"), tmp)
	if err != nil {
		t.Fatal(err)
	}
	in, _ := m.ByName(blob.DefaultStore)
	e := &env{s: asset.NewStore(pool, m), m: m, pool: pool, in: in, tmp: tmp}
	if err := pool.QueryRow(ctx, `INSERT INTO repository (name, format, type, blob_store_id)
		VALUES ('r1', 'maven', 'hosted', $1) RETURNING id`, in.ID).Scan(&e.repoID); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *env) put(t *testing.T, repoID, storeID int64, path, kind, content string, c *asset.Coord) (*asset.Asset, error) {
	t.Helper()
	tw, err := e.in.Store.Create(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	io.WriteString(tw, content)
	return e.s.Put(context.Background(), repoID, storeID, path, kind, "text/plain", c, tw)
}

func (e *env) mustPut(t *testing.T, path, kind, content string, c *asset.Coord) *asset.Asset {
	t.Helper()
	a, err := e.put(t, e.repoID, e.in.ID, path, kind, content, c)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func (e *env) count(t *testing.T, q string, args ...any) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (e *env) read(t *testing.T, a *asset.Asset) string {
	t.Helper()
	r, err := e.s.Open(context.Background(), a)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

var coord = &asset.Coord{Namespace: "g", Name: "a", Version: "1"}

func TestPutGetOpenOverwrite(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	a := e.mustPut(t, "g/a/1/a-1.jar", "artifact", "v1", coord)
	if a.ComponentID == nil || a.Size != 2 || a.Kind != "artifact" || a.ContentType != "text/plain" {
		t.Fatalf("put: %+v", a)
	}
	if n := e.count(t, `SELECT count(*) FROM component WHERE repo_id = $1 AND name = 'a'`, e.repoID); n != 1 {
		t.Fatalf("components: %d", n)
	}
	g, err := e.s.Get(ctx, e.repoID, a.Path)
	if err != nil || g.ID != a.ID || g.SHA256 != a.SHA256 {
		t.Fatalf("get: %+v %v", g, err)
	}
	if got := e.read(t, g); got != "v1" {
		t.Fatalf("open: %q", got)
	}

	b := e.mustPut(t, a.Path, "artifact", "v2", coord)
	if b.ID != a.ID || b.SHA256 == a.SHA256 || *b.ComponentID != *a.ComponentID || e.read(t, b) != "v2" {
		t.Fatalf("overwrite: %+v", b)
	}
	if n := e.count(t, `SELECT count(*) FROM asset`); n != 1 {
		t.Fatalf("assets after overwrite: %d", n)
	}
	if n := e.count(t, `SELECT count(*) FROM blob`); n != 2 {
		t.Fatalf("blobs after overwrite (old one stays for GC): %d", n)
	}

	if _, err := e.s.Get(ctx, e.repoID, "nope"); !errors.Is(err, asset.ErrNotFound) {
		t.Fatalf("get missing: %v", err)
	}
	if err := e.s.MarkVerified(ctx, a, `"e1"`, "Mon, 02 Jan 2006 15:04:05 GMT"); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.s.Get(ctx, a.RepoID, a.Path); got.UpstreamETag != `"e1"` || got.UpstreamModified == "" {
		t.Fatalf("validators: %+v", got)
	}
	if got := e.mustPut(t, a.Path, "artifact", "changed", coord); got.UpstreamETag != "" { // new content: old validators go
		t.Fatalf("validators kept after overwrite: %+v", got)
	}
}

func TestDedupAndMetadata(t *testing.T) {
	e := setup(t)
	a := e.mustPut(t, "x/one", "artifact", "same", coord)
	b := e.mustPut(t, "x/two", "artifact", "same", coord)
	if a.SHA256 != b.SHA256 || e.count(t, `SELECT count(*) FROM blob`) != 1 {
		t.Fatal("same content not deduplicated")
	}
	m := e.mustPut(t, "x/maven-metadata.xml", "metadata", "<m/>", nil)
	if m.ComponentID != nil {
		t.Fatalf("metadata has component %d", *m.ComponentID)
	}
}

func TestDelete(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	e.mustPut(t, "a/1", "artifact", "x", coord)
	e.mustPut(t, "a/2", "artifact", "y", coord)
	other := &asset.Coord{Name: "b", Version: "1"}
	e.mustPut(t, "b/1", "artifact", "z", other)

	if err := e.s.Delete(ctx, e.repoID, "a/1"); err != nil {
		t.Fatal(err)
	}
	if n := e.count(t, `SELECT count(*) FROM component WHERE name = 'a'`); n != 1 {
		t.Fatal("component with a remaining asset was deleted")
	}
	if err := e.s.Delete(ctx, e.repoID, "b/1"); err != nil {
		t.Fatal(err)
	}
	if n := e.count(t, `SELECT count(*) FROM component WHERE name = 'b'`); n != 0 {
		t.Fatal("orphaned component kept")
	}
	if _, err := e.s.Get(ctx, e.repoID, "b/1"); !errors.Is(err, asset.ErrNotFound) {
		t.Fatalf("deleted asset still there: %v", err)
	}
	if err := e.s.Delete(ctx, e.repoID, "b/1"); !errors.Is(err, asset.ErrNotFound) {
		t.Fatalf("delete missing: %v", err)
	}
}

func TestRecordDownload(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	a := e.mustPut(t, "a/1", "artifact", "x", coord)
	uid := int64(7)
	if err := e.s.RecordDownload(ctx, a, &uid, "10.0.0.1"); err != nil {
		t.Fatal(err)
	}
	if n := e.count(t, `SELECT count(*) FROM download_log WHERE repo_id = $1 AND component_id = $2
		AND asset_id = $3 AND user_id = 7 AND client_ip = '10.0.0.1'`, e.repoID, *a.ComponentID, a.ID); n != 1 {
		t.Fatalf("download_log rows: %d", n)
	}
	g, _ := e.s.Get(ctx, e.repoID, a.Path)
	if g.LastDownloaded == nil {
		t.Fatal("last_downloaded not set")
	}
}

func TestPutFailureRollsBack(t *testing.T) {
	e := setup(t)
	// Unknown repository: the asset insert fails after the blob commit.
	if _, err := e.put(t, e.repoID+100, e.in.ID, "a/1", "artifact", "x", coord); err == nil {
		t.Fatal("put into a missing repository succeeded")
	}
	// Unknown store: the blob insert fails before the store commit, so
	// Abort must remove the temp copy.
	if _, err := e.put(t, e.repoID, e.in.ID+100, "a/1", "artifact", "y", coord); err == nil {
		t.Fatal("put into a missing store succeeded")
	}
	for _, tbl := range []string{"blob", "component", "asset"} {
		if n := e.count(t, `SELECT count(*) FROM `+tbl); n != 0 {
			t.Errorf("%s rows after failed puts: %d", tbl, n)
		}
	}
	if left, _ := os.ReadDir(e.tmp); len(left) != 0 {
		t.Fatalf("temp files left: %d", len(left))
	}
}

func TestGCAfterDelete(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	gone := e.mustPut(t, "a/1", "artifact", "gone", coord)
	kept := e.mustPut(t, "a/2", "artifact", "kept", coord)
	if err := e.s.Delete(ctx, e.repoID, gone.Path); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `UPDATE blob SET last_touched = now() - interval '2 hours'`); err != nil {
		t.Fatal(err)
	}
	n, err := e.m.GC(ctx, time.Hour, func(string, ...any) {})
	if err != nil || n != 1 {
		t.Fatalf("GC: deleted %d, err %v", n, err)
	}
	if ok, _ := e.in.Store.Exists(ctx, gone.SHA256); ok {
		t.Fatal("unreferenced blob kept")
	}
	if e.read(t, kept) != "kept" {
		t.Fatal("referenced blob lost")
	}
}
