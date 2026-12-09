package intel

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"rsg/internal/platform/dbtest"
	"rsg/internal/security/audit"
)

func svcRecord(id, modified, pkg, introduced, fixed string) string {
	return fmt.Sprintf(`{"schema_version":"1.6.0","id":%q,"modified":%q,"published":"2024-01-01T00:00:00Z","aliases":["CVE-2024-0001"],
		"summary":"test advisory","severity":[{"type":"CVSS_V3","score":"CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H"}],
		"affected":[{"package":{"ecosystem":"npm","name":%q},"ranges":[{"type":"SEMVER","events":[{"introduced":%q},{"fixed":%q}]}]}]}`,
		id, modified, pkg, introduced, fixed)
}

const malRecord = `{"id":"MAL-2024-1","modified":"2024-02-01T00:00:00Z","summary":"malicious code in evil-pkg",
	"affected":[{"package":{"ecosystem":"npm","name":"evil-pkg"},"versions":["1.0.0","1.0.1"]}]}`

func zipOf(t *testing.T, records ...string) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for i, r := range records {
		w, _ := zw.Create(fmt.Sprintf("rec-%d.json", i))
		io.WriteString(w, r)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func newService(t *testing.T, hc *http.Client) *Service {
	t.Helper()
	tmp := t.TempDir()
	s, err := New(context.Background(), dbtest.Pool(t), slog.New(slog.NewTextHandler(io.Discard, nil)),
		func() (*http.Client, error) { return hc, nil }, tmp)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (s *Service) status(t *testing.T, eco string) EcosystemStatus {
	t.Helper()
	srcs, err := s.Sources(context.Background())
	if err != nil || len(srcs) != 1 {
		t.Fatalf("sources: %v %v", srcs, err)
	}
	for _, e := range srcs[0].Ecosystems {
		if e.Ecosystem == eco {
			return e
		}
	}
	t.Fatalf("no %s", eco)
	return EcosystemStatus{}
}

func TestImportLookupReload(t *testing.T) {
	ctx := context.Background()
	s := newService(t, nil)
	if st := s.status(t, "npm"); st.Status != "never" {
		t.Fatalf("status: %+v", st)
	}
	v1 := zipOf(t, svcRecord("GHSA-aaaa", "2024-01-02T00:00:00.123456789Z", "lodash", "0", "4.17.21"), malRecord,
		`{"id":"GHSA-gone","modified":"2024-01-01T00:00:00Z","affected":[{"package":{"ecosystem":"npm","name":"x"},"versions":["1.0.0"]}]}`,
		`{"id":"GHSA-other","affected":[{"package":{"ecosystem":"PyPI","name":"x"},"versions":["1"]}]}`,
		`not json`)
	snap, err := s.Import(ctx, "osv", "npm", bytes.NewReader(v1), audit.Entry{Actor: "admin"})
	if err != nil || snap.Records != 3 || snap.Added != 3 {
		t.Fatalf("first import: %+v %v", snap, err)
	}
	if !s.loaded["npm"] || s.loaded["PyPI"] {
		t.Fatal("loaded after load")
	}
	m, err := s.Lookup(ctx, "npm", "lodash", "4.17.20")
	if err != nil || len(m) != 1 || m[0].ID != "GHSA-aaaa" || m[0].Severity != "CRITICAL" || !m[0].HasFix || m[0].CVSS == nil || *m[0].CVSS != 9.8 {
		t.Fatalf("lookup vulnerable: %+v %v", m, err)
	}
	if m, _ := s.Lookup(ctx, "npm", "lodash", "4.17.21"); len(m) != 0 {
		t.Fatalf("lookup fixed: %+v", m)
	}
	if m, _ := s.Lookup(ctx, "npm", "evil-pkg", "1.0.1"); len(m) != 1 || m[0].Kind != "malicious" || m[0].HasFix {
		t.Fatalf("lookup malicious: %+v", m)
	}
	if st := s.status(t, "npm"); st.Status != "fresh" || st.Records != 3 {
		t.Fatalf("status: %+v", st)
	}

	// Same file: nothing changes. Then one updated, one removed, one added.
	if snap, err := s.Import(ctx, "osv", "npm", bytes.NewReader(v1), audit.Entry{Actor: "admin"}); err != nil || snap.Added+snap.Updated+snap.Removed != 0 {
		t.Fatalf("same import: %+v %v", snap, err)
	}
	v2 := zipOf(t, svcRecord("GHSA-aaaa", "2024-03-01T00:00:00Z", "lodash", "0", "4.17.22"), malRecord,
		svcRecord("GHSA-bbbb", "2024-03-01T00:00:00Z", "left-pad", "1.0.0", "1.3.0"))
	snap, err = s.Import(ctx, "osv", "npm", bytes.NewReader(v2), audit.Entry{Actor: "admin"})
	if err != nil || snap.Added != 1 || snap.Updated != 1 || snap.Removed != 1 {
		t.Fatalf("second import: %+v %v", snap, err)
	}
	if m, _ := s.Lookup(ctx, "npm", "lodash", "4.17.21"); len(m) != 1 { // cache was dropped by the load
		t.Fatalf("lookup after update: %+v", m)
	}

	// A bad file fails, is recorded, and keeps the data.
	if _, err := s.Import(ctx, "osv", "npm", strings.NewReader("not a zip"), audit.Entry{Actor: "admin"}); err == nil {
		t.Fatal("bad zip loaded")
	}
	if st := s.status(t, "npm"); st.Status != "failed" || st.Error == "" {
		t.Fatalf("status after failure: %+v", st)
	}
	if m, _ := s.Lookup(ctx, "npm", "left-pad", "1.2.0"); len(m) != 1 {
		t.Fatalf("data lost after failed load: %+v", m)
	}
	var n int
	s.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'intel.import'`).Scan(&n)
	if n != 4 {
		t.Fatalf("audit rows: %d", n)
	}
	// A restart reads what is loaded back.
	if s3, _ := New(ctx, s.pool, s.log, s.client, s.tmpDir); !s3.loaded["npm"] {
		t.Fatal("loaded after restart")
	}
}

func TestSyncAndSourceUpdate(t *testing.T) {
	ctx := context.Background()
	body := zipOf(t, malRecord)
	var hits int
	asked := map[string]bool{}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		asked[r.URL.Path] = true
		if r.URL.Path != "/osv/npm/all.zip" {
			http.NotFound(w, r)
			return
		}
		w.Write(body)
	}))
	defer up.Close()
	s := newService(t, up.Client())
	ev := audit.Entry{Actor: "admin"}
	if err := s.UpdateSource(ctx, "osv", SourceUpdate{Mode: "online", Schedule: "nope", BaseURL: "ftp://x"}, ev); err == nil {
		t.Fatal("bad update accepted")
	}
	if err := s.UpdateSource(ctx, "osv", SourceUpdate{Mode: "import", Schedule: "0 5 * * *", BaseURL: up.URL + "/osv/"}, ev); err != nil {
		t.Fatal(err)
	}
	var enabled bool
	var schedule string
	s.pool.QueryRow(ctx, `SELECT enabled, schedule FROM task WHERE name = 'intel-sync:osv'`).Scan(&enabled, &schedule)
	if enabled || schedule != "0 5 * * *" {
		t.Fatalf("task: %v %s", enabled, schedule)
	}
	logf := func(f string, a ...any) { t.Logf(f, a...) }
	if err := s.Sync(ctx, SyncPayload{Source: "osv", Ecosystem: "npm"}, logf); err != nil {
		t.Fatal(err)
	}
	if err := s.Sync(ctx, SyncPayload{Source: "osv", Ecosystem: "npm"}, logf); err != nil { // unchanged: skipped
		t.Fatal(err)
	}
	var snaps int
	s.pool.QueryRow(ctx, `SELECT count(*) FROM intel_snapshot WHERE ecosystem = 'npm'`).Scan(&snaps)
	if snaps != 1 || !s.loaded["npm"] {
		t.Fatalf("snapshots: %d", snaps)
	}
	if err := s.Sync(ctx, SyncPayload{Source: "osv"}, logf); err == nil { // other ecosystems 404
		t.Fatal("missing files not reported")
	}
	if st := s.status(t, "Maven"); st.Status != "failed" {
		t.Fatalf("maven: %+v", st)
	}
	// Distributions load only when a repository names them (spec 046).
	if asked["/osv/Ubuntu/all.zip"] || asked["/osv/Debian/all.zip"] {
		t.Fatalf("unnamed distributions fetched: %v", asked)
	}
	s.pool.Exec(ctx, `INSERT INTO repository (name, format, type, config) VALUES ('u', 'apt', 'group', '{"intel": {"ecosystem": "Ubuntu", "release": "24.04:LTS"}}')`)
	s.Sync(ctx, SyncPayload{Source: "osv"}, logf)
	if !asked["/osv/Ubuntu/all.zip"] || asked["/osv/Debian/all.zip"] {
		t.Fatalf("named distribution: %v", asked)
	}
	var queued int
	countQueued := func() int {
		s.pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE type = 'intel-sync' AND payload->>'ecosystem' = 'Ubuntu'`).Scan(&queued)
		return queued
	}
	before := countQueued()
	if err := s.EnsureLoaded(ctx, "Ubuntu"); err != nil || countQueued() != before { // import mode: nothing to download
		t.Fatalf("ensure loaded in import mode: %v %d", err, queued)
	}
	s.UpdateSource(ctx, "osv", SourceUpdate{Mode: "online", Schedule: "0 5 * * *", BaseURL: up.URL + "/osv/"}, ev)
	if err := s.EnsureLoaded(ctx, "Ubuntu"); err != nil || countQueued() != before+1 {
		t.Fatalf("ensure loaded: %v %d", err, queued)
	}
	if err := s.RequestSync(ctx, "osv", "Cargo"); err != ErrNotEcosystem {
		t.Fatalf("request sync: %v", err)
	}
	if err := s.RequestSync(ctx, "osv", ""); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(s.tmpDir)
	if len(entries) != 0 {
		t.Fatalf("temp files left: %v", entries)
	}
}

