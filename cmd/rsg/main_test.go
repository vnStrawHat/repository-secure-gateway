package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rsg/internal/platform/db"
	"rsg/internal/platform/dbtest"
)

// TestRunServesAndStopsCleanly starts the real server against the dev
// Postgres, waits for /readyz, then cancels the context (what SIGINT does)
// and expects a clean exit.
func TestRunServesAndStopsCleanly(t *testing.T) {
	dsn := dbtest.DSN(t) // fresh database: the default blob store row must not leak into the dev DB
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()

	dir := t.TempDir()
	cfg := filepath.Join(dir, "rsg.yaml")
	os.WriteFile(cfg, []byte(fmt.Sprintf(
		"listen: %q\ndata_dir: %q\ndatabase: {dsn: %q}\nsecret_key: MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=\nlog: {format: text, level: warn}\n",
		addr, filepath.Join(dir, "data"), dsn)), 0o600)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- run(ctx, cfg) }()

	// Generous: the full suite runs packages in parallel, each migrating its own fresh database.
	deadline := time.Now().Add(60 * time.Second)
	for {
		resp, err := http.Get("http://" + addr + "/readyz")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == 200 {
				break
			}
		}
		select {
		case err := <-done:
			t.Fatalf("run exited early: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("not ready after 60 s")
		}
		time.Sleep(100 * time.Millisecond)
	}
	// Auth routes are mounted: no credentials and anonymous off -> 401.
	if resp, err := http.Get("http://" + addr + "/api/v1/me"); err != nil || resp.StatusCode != 401 {
		t.Fatalf("/api/v1/me: %v %v", resp, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "data", "initial-admin-password")); err != nil {
		t.Errorf("initial admin password file: %v", err)
	}
	for _, sub := range []string{"tmp", "uploads", "blobs"} {
		if _, err := os.Stat(filepath.Join(dir, "data", sub)); err != nil {
			t.Errorf("data_dir layout: %v", err)
		}
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run returned %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("did not stop within 30 s")
	}
}

// TestClusterHandover (spec 054): two replicas in one process; stopping the
// leader releases the lease, so the standby leads well before it would
// expire.
func TestClusterHandover(t *testing.T) {
	dsn := dbtest.DSN(t)
	dir := t.TempDir()
	type replica struct {
		addr   string
		cancel context.CancelFunc
		done   chan error
	}
	start := func(name string) *replica {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := l.Addr().String()
		l.Close()
		cfg := filepath.Join(dir, name+".yaml")
		os.WriteFile(cfg, []byte(fmt.Sprintf(
			"listen: %q\ndata_dir: %q\ndatabase: {dsn: %q}\nsecret_key: MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=\nlog: {format: text, level: warn}\n"+
				"trusted_proxies: [127.0.0.0/8]\ncluster: {enabled: true, node_name: %s, advertise_url: 'http://%s'}\n",
			addr, filepath.Join(dir, name), dsn, name, addr)), 0o600)
		ctx, cancel := context.WithCancel(context.Background())
		r := &replica{addr: addr, cancel: cancel, done: make(chan error, 1)}
		go func() { r.done <- run(ctx, cfg) }()
		t.Cleanup(func() { cancel(); <-r.done })
		return r
	}
	status := func(r *replica, path string) int {
		res, err := http.Get("http://" + r.addr + path)
		if err != nil {
			return 0
		}
		res.Body.Close()
		return res.StatusCode
	}
	wait := func(what string, ok func() bool, limit time.Duration) time.Duration {
		t.Helper()
		t0 := time.Now()
		for !ok() {
			if time.Since(t0) > limit {
				t.Fatalf("%s: not after %v", what, limit)
			}
			time.Sleep(50 * time.Millisecond)
		}
		return time.Since(t0)
	}

	a := start("a")
	wait("a leads", func() bool { return status(a, "/leaderz") == 200 }, 60*time.Second)
	b := start("b")
	wait("b follows", func() bool { return status(b, "/readyz") == 200 }, 30*time.Second)
	if status(b, "/leaderz") != 503 || status(b, "/api/v1/me") != 401 { // forwarded to a
		t.Fatalf("standby: leaderz %d, me %d", status(b, "/leaderz"), status(b, "/api/v1/me"))
	}

	a.cancel()
	if err := <-a.done; err != nil {
		t.Fatalf("a stopped with %v", err)
	}
	a.done <- nil // for the cleanup
	// The lease moves at once (a lease left to expire would take up to 15 s);
	// measured on the lease, not on b's startup, which a busy machine slows.
	pool, err := db.Open(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	took := wait("b holds the lease", func() bool {
		var holder string
		pool.QueryRow(context.Background(), `SELECT holder FROM cluster_leader WHERE expires_at > now()`).Scan(&holder)
		return strings.HasPrefix(holder, "b/")
	}, 30*time.Second)
	t.Logf("handover took %v", took)
	if took > 8*time.Second {
		t.Fatalf("handover took %v", took)
	}
	wait("b leads", func() bool { return status(b, "/leaderz") == 200 }, 60*time.Second)
}
