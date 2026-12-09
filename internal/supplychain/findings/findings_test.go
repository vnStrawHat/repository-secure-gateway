package findings

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"testing"

	"rsg/internal/platform/db"
	"rsg/internal/platform/dbtest"
	"rsg/internal/repository/repo"
	"rsg/internal/security/audit"
	"rsg/internal/supplychain/intel"
	"rsg/internal/supplychain/policy"
)

const vuln = `{"id":"GHSA-high","modified":"2024-01-01T00:00:00Z","severity":[{"type":"CVSS_V3","score":"CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:N/I:N/A:H"}],
	"affected":[{"package":{"ecosystem":"npm","name":"lodash"},"ranges":[{"type":"SEMVER","events":[{"introduced":"0"},{"fixed":"4.17.21"}]}]}]}`
const mal = `{"id":"MAL-1","modified":"2024-01-01T00:00:00Z","summary":"steals tokens","affected":[{"package":{"ecosystem":"npm","name":"@evil/pkg"},"versions":["1.0.0"]}]}`

func load(t *testing.T, in *intel.Service, records ...string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for i, r := range records {
		w, _ := zw.Create(fmt.Sprintf("%d.json", i))
		io.WriteString(w, r)
	}
	zw.Close()
	if _, err := in.Import(context.Background(), "osv", "npm", &buf, audit.Entry{Actor: "test"}); err != nil {
		t.Fatal(err)
	}
}