// TestSwitchAndPurge: a switched-off ecosystem keeps matching its loaded
// data, refuses imports and syncs, survives a restart;
// once its data is deleted it matches nothing (spec 047).
func TestSwitchAndPurge(t *testing.T) {
	ctx := context.Background()
	s := newService(t, nil)
	ev := audit.Entry{Actor: "admin"}
	if _, err := s.Import(ctx, "osv", "npm", bytes.NewReader(zipOf(t, svcRecord("GHSA-aaaa", "2024-01-02T00:00:00Z", "lodash", "0", "4.17.21"))), ev); err != nil {
		t.Fatal(err)
	}
	if err := s.Purge(ctx, "npm", ev); err != ErrEnabled {
		t.Fatalf("purge while on: %v", err)
	}
	if err := s.SetEnabled(ctx, "Cargo", false, ev); err != ErrNotEcosystem {
		t.Fatalf("unknown: %v", err)
	}
	for _, eco := range []string{"npm", "PyPI"} {
		if err := s.SetEnabled(ctx, eco, false, ev); err != nil {
			t.Fatal(err)
		}
	}
	if m, err := s.Lookup(ctx, "npm", "lodash", "4.17.20"); err != nil || len(m) != 1 {
		t.Fatalf("lookup while off: %+v %v", m, err)
	}
	if _, err := s.Import(ctx, "osv", "npm", bytes.NewReader(zipOf(t, malRecord)), ev); err != ErrDisabled {
		t.Fatalf("import while off: %v", err)
	}
	if err := s.RequestSync(ctx, "osv", "npm"); err != ErrDisabled {
		t.Fatalf("sync while off: %v", err)
	}
	if st := s.status(t, "npm"); st.Status != "disabled" || st.Enabled || st.Records != 1 {
		t.Fatalf("status while off: %+v", st)
	}
	if s2, _ := New(ctx, s.pool, s.log, s.client, s.tmpDir); s2.Enabled("npm") {
		t.Fatal("switch lost on restart")
	}
	if err := s.Purge(ctx, "npm", ev); err != nil {
		t.Fatal(err)
	}
	if m, err := s.Lookup(ctx, "npm", "lodash", "4.17.20"); err != nil || len(m) != 0 {
		t.Fatalf("lookup after purge: %+v %v", m, err)
	}
	var rows, jobs, audits int
	s.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM advisory WHERE ecosystem = 'npm') + (SELECT count(*) FROM advisory_affected WHERE ecosystem = 'npm')
		+ (SELECT count(*) FROM intel_snapshot WHERE ecosystem = 'npm')`).Scan(&rows)
	s.pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE type = 'intel-reevaluate'`).Scan(&jobs)
	s.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action LIKE 'intel.ecosystem.%'`).Scan(&audits)
	if rows != 0 || jobs != 1 || audits != 3 { // re-evaluation: the import's only; off is not evaluated
		t.Fatalf("after purge: rows %d, re-evaluations %d, audit %d", rows, jobs, audits)
	}
	// Back on with no data: its first load is queued (online source).
	if err := s.SetEnabled(ctx, "npm", true, ev); err != nil {
		t.Fatal(err)
	}
	var queued int
	s.pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE type = 'intel-sync' AND payload->>'ecosystem' = 'npm'`).Scan(&queued)
	s.pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE type = 'intel-reevaluate'`).Scan(&jobs)
	if queued != 1 || jobs != 2 || s.loaded["npm"] || s.status(t, "npm").Status != "never" {
		t.Fatalf("back on: %d syncs, %d re-evaluations queued", queued, jobs)
	}
	// A distribution no repository names is not downloaded when switched on.
	s.SetEnabled(ctx, "Ubuntu", false, ev)
	s.SetEnabled(ctx, "Ubuntu", true, ev)
	s.pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE type = 'intel-sync' AND payload->>'ecosystem' = 'Ubuntu'`).Scan(&queued)
	if queued != 0 {
		t.Fatalf("unnamed distribution queued: %d", queued)
	}
}
