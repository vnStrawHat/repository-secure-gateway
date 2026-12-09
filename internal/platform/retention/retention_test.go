package retention

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"rsg/internal/platform/dbtest"
	"rsg/internal/security/audit"
)

func TestPrune(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.Pool(t)
	s := New(pool)
	s.now = func() time.Time { return time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC) }
	for _, m := range []string{"2026_04", "2026_05", "2026_06"} {
		from := m[:4] + "-" + m[5:] + "-01"
		if _, err := pool.Exec(ctx, `CREATE TABLE download_log_`+m+` PARTITION OF download_log
			FOR VALUES FROM ('`+from+`') TO (('`+from+`'::date + interval '1 month'))`); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO download_log (ts, repo_id, asset_id) VALUES ('2026-05-03', 1, 1), ('2026-06-03', 1, 1)`); err != nil {
		t.Fatal(err)
	}
	logf := func(string, ...any) {}

	// Default 6 months: kept from 2026-06 (6 full months before December 2026).
	got, err := s.Prune(ctx, logf)
	if err != nil || !slices.Equal(got, []string{"download_log_2026_04", "download_log_2026_05"}) {
		t.Fatalf("dropped %v, %v", got, err)
	}
	var n int
	pool.QueryRow(ctx, `SELECT count(*) FROM download_log`).Scan(&n)
	if n != 1 {
		t.Fatalf("rows left: %d", n)
	}
	if got, _ := s.Prune(ctx, logf); len(got) != 0 {
		t.Fatalf("second run dropped %v", got)
	}

	// 0 keeps everything.
	if _, err := s.Save(ctx, Settings{DownloadLogMonths: 0}, audit.Entry{Actor: "test"}); err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC) }
	if got, _ := s.Prune(ctx, logf); len(got) != 0 {
		t.Fatalf("retention 0 dropped %v", got)
	}
}

func TestSave(t *testing.T) {
	ctx := context.Background()
	s := New(dbtest.Pool(t))
	if got, err := s.Get(ctx); err != nil || got.DownloadLogMonths != 6 {
		t.Fatalf("default: %+v %v", got, err)
	}
	var ve *ValidationError
	for _, bad := range []int{-1, 121} {
		if _, err := s.Save(ctx, Settings{DownloadLogMonths: bad}, audit.Entry{Actor: "test"}); !errors.As(err, &ve) {
			t.Fatalf("%d: %v", bad, err)
		}
	}
	if _, err := s.Save(ctx, Settings{DownloadLogMonths: 3}, audit.Entry{Actor: "test"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(ctx); got.DownloadLogMonths != 3 {
		t.Fatalf("saved: %+v", got)
	}
	var audits int
	s.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'settings.retention.update'`).Scan(&audits)
	if audits != 1 {
		t.Fatalf("audit rows: %d", audits)
	}
}