func TestReevaluateAndReports(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.Pool(t)
	if _, err := db.EnsurePartitions(ctx, pool); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	in, err := intel.New(ctx, pool, log, func() (*http.Client, error) { return nil, nil }, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	load(t, in, vuln)
	engine, err := policy.NewEngine(ctx, pool, in, repo.NewStore(pool, nil))
	if err != nil {
		t.Fatal(err)
	}
	s := New(pool, log, in, engine)

	var store, repoID, lodash, evil, userID int64
	pool.QueryRow(ctx, `INSERT INTO blob_store (name, type, config) VALUES ('t', 'file', '{}') RETURNING id`).Scan(&store)
	pool.QueryRow(ctx, `INSERT INTO repository (name, format, type, blob_store_id) VALUES ('npm-proxy', 'npm', 'proxy', $1) RETURNING id`, store).Scan(&repoID)
	pool.QueryRow(ctx, `INSERT INTO component (repo_id, name, version) VALUES ($1, 'lodash', '4.17.20') RETURNING id`, repoID).Scan(&lodash)
	pool.QueryRow(ctx, `INSERT INTO component (repo_id, namespace, name, version) VALUES ($1, '@evil', 'pkg', '1.0.0') RETURNING id`, repoID).Scan(&evil)
	pool.QueryRow(ctx, `INSERT INTO users (username, password_hash) VALUES ('dev', 'x') RETURNING id`).Scan(&userID)
	for i := 0; i < 3; i++ {
		if _, err := pool.Exec(ctx, `INSERT INTO download_log (repo_id, component_id, asset_id, user_id, client_ip) VALUES ($1, $2, 1, $3, '10.0.0.7')`, repoID, evil, userID); err != nil {
			t.Fatal(err)
		}
	}
	logf := func(f string, a ...any) { t.Logf(f, a...) }

	if err := s.Reevaluate(ctx, logf); err != nil {
		t.Fatal(err)
	}
	if r, _ := s.RiskSummary(ctx); r.High != 1 || r.Malicious != 0 || r.Components != 1 {
		t.Fatalf("risk before: %+v", r)
	}
	if exp, _ := s.MalwareExposure(ctx); len(exp) != 0 {
		t.Fatalf("exposure before: %+v", exp)
	}

	// New intel flags the downloaded package as malicious.
	load(t, in, vuln, mal)
	if err := s.Reevaluate(ctx, logf); err != nil {
		t.Fatal(err)
	}
	if err := s.Reevaluate(ctx, logf); err != nil { // idempotent: no second alert
		t.Fatal(err)
	}
	alerts, _ := s.Alerts(ctx)
	if len(alerts) != 1 || alerts[0].Title != "Malicious package npm @evil/pkg@1.0.0 in npm-proxy (MAL-1)" {
		t.Fatalf("alerts: %+v", alerts)
	}
	exp, err := s.MalwareExposure(ctx)
	if err != nil || len(exp) != 1 {
		t.Fatalf("exposure: %+v %v", exp, err)
	}
	if e := exp[0]; !e.Quarantined || e.Downloads != 3 || len(e.Downloaders) != 3 || e.Downloaders[0].User != "dev" || e.Summary != "steals tokens" {
		t.Fatalf("exposure row: %+v", e)
	}
	risks, err := s.RepoRisks(ctx)
	if err != nil || len(risks) != 1 || risks[0].Malicious != 1 || risks[0].High != 1 || risks[0].Affected != 2 || risks[0].Components != 2 ||
		len(risks[0].Top) != 2 || risks[0].Top[0].Severity != "MALICIOUS" {
		t.Fatalf("risk overview: %+v %v", risks, err)
	}
	o, err := s.Overview(ctx)
	if err != nil || len(o.Intel) != 10 || o.Risk.Malicious != 1 {
		t.Fatalf("overview: %+v %v", o, err)
	}
	kinds := map[string]int{}
	for _, a := range o.Alerts {
		kinds[a.Kind]++
	}
	if kinds["malicious"] != 1 || kinds["intel"] != 3 { // Maven, PyPI, Go never loaded
		t.Fatalf("overview alerts: %v", kinds)
	}

	if err := s.Ack(ctx, alerts[0].ID, audit.Entry{Actor: "sec"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Ack(ctx, alerts[0].ID, audit.Entry{Actor: "sec"}); err != ErrNotFound {
		t.Fatalf("second ack: %v", err)
	}

	// Withdrawn advisory: the finding goes away.
	load(t, in, mal)
	s.Reevaluate(ctx, logf)
	if r, _ := s.RiskSummary(ctx); r.High != 0 || r.Malicious != 1 {
		t.Fatalf("risk after withdrawal: %+v", r)
	}
	var queued int
	pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE type = 'intel-reevaluate'`).Scan(&queued)
	if queued != 3 { // one per load
		t.Fatalf("queued re-evaluations: %d", queued)
	}

	// Switching npm off stops its evaluation: findings stay as they were
	// until deleted, with their alerts (spec 047).
	if err := in.SetEnabled(ctx, "npm", false, audit.Entry{Actor: "sec"}); err != nil {
		t.Fatal(err)
	}
	load2 := func() { // a load while off is refused; the data stays
		if _, err := in.Import(ctx, "osv", "npm", bytes.NewReader(nil), audit.Entry{Actor: "t"}); err != intel.ErrDisabled {
			t.Fatalf("import while off: %v", err)
		}
	}
	load2()
	s.Reevaluate(ctx, logf)
	if r, _ := s.RiskSummary(ctx); r.Malicious != 1 {
		t.Fatalf("risk with npm off: %+v", r)
	}
	if n, err := s.Forget(ctx, "npm"); err != nil || n != 1 {
		t.Fatalf("forget: %d %v", n, err)
	}
	var alertRows int
	pool.QueryRow(ctx, `SELECT count(*) FROM alert`).Scan(&alertRows)
	if r, _ := s.RiskSummary(ctx); r.Malicious != 0 || r.Components != 0 || alertRows != 0 {
		t.Fatalf("after forget: %+v, %d alerts", r, alertRows)
	}
	s.Reevaluate(ctx, logf) // still off: nothing comes back
	if r, _ := s.RiskSummary(ctx); r.Components != 0 {
		t.Fatalf("re-evaluated while off: %+v", r)
	}
	if err := in.SetEnabled(ctx, "Maven", false, audit.Entry{Actor: "sec"}); err != nil {
		t.Fatal(err)
	}
	o, _ = s.Overview(ctx)
	kinds = map[string]int{}
	for _, a := range o.Alerts {
		kinds[a.Kind]++
	}
	if kinds["intel"] != 2 { // PyPI, Go: Maven is off
		t.Fatalf("overview alerts with Maven off: %v", kinds)
	}
}

// TestOSPackageFindings: apk, apt and yum repositories that name a release
// get findings (spec 044), keyed by source package for apt.
func TestOSPackageFindings(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.Pool(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	in, err := intel.New(ctx, pool, log, func() (*http.Client, error) { return nil, nil }, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("1.json")
	io.WriteString(w, `{"id":"DEBIAN-CVE-2024-1","affected":[{"package":{"ecosystem":"Debian:12","name":"hello"},"ecosystem_specific":{"urgency":"high"},
		"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"},{"fixed":"1.1-1"}]}]}]}`)
	zw.Close()
	if _, err := in.Import(ctx, "osv", "Debian", &buf, audit.Entry{Actor: "t"}); err != nil {
		t.Fatal(err)
	}
	engine, err := policy.NewEngine(ctx, pool, in, repo.NewStore(pool, nil))
	if err != nil {
		t.Fatal(err)
	}
	s := New(pool, log, in, engine)
	var store, deb, plain int64
	pool.QueryRow(ctx, `INSERT INTO blob_store (name, type, config) VALUES ('t', 'file', '{}') RETURNING id`).Scan(&store)
	pool.QueryRow(ctx, `INSERT INTO repository (name, format, type, blob_store_id, config) VALUES ('deb', 'apt', 'proxy', $1, '{"intel": {"ecosystem": "Debian", "release": "12"}}') RETURNING id`, store).Scan(&deb)
	pool.QueryRow(ctx, `INSERT INTO repository (name, format, type, blob_store_id) VALUES ('deb-plain', 'apt', 'proxy', $1) RETURNING id`, store).Scan(&plain)
	for _, id := range []int64{deb, plain} {
		pool.Exec(ctx, `INSERT INTO component (repo_id, namespace, name, version) VALUES ($1, 'hello', 'libhello1', '1.0-1')`, id)
	}
	if err := s.Reevaluate(ctx, func(string, ...any) {}); err != nil {
		t.Fatal(err)
	}
	var n, m int
	pool.QueryRow(ctx, `SELECT count(*) FROM finding WHERE repo_id = $1 AND advisory_id = 'DEBIAN-CVE-2024-1' AND severity = 'HIGH'`, deb).Scan(&n)
	pool.QueryRow(ctx, `SELECT count(*) FROM finding WHERE repo_id = $1`, plain).Scan(&m)
	if n != 1 || m != 0 {
		t.Fatalf("findings: named %d, plain %d", n, m)
	}
	// Off, then deleted: the findings go (spec 047).
	in.SetEnabled(ctx, "Debian", false, audit.Entry{Actor: "t"})
	if k, err := s.Forget(ctx, "Debian"); err != nil || k != 1 {
		t.Fatalf("forget: %d %v", k, err)
	}
}
