// Package access administers users, roles and privileges
// (spec 020). Every write is audited in its own transaction and then bumps the
// security generation so cached privileges follow on the next request.
package access

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"rsg/internal/security/audit"
)

// ValidationError lists bad fields (422).
type ValidationError struct{ Fields map[string]string }

func (e *ValidationError) Error() string { return "invalid input" }

// ConflictError is a change refused by the current state (409).
type ConflictError struct{ Msg string }

func (e *ConflictError) Error() string { return e.Msg }

var ErrNotFound = errors.New("not found")

type Service struct {
	pool *pgxpool.Pool
	bump func()
}

// New returns the service; bump invalidates cached security state.
func New(pool *pgxpool.Pool, bump func()) *Service {
	return &Service{pool: pool, bump: bump}
}

// write runs fn and the audit entry in one transaction, then bumps.
func (s *Service) write(ctx context.Context, ev audit.Entry, fn func(tx pgx.Tx) error) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := fn(tx); err != nil {
			return err
		}
		return audit.Write(ctx, tx, ev)
	})
	if err == nil {
		s.bump()
	}
	return err
}

// lockAdmin serializes every change that could remove the last admin.
func lockAdmin(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT 1 FROM role WHERE name = 'admin' FOR UPDATE`)
	return err
}

// keepAdmin fails unless an active local user still holds admin, directly or
// through roles that include it (break-glass: an identity provider outage must
// not lock the gateway out, spec 025). Call after lockAdmin and the change.
func keepAdmin(ctx context.Context, tx pgx.Tx) error {
	var n int
	if err := tx.QueryRow(ctx, `WITH RECURSIVE r(id) AS (
		SELECT id FROM role WHERE name = 'admin'
		UNION
		SELECT rc.role_id FROM role_child rc JOIN r ON rc.child_id = r.id
	) SELECT count(DISTINCT u.id) FROM users u JOIN user_role ur ON ur.user_id = u.id
		WHERE u.status = 'active' AND u.source = 'local' AND ur.role_id IN (SELECT id FROM r)`).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return &ConflictError{"at least one active local user must hold the admin role"}
	}
	return nil
}

// ids resolves names in table (role or privilege); unknown ones are a field error.
func ids(ctx context.Context, tx pgx.Tx, table, field string, names []string) ([]int64, error) {
	out := []int64{}
	if len(names) == 0 {
		return out, nil
	}
	rows, _ := tx.Query(ctx, `SELECT n, t.id FROM unnest($1::text[]) n LEFT JOIN `+table+` t ON t.name = n`, names)
	var name string
	var id *int64
	var missing string
	if _, err := pgx.ForEachRow(rows, []any{&name, &id}, func() error {
		if id == nil {
			missing = name
		} else {
			out = append(out, *id)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if missing != "" {
		return nil, &ValidationError{map[string]string{field: "no such " + table + " " + missing}}
	}
	return out, nil
}
