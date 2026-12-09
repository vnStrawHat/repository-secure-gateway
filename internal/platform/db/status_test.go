package db

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestStatus(t *testing.T) {
	if s := Status(errors.New("bad sql")); s != 500 {
		t.Errorf("other error: %d", s)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, "postgres://u:p@127.0.0.1:1/x?connect_timeout=2")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	_, err = pool.Exec(ctx, "SELECT 1")
	if s := Status(err); s != 503 {
		t.Errorf("unreachable database (%v): %d", err, s)
	}
}
