package intel

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"os"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"rsg/internal/platform/dbtest"
	"rsg/internal/security/audit"
)

// TestRealLoad loads real OSV files (OSV_REAL=<dir with *.zip>) and reports
// time, peak heap, table size and key-set time (spec 046). Not in the suite.
func TestRealLoad(t *testing.T) {
	dir := os.Getenv("OSV_REAL")
	if dir == "" {
		t.Skip()
	}
	ctx := context.Background()
	pool := dbtest.Pool(t)
	s, err := New(ctx, pool, slog.New(slog.NewTextHandler(io.Discard, nil)), func() (*http.Client, error) { return nil, nil }, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, z := range [][2]string{{"Red Hat", "Red_Hat.zip"}, {"Ubuntu", "Ubuntu.zip"}} {
		var peak atomic.Uint64
		done := make(chan struct{})
		go func() {
			var m runtime.MemStats
			for {
				select {
				case <-done:
					return
				case <-time.After(200 * time.Millisecond):
					runtime.ReadMemStats(&m)
					if m.HeapAlloc > peak.Load() {
						peak.Store(m.HeapAlloc)
					}
				}
			}
		}()
		f, err := os.Open(dir + "/" + z[1])
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		snap, err := s.Import(ctx, "osv", z[0], f, audit.Entry{Actor: "t"})
		f.Close()
		close(done)
		took := time.Since(start)
		var rows int64
		var size string
		pool.QueryRow(ctx, `SELECT count(*) FROM advisory_affected WHERE ecosystem = $1`, z[0]).Scan(&rows)
		pool.QueryRow(ctx, `SELECT pg_size_pretty(pg_total_relation_size('advisory_affected'))`).Scan(&size)
		start = time.Now()
		keys, kerr := s.keysOf(ctx, z[0], s.gen)
		t.Logf("%s: %+v %v in %s; peak heap %d MB; %d affected rows; advisory_affected now %s; key set %d keys in %s %v",
			z[0], snap, err, took.Round(time.Second), peak.Load()>>20, rows, size, len(keys), time.Since(start).Round(time.Millisecond), kerr)
	}
	start := time.Now()
	m, err := s.Lookup(ctx, "Ubuntu", "24.04:LTS/openssl", "3.0.13-0ubuntu3")
	t.Logf("lookup openssl 3.0.13-0ubuntu3 on 24.04: %d advisories in %s %v", len(m), time.Since(start).Round(time.Millisecond), err)
	start = time.Now()
	m, err = s.Lookup(ctx, "Red Hat", "enterprise_linux:9/openssl-libs", "1:3.0.1-41.el9_0")
	t.Logf("lookup openssl-libs 3.0.1-41.el9_0 on RHEL 9: %d advisories in %s %v", len(m), time.Since(start).Round(time.Millisecond), err)
}
