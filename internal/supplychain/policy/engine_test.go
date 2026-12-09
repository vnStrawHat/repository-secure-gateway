package policy

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"testing"
	"time"

	"rsg/internal/platform/dbtest"
	"rsg/internal/repository/repo"
	"rsg/internal/security/audit"
	"rsg/internal/storage/asset"
	"rsg/internal/supplychain/intel"
)

func record(id, vector, pkg, fixed string) string {
	events := `{"introduced":"0"}`
	if fixed != "" {
		events += fmt.Sprintf(`,{"fixed":%q}`, fixed)
	}
	return fmt.Sprintf(`{"id":%q,"modified":"2024-01-01T00:00:00Z","severity":[{"type":"CVSS_V3","score":%q}],
		"affected":[{"package":{"ecosystem":"npm","name":%q},"ranges":[{"type":"SEMVER","events":[%s]}]}]}`, id, vector, pkg, events)
}

func setupEngine(t *testing.T) (*Engine, context.Context) {
	t.Helper()
	ctx := context.Background()
	pool := dbtest.Pool(t)
	in, err := intel.New(ctx, pool, slog.New(slog.NewTextHandler(io.Discard, nil)), func() (*http.Client, error) { return nil, nil }, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for i, r := range []string{
		record("GHSA-high", "CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:N/I:N/A:H", "lodash", "4.17.21"), // 7.5 HIGH
		record("GHSA-low", "CVSS:3.1/AV:N/AC:H/PR:N/UI:R/S:U/C:L/I:N/A:N", "lodash", ""),         // 3.1 LOW, no fix
		`{"id":"MAL-1","modified":"2024-01-01T00:00:00Z","affected":[{"package":{"ecosystem":"npm","name":"evil-pkg"},"versions":["1.0.0"]}]}`,
	} {
		w, _ := zw.Create(fmt.Sprintf("%d.json", i))
		io.WriteString(w, r)
	}
	zw.Close()
	if _, err := in.Import(ctx, "osv", "npm", &buf, audit.Entry{Actor: "test"}); err != nil {
		t.Fatal(err)
	}
	var store int64
	if err := pool.QueryRow(ctx, `INSERT INTO blob_store (name, type, config) VALUES ('t', 'file', '{}') RETURNING id`).Scan(&store); err != nil {
		t.Fatal(err)
	}
	for _, r := range []string{"npm-a", "npm-b"} {
		if _, err := pool.Exec(ctx, `INSERT INTO repository (name, format, type, blob_store_id) VALUES ($1, 'npm', 'proxy', $2)`, r, store); err != nil {
			t.Fatal(err)
		}
	}
	pool.Exec(ctx, `INSERT INTO repository (name, format, type) VALUES ('npm-g', 'npm', 'group')`)
	e, err := NewEngine(ctx, pool, in, repo.NewStore(pool, nil))
	if err != nil {
		t.Fatal(err)
	}
	return e, ctx
}

func (e *Engine) want(t *testing.T, repo, name, version, action string, reasons ...string) {
	t.Helper()
	d, err := e.Check(context.Background(), Target{RepoName: repo, Format: "npm"}, asset.Coord{Name: name, Version: version})
	if err != nil || d.Action != action || (reasons != nil && !slices.Equal(d.Reasons, reasons)) {
		t.Fatalf("%s %s@%s: %+v %v, want %s %v", repo, name, version, d, err, action, reasons)
	}
}

func ptr[T any](v T) *T { return &v }

func TestEngine(t *testing.T) {
	e, ctx := setupEngine(t)
	ev := audit.Entry{Actor: "sec"}
	// Out of the box only malicious packages are blocked.
	e.want(t, "npm-a", "lodash", "4.17.20", Allow)
	e.want(t, "npm-a", "evil-pkg", "1.0.0", Block, "MAL-1: malicious package")
	e.want(t, "npm-a", "evil-pkg", "1.0.1", Allow)

	if _, err := e.SaveRule(ctx, 0, Rule{Name: "x", Action: Block}, ev); !errors.As(err, new(*ValidationError)) {
		t.Fatalf("rule without threshold: %v", err)
	}
	if _, err := e.SaveRule(ctx, 0, Rule{Name: "block-high", MinSeverity: ptr("HIGH"), Action: Block, Enabled: true}, ev); err != nil {
		t.Fatal(err)
	}
	if _, err := e.SaveRule(ctx, 0, Rule{Name: "block-high", MinSeverity: ptr("LOW"), Action: Warn, Enabled: true}, ev); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("duplicate: %v", err)
	}
	warn, err := e.SaveRule(ctx, 0, Rule{Name: "warn-unfixed", Repository: ptr("npm-a"), MinCVSS: ptr(3.0), Fix: "none", Action: Warn, Enabled: true}, ev)
	if err != nil || warn.Repository == nil || *warn.Repository != "npm-a" {
		t.Fatalf("repo rule: %+v %v", warn, err)
	}
	e.want(t, "npm-a", "lodash", "4.17.20", Block, "GHSA-high (HIGH): rule block-high", "GHSA-low (LOW): rule warn-unfixed")
	e.want(t, "npm-a", "lodash", "4.17.21", Warn, "GHSA-low (LOW): rule warn-unfixed")
	e.want(t, "npm-b", "lodash", "4.17.21", Allow)

	// Exceptions: per advisory and repository; malicious only through one.
	if _, err := e.CreateException(ctx, Exception{Repository: ptr("npm-a"), Format: "npm", Package: "lodash", Versions: "<4.17.21", AdvisoryID: "GHSA-high", Reason: "patched locally"}, ev); err != nil {
		t.Fatal(err)
	}
	e.want(t, "npm-a", "lodash", "4.17.20", Warn, "GHSA-low (LOW): rule warn-unfixed")
	e.want(t, "npm-b", "lodash", "4.17.20", Block, "GHSA-high (HIGH): rule block-high")
	mal, err := e.CreateException(ctx, Exception{Format: "npm", Package: "evil-*", Reason: "false positive", ExpiresAt: ptr(time.Now().Add(time.Hour))}, ev)
	if err != nil || mal.ApprovedBy != "sec" {
		t.Fatalf("exception: %+v %v", mal, err)
	}
	e.want(t, "npm-b", "evil-pkg", "1.0.0", Allow)
	e.pool.Exec(ctx, `UPDATE policy_exception SET expires_at = now() - interval '1 second' WHERE id = $1`, mal.ID)
	e.reload(ctx)
	e.want(t, "npm-b", "evil-pkg", "1.0.0", Block)
	if list, _ := e.Exceptions(ctx, true); len(list) != 1 || !list[0].Expired {
		t.Fatalf("expired list: %+v", list)
	}
	if _, err := e.CreateException(ctx, Exception{Format: "npm", Package: "x", Versions: ">=", Reason: "r"}, ev); !errors.As(err, new(*ValidationError)) {
		t.Fatalf("bad range: %v", err)
	}

	// Whitelist: default deny once enabled; not on groups.
	if err := e.SaveWhitelist(ctx, "npm-b", Whitelist{Enabled: true, Entries: []WhitelistEntry{{Package: "lo*", Versions: ">=4.17.21"}}}, ev); err != nil {
		t.Fatal(err)
	}
	e.want(t, "npm-b", "lodash", "4.17.21", Allow)
	e.want(t, "npm-b", "left-pad", "1.3.0", Block, "not in the whitelist of npm-b")
	e.want(t, "npm-a", "left-pad", "1.3.0", Allow)
	x, _ := e.Explain(ctx, Target{RepoName: "npm-b", Format: "npm"}, asset.Coord{Name: "lodash", Version: "4.17.20"})
	if len(x.Steps) != 3 || x.Steps[0].Result != "pass" || x.Steps[1].Result != "block" || x.Steps[2].Result != "block" || len(x.Advisories) != 2 {
		t.Fatalf("explain: %+v", x)
	}
	if err := e.SaveWhitelist(ctx, "npm-g", Whitelist{Enabled: true}, ev); !errors.Is(err, ErrNotFound) {
		t.Fatalf("group whitelist: %v", err)
	}
	if w, _ := e.GetWhitelist(ctx, "npm-b"); !w.Enabled || len(w.Entries) != 1 {
		t.Fatalf("get whitelist: %+v", w)
	}

	// Disabled and deleted rules stop matching.
	warn.Enabled = false
	if _, err := e.SaveRule(ctx, warn.ID, warn, ev); err != nil {
		t.Fatal(err)
	}
	e.want(t, "npm-a", "lodash", "4.17.21", Allow)
	rules, _ := e.Rules(ctx)
	for _, r := range rules {
		e.DeleteRule(ctx, r.ID, ev)
	}
	e.want(t, "npm-b", "lodash", "4.17.20", Block, "not in the whitelist of npm-b")
	var n int
	e.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action LIKE 'policy.%'`).Scan(&n)
	if n != 8 {
		t.Fatalf("audit rows: %d", n)
	}
}
