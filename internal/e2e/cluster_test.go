//go:build e2e

package e2e

import (
	"bytes"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"rsg/internal/e2e/harness"
)

// TestFailover (spec 054): two replicas, one leader. The standby forwards
// with the client's Host; when the leader dies the standby takes over within
// the lease bound with the data intact; a replica restarts as a standby; a
// binary older than the schema never leads.
func TestFailover(t *testing.T) {
	a := harness.Start(t, harness.Options{Cluster: true, PoolMax: 4}) // a small pool: renewals must not queue behind requests
	b := a.Peer(t)
	leads := func(g *harness.Gateway) bool {
		res, err := http.Get(g.URL + "/leaderz")
		if err != nil {
			return false
		}
		res.Body.Close()
		return res.StatusCode == 200
	}
	if !leads(a) || leads(b) {
		t.Fatalf("leaders: a %v, b %v", leads(a), leads(b))
	}

	// Through the standby: writes reach the leader, absolute URLs use the
	// standby's Host (client IPs: cluster unit tests).
	b.Repo(t, map[string]any{"name": "raw-ha", "format": "raw", "type": "hosted", "hosted": map[string]any{"write_policy": "allow_once"}})
	payload := harness.Random(1 << 20)
	if code := b.Put(t, "/repo/raw-ha/f.bin", payload); code != 201 {
		t.Fatalf("upload through the standby: %d", code)
	}
	if code, got := a.Get(t, "/repo/raw-ha/f.bin"); code != 200 || !bytes.Equal(got, payload) {
		t.Fatalf("read on the leader: %d", code)
	}
	res, err := http.Get(b.URL + "/v2/")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if h := res.Header.Get("WWW-Authenticate"); !strings.Contains(h, `realm="`+b.URL+`/auth/token"`) {
		t.Fatalf("realm through the standby: %q", h)
	}

	// Load on a small pool: 32 downloaders through both replicas for 12 s;
	// the leader keeps its lease.
	var wg sync.WaitGroup
	stop := time.Now().Add(12 * time.Second)
	var failed atomic.Int64
	for i := range 32 {
		g := []*harness.Gateway{a, b}[i%2]
		wg.Go(func() {
			for time.Now().Before(stop) {
				res, _ := g.Do(t, "GET", "/repo/raw-ha/f.bin", nil)
				if res.StatusCode != 200 {
					failed.Add(1)
				}
			}
		})
	}
	wg.Wait()
	if failed.Load() > 0 || !leads(a) || strings.Contains(a.Log(), "lease not renewed") {
		t.Fatalf("under load: %d failed downloads, a leads %v\n%s", failed.Load(), leads(a), a.Log())
	}

	// The leader crashes: b leads within the lease (15 s) plus a poll and its startup.
	a.Stop()
	start := time.Now()
	for !leads(b) {
		if time.Since(start) > 35*time.Second {
			t.Fatalf("b not leading after %v\n%s", time.Since(start), b.Log())
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Logf("failover took %v", time.Since(start).Round(100*time.Millisecond))
	if code, got := b.Get(t, "/repo/raw-ha/f.bin"); code != 200 || !bytes.Equal(got, payload) {
		t.Fatalf("read after failover: %d", code)
	}
	if code := b.Put(t, "/repo/raw-ha/f.bin", payload); code != 409 { // allow_once still holds
		t.Fatalf("overwrite after failover: %d", code)
	}

	// a comes back as a standby and forwards to b.
	a.Start()
	if leads(a) {
		t.Fatal("restarted replica leads while b holds the lease")
	}
	if code, _ := a.Get(t, "/repo/raw-ha/f.bin"); code != 200 {
		t.Fatalf("read through the restarted standby: %d", code)
	}

	// A newer schema (as after an upgrade): an older binary refuses to lead,
	// so when b dies nobody leads and requests get 503, not an old binary.
	b.QueryInt(`WITH x AS (INSERT INTO goose_db_version (version_id, is_applied) VALUES (99999, true) RETURNING 1) SELECT count(*) FROM x`)
	b.Stop()
	deadline := time.Now().Add(30 * time.Second)
	for !strings.Contains(a.Log(), "schema is newer than this binary") {
		if time.Now().After(deadline) {
			t.Fatalf("a did not refuse to lead\n%s", a.Log())
		}
		time.Sleep(200 * time.Millisecond)
	}
	if leads(a) {
		t.Fatal("old binary leads on a newer schema")
	}
	if res, _ := a.Do(t, "GET", "/repo/raw-ha/f.bin", nil); res.StatusCode != 503 {
		t.Fatalf("without a leader: %d", res.StatusCode)
	}
}
