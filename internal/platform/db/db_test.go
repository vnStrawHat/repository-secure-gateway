package db_test

import (
	"context"
	"testing"

	"rsg/internal/platform/db"
	"rsg/internal/platform/dbtest"
)

func TestMigrateTwiceIsNoop(t *testing.T) {
	ctx := context.Background()
	pool, err := db.Open(ctx, dbtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	n, err := db.Migrate(ctx, pool)
	if err != nil || n == 0 {
		t.Fatalf("first run: %d applied, err %v", n, err)
	}
	if n, err = db.Migrate(ctx, pool); err != nil || n != 0 {
		t.Fatalf("second run: %d applied, err %v", n, err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO setting(key, value) VALUES ('probe', '{}')`); err != nil {
		t.Fatalf("setting table: %v", err)
	}
}

func TestAuditPartitionsReady(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.Pool(t)
	if _, err := pool.Exec(ctx, `INSERT INTO audit_log (actor, action) VALUES ('system', 'test')`); err != nil {
		t.Fatal(err)
	}
	if n, err := db.EnsureMonthlyPartitions(ctx, pool, "audit_log", 2); err != nil || n != 0 {
		t.Fatalf("second ensure: created %d, %v", n, err)
	}
	if n, err := db.EnsureMonthlyPartitions(ctx, pool, "audit_log", 3); err != nil || n != 1 {
		t.Fatalf("one more month: created %d, %v", n, err)
	}
}

// TestSchemaAhead (spec 054): an empty database and the current schema are
// fine; a migration this binary does not know makes the schema ahead.
func TestSchemaAhead(t *testing.T) {
	ctx := context.Background()
	pool, err := db.Open(ctx, dbtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if ahead, err := db.SchemaAhead(ctx, pool); err != nil || ahead {
		t.Fatalf("empty database: %v %v", ahead, err)
	}
	if _, err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if ahead, err := db.SchemaAhead(ctx, pool); err != nil || ahead {
		t.Fatalf("current schema: %v %v", ahead, err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO goose_db_version (version_id, is_applied) VALUES (99999, true)`); err != nil {
		t.Fatal(err)
	}
	if ahead, err := db.SchemaAhead(ctx, pool); err != nil || !ahead {
		t.Fatalf("newer schema: %v %v", ahead, err)
	}
}
