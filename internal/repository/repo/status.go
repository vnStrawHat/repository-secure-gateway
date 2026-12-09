package repo

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"rsg/internal/security/audit"
)

// ErrMoving is returned while a repository moves between blob stores.
var ErrMoving = errors.New("repository is moving")

// SetStatus changes a repository's operational status between active and
// circuit_open (the upstream breaker). It never overrides offline or moving
// set by an admin. A system state change, logged by the caller rather than
// audited.
func (s *Store) SetStatus(ctx context.Context, name, status string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE repository SET status = $2, updated_at = now()
		WHERE name = $1 AND status IN ('active', 'circuit_open')`, name, status)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		var one int
		if err := s.pool.QueryRow(ctx, `SELECT 1 FROM repository WHERE name = $1`, name).Scan(&one); errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
	}
	s.invalidate()
	return nil
}

// SetOnline takes a repository offline or back online (admin action,
// audited as repository.status). Going online resets an open circuit.
func (s *Store) SetOnline(ctx context.Context, name string, online bool, ev audit.Entry) error {
	status := "offline"
	if online {
		status = "active"
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var cur string
		err := tx.QueryRow(ctx, `SELECT status FROM repository WHERE name = $1 FOR UPDATE`, name).Scan(&cur)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return ErrNotFound
		case err != nil:
			return err
		case cur == "moving":
			return ErrMoving
		}
		if _, err := tx.Exec(ctx, `UPDATE repository SET status = $2, updated_at = now() WHERE name = $1`, name, status); err != nil {
			return err
		}
		ev.Action, ev.TargetType, ev.TargetID = "repository.status", "repository", name
		ev.Details = map[string]string{"from": cur, "to": status}
		return audit.Write(ctx, tx, ev)
	})
	if err == nil {
		s.invalidate()
	}
	return err
}
