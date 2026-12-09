package blob_test

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"rsg/internal/platform/dbtest"
	"rsg/internal/security/audit"
	"rsg/internal/security/secret"
	"rsg/internal/storage/blob"
	"rsg/internal/storage/blob/stores"
)

const key = "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="

func newManager(t *testing.T) (*blob.Manager, *pgxpool.Pool, *blob.Info, string) {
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
	in, ok := m.ByName(blob.DefaultStore)
	if !ok {
		t.Fatal("default store missing")
	}
	// Stand-in for the M4 asset table: same foreign key semantics.
	if _, err := pool.Exec(ctx, `CREATE TABLE ref (store_id BIGINT, sha256 TEXT,
		FOREIGN KEY (store_id, sha256) REFERENCES blob ON DELETE RESTRICT)`); err != nil {
		t.Fatal(err)
	}
	return m, pool, in, tmp
}

// put writes content in its own transaction; ref=true also references it.
func put(t *testing.T, m *blob.Manager, pool *pgxpool.Pool, in *blob.Info, content string, ref bool) string {
	t.Helper()
	ctx := context.Background()
	tw, err := in.Store.Create(ctx)
	if err != nil {
		t.Fatal(err)
	}
	io.WriteString(tw, content)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	sha, _, err := m.Commit(ctx, tx, in.ID, tw)
	if err != nil {
		t.Fatal(err)
	}
	if ref {
		if _, err := tx.Exec(ctx, `INSERT INTO ref VALUES ($1, $2)`, in.ID, sha); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	return sha
}

func age(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `UPDATE blob SET last_touched = now() - interval '2 hours'`); err != nil {
		t.Fatal(err)
	}
}

func exists(t *testing.T, in *blob.Info, sha string) bool {
	ok, err := in.Store.Exists(context.Background(), sha)
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

func nop(string, ...any) {}

func TestDefaultStoreCreatedOnce(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.Pool(t)
	dir := t.TempDir()
	box, _ := secret.New(key)
	for range 2 {
		if _, err := blob.NewManager(ctx, pool, stores.Opener(box, dir), filepath.Join(dir, "blobs"), dir); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	pool.QueryRow(ctx, `SELECT count(*) FROM blob_store`).Scan(&n)
	if n != 1 {
		t.Fatalf("blob_store rows: %d", n)
	}
}

func TestCommitDedupAndGC(t *testing.T) {
	ctx := context.Background()
	m, pool, in, tmp := newManager(t)

	kept := put(t, m, pool, in, "referenced", true)
	gone := put(t, m, pool, in, "orphan", false)
	if again := put(t, m, pool, in, "orphan", false); again != gone {
		t.Fatal("same content, different sha")
	}
	var rows int
	pool.QueryRow(ctx, `SELECT count(*) FROM blob`).Scan(&rows)
	if rows != 2 {
		t.Fatalf("blob rows after dedup: %d", rows)
	}

	// Recently touched: nothing is collected.
	if n, err := m.GC(ctx, time.Hour, nop); err != nil || n != 0 {
		t.Fatalf("fresh GC: %d %v", n, err)
	}
	age(t, pool)
	stale := filepath.Join(tmp, "blob-stale")
	inStore := filepath.Join(filepath.Dir(tmp), "blobs", ".tmp", "blob-stale") // the file store's own temp dir
	for _, p := range []string{stale, inStore} {
		os.WriteFile(p, []byte("x"), 0o600)
		os.Chtimes(p, time.Now().Add(-2*time.Hour), time.Now().Add(-2*time.Hour))
	}

	n, err := m.GC(ctx, time.Hour, nop)
	if err != nil || n != 1 {
		t.Fatalf("GC: deleted %d, err %v", n, err)
	}
	if !exists(t, in, kept) || exists(t, in, gone) {
		t.Fatal("GC kept the orphan or deleted the referenced blob")
	}
	for _, p := range []string{stale, inStore} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("stale temp file not removed: %s", p)
		}
	}

	// Writing the collected content again re-creates the object.
	if put(t, m, pool, in, "orphan", false); !exists(t, in, gone) {
		t.Fatal("re-written blob missing")
	}
}

// A writer holding the blob row (between upsert and its asset insert) must
// make GC skip the blob, even though the row is old.
func TestGCSkipsBlobLockedByWriter(t *testing.T) {
	ctx := context.Background()
	m, pool, in, _ := newManager(t)
	sha := put(t, m, pool, in, "shared", false)
	age(t, pool)

	tw, _ := in.Store.Create(ctx)
	io.WriteString(tw, "shared")
	tx, _ := pool.Begin(ctx)
	defer tx.Rollback(ctx)
	if _, _, err := m.Commit(ctx, tx, in.ID, tw); err != nil {
		t.Fatal(err)
	}
	// Writer has not committed yet; GC runs now.
	if n, err := m.GC(ctx, time.Hour, nop); err != nil || n != 0 {
		t.Fatalf("GC while locked: %d %v", n, err)
	}
	tx.Exec(ctx, `INSERT INTO ref VALUES ($1, $2)`, in.ID, sha)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if !exists(t, in, sha) {
		t.Fatal("object deleted under a writer")
	}
	// Now referenced: GC never deletes it, however old.
	age(t, pool)
	if n, _ := m.GC(ctx, time.Hour, nop); n != 0 || !exists(t, in, sha) {
		t.Fatal("referenced blob collected")
	}
}

func TestUnknownStoreType(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.Pool(t)
	pool.Exec(ctx, `ALTER TABLE blob_store DROP CONSTRAINT blob_store_type_check`)
	pool.Exec(ctx, `INSERT INTO blob_store (name, type, config) VALUES ('x', 'tape', '{}')`)
	box, _ := secret.New(key)
	dir := t.TempDir()
	_, err := blob.NewManager(ctx, pool, stores.Opener(box, dir), dir, dir)
	if err == nil || !strings.Contains(err.Error(), `"x"`) {
		t.Fatalf("expected error naming the store, got %v", err)
	}
}

func TestAddRemoveStore(t *testing.T) {
	ctx := context.Background()
	m, pool, in, _ := newManager(t)
	ev := audit.Entry{Actor: "system", Action: "blobstore.create"}
	cfg, _ := json.Marshal(map[string]string{"path": filepath.Join(t.TempDir(), "s2")})
	s2, err := m.Add(ctx, "second", "file", cfg, ev)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Add(ctx, "second", "file", cfg, ev); err != blob.ErrExists {
		t.Fatalf("duplicate: %v", err)
	}
	if _, err := m.Add(ctx, "bad", "tape", []byte(`{}`), ev); err == nil {
		t.Fatal("unknown type accepted")
	}
	if got, ok := m.ByName("second"); !ok || got.ID != s2.ID || len(m.All()) != 2 {
		t.Fatal("added store not visible")
	}
	put(t, m, pool, in, "keeps the default store busy", false)
	ev.Action = "blobstore.delete"
	if err := m.Remove(ctx, blob.DefaultStore, ev); err != blob.ErrInUse {
		t.Fatalf("remove store with blobs: %v", err)
	}
	if err := m.Remove(ctx, "second", ev); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.ByName("second"); ok {
		t.Fatal("removed store still visible")
	}
	var n int
	pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE target_type = 'blob_store'`).Scan(&n)
	if n != 2 {
		t.Fatalf("audit rows: %d", n)
	}
}
