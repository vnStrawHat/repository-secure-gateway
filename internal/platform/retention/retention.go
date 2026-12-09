// Package retention drops old download history (spec 053): whole monthly
// partitions of download_log older than the configured number of months.
package retention

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"rsg/internal/security/audit"
)

const settingKey = "retention"

// Settings are the editable retention settings.
type Settings struct {
	// DownloadLogMonths of download history kept besides the current month;
	// 0 keeps everything.
	DownloadLogMonths int `json:"download_log_months"`
}

// ValidationError lists invalid fields.
type ValidationError struct{ Fields map[string]string }

func (e *ValidationError) Error() string { return "invalid retention settings" }

type Store struct {
	pool *pgxpool.Pool
	now  func() time.Time
}

func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool, now: time.Now} }

// Get returns the settings, defaults when none are stored.
func (s *Store) Get(ctx context.Context) (Settings, error) {
	v := Settings{DownloadLogMonths: 6}
	var b []byte
	err := s.pool.QueryRow(ctx, `SELECT value FROM setting WHERE key = $1`, settingKey).Scan(&b)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &v)
	}
	return v, err
}

// Save validates and stores the settings, audited.
func (s *Store) Save(ctx context.Context, in Settings, ev audit.Entry) (Settings, error) {
	if in.DownloadLogMonths < 0 || in.DownloadLogMonths > 120 {
		return in, &ValidationError{map[string]string{"download_log_months": "must be 0 (keep everything) to 120"}}
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO setting (key, value) VALUES ($1, $2)
			ON CONFLICT (key) DO UPDATE SET value = $2, updated_at = now()`, settingKey, in); err != nil {
			return err
		}
		ev.Action, ev.TargetType, ev.TargetID, ev.Details = "settings.retention.update", "setting", settingKey, in
		return audit.Write(ctx, tx, ev)
	})
	return in, err
}

var partitionName = regexp.MustCompile(`^download_log_(\d{4})_(\d{2})$`)

// Prune drops the download_log partitions whose month ended on or before
// the first day of the current month minus the kept months; it returns
// their names.
func (s *Store) Prune(ctx context.Context, logf func(string, ...any)) ([]string, error) {
	set, err := s.Get(ctx)
	if err != nil || set.DownloadLogMonths == 0 {
		if err == nil {
			logf("download history: kept in full (retention 0)")
		}
		return nil, err
	}
	now := s.now().UTC()
	cutoff := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -set.DownloadLogMonths, 0)
	rows, err := s.pool.Query(ctx, `SELECT c.relname FROM pg_inherits i JOIN pg_class c ON c.oid = i.inhrelid
		WHERE i.inhparent = 'download_log'::regclass`)
	if err != nil {
		return nil, err
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	slices.Sort(names)
	var dropped []string
	for _, n := range names {
		m := partitionName.FindStringSubmatch(n)
		if m == nil {
			continue
		}
		y, _ := strconv.Atoi(m[1])
		mo, _ := strconv.Atoi(m[2])
		if end := time.Date(y, time.Month(mo), 1, 0, 0, 0, 0, time.UTC).AddDate(0, 1, 0); end.After(cutoff) {
			continue
		}
		// n matched partitionName: a trusted identifier. The drop locks the
		// parent table; a short lock timeout keeps downloads from queueing
		// behind a long report, and the next daily run retries.
		err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SET LOCAL lock_timeout = '5s'`); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, fmt.Sprintf(`DROP TABLE %s`, n))
			return err
		})
		if err != nil {
			return dropped, fmt.Errorf("dropping %s: %w", n, err)
		}
		logf("download history: dropped %s", n)
		dropped = append(dropped, n)
	}
	logf("download history: %d month(s) dropped, kept from %s", len(dropped), cutoff.Format("2006-01"))
	return dropped, nil
}
