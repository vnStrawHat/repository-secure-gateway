// Package db owns the Postgres pool and the embedded schema migrations.
package db

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Open connects and verifies the connection.
func Open(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("database: %w", err)
	}
	return pool, nil
}

// Migrate applies all pending migrations and returns how many ran.
// Running it again is a no-op.
func Migrate(ctx context.Context, pool *pgxpool.Pool) (int, error) {
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()
	sub, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return 0, err
	}
	p, err := goose.NewProvider(goose.DialectPostgres, sqlDB, sub)
	if err != nil {
		return 0, err
	}
	res, err := p.Up(ctx)
	if err != nil {
		return len(res), err
	}
	_, err = EnsurePartitions(ctx, pool)
	return len(res), err
}

// PartitionedTables are range-partitioned by month on ts.
var PartitionedTables = []string{"audit_log", "download_log"}

// EnsurePartitions creates this month's and the next 2 months' partitions
// of every partitioned table that exists; returns how many were created.
func EnsurePartitions(ctx context.Context, pool *pgxpool.Pool) (int, error) {
	total := 0
	for _, t := range PartitionedTables {
		var exists bool
		if err := pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, t).Scan(&exists); err != nil || !exists {
			return total, err
		}
		n, err := EnsureMonthlyPartitions(ctx, pool, t, 2)
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

// EnsureMonthlyPartitions creates <table>_YYYY_MM range partitions for the
// current month and the next ahead months. Existing ones are kept; returns
// how many were created. table is a trusted constant, never user input.
func EnsureMonthlyPartitions(ctx context.Context, pool *pgxpool.Pool, table string, ahead int) (int, error) {
	start := time.Now().UTC()
	start = time.Date(start.Year(), start.Month(), 1, 0, 0, 0, 0, time.UTC)
	n := 0
	for i := 0; i <= ahead; i++ {
		from, to := start.AddDate(0, i, 0), start.AddDate(0, i+1, 0)
		name := fmt.Sprintf("%s_%04d_%02d", table, from.Year(), int(from.Month()))
		var exists bool
		if err := pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, name).Scan(&exists); err != nil {
			return n, err
		}
		if exists {
			continue
		}
		if _, err := pool.Exec(ctx, fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s PARTITION OF %s FOR VALUES FROM ('%s') TO ('%s')`,
			name, table, from.Format(time.RFC3339), to.Format(time.RFC3339))); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// SchemaAhead reports whether the database holds a migration newer than any
// in this binary: an older binary must not run on it (spec 054).
func SchemaAhead(ctx context.Context, pool *pgxpool.Pool) (bool, error) {
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('goose_db_version') IS NOT NULL`).Scan(&exists); err != nil || !exists {
		return false, err
	}
	var v int64
	if err := pool.QueryRow(ctx, `SELECT coalesce(max(version_id), 0) FROM goose_db_version WHERE is_applied`).Scan(&v); err != nil {
		return false, err
	}
	return v > latestMigration(), nil
}

// latestMigration is the highest version among the embedded migrations.
func latestMigration() int64 {
	entries, _ := fs.ReadDir(migrations, "migrations")
	var top int64
	for _, e := range entries {
		num, _, _ := strings.Cut(e.Name(), "_")
		if v, err := strconv.ParseInt(num, 10, 64); err == nil && v > top {
			top = v
		}
	}
	return top
}
