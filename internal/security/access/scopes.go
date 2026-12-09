package access

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"rsg/internal/security/audit"
	"rsg/internal/security/authz"
)

// Scope is a named set of path patterns that repo privileges reference
// (spec 037).
type Scope struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Paths       []string `json:"paths"`
	Privileges  []string `json:"privileges"` // read only: the privileges naming it
}

const scopeQuery = `SELECT s.name, s.description, s.paths,
	coalesce((SELECT array_agg(p.name ORDER BY p.name) FROM privilege p WHERE p.attrs->'scopes' ? s.name), '{}')
	FROM content_scope s `

func scanScope(row pgx.CollectableRow) (Scope, error) {
	var s Scope
	return s, row.Scan(&s.Name, &s.Description, &s.Paths, &s.Privileges)
}

func (s *Service) Scopes(ctx context.Context) ([]Scope, error) {
	rows, _ := s.pool.Query(ctx, scopeQuery+`ORDER BY s.name`)
	return pgx.CollectRows(rows, scanScope)
}

func (s *Service) Scope(ctx context.Context, name string) (Scope, error) {
	rows, _ := s.pool.Query(ctx, scopeQuery+`WHERE s.name = $1`, name)
	sc, err := pgx.CollectExactlyOneRow(rows, scanScope)
	if errors.Is(err, pgx.ErrNoRows) {
		return sc, ErrNotFound
	}
	return sc, err
}

func checkScope(in *Scope) error {
	bad := map[string]string{}
	checkName(bad, in.Name)
	checkDescription(bad, in.Description)
	if len(in.Paths) == 0 || len(in.Paths) > 50 {
		bad["paths"] = "1 to 50 patterns"
	}
	for _, pat := range in.Paths {
		if !authz.ValidPathPattern(pat) {
			bad["paths"] = "each must start with /, have no spaces and be at most 200 characters (* within a segment, ** across segments)"
		}
	}
	if len(bad) > 0 {
		return &ValidationError{bad}
	}
	return nil
}

func (s *Service) CreateScope(ctx context.Context, in Scope, ev audit.Entry) error {
	if err := checkScope(&in); err != nil {
		return err
	}
	ev.Action, ev.TargetType, ev.TargetID, ev.Details = "content_scope.create", "content_scope", in.Name, map[string]any{"paths": in.Paths}
	return s.write(ctx, ev, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO content_scope (name, description, paths) VALUES ($1, $2, $3)`, in.Name, in.Description, in.Paths)
		if pe := (*pgconn.PgError)(nil); errors.As(err, &pe) && pe.Code == "23505" {
			return &ConflictError{"content scope " + in.Name + " already exists"}
		}
		return err
	})
}

// UpdateScope changes the description and patterns; access follows at once.
func (s *Service) UpdateScope(ctx context.Context, name string, in Scope, ev audit.Entry) error {
	in.Name = name
	if err := checkScope(&in); err != nil {
		return err
	}
	ev.Action, ev.TargetType, ev.TargetID, ev.Details = "content_scope.update", "content_scope", name, map[string]any{"paths": in.Paths}
	return s.write(ctx, ev, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE content_scope SET description = $2, paths = $3, updated_at = now() WHERE name = $1`,
			name, in.Description, in.Paths)
		if err == nil && tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return err
	})
}

// DeleteScope refuses while a privilege names the scope.
func (s *Service) DeleteScope(ctx context.Context, name string, ev audit.Entry) error {
	ev.Action, ev.TargetType, ev.TargetID = "content_scope.delete", "content_scope", name
	return s.write(ctx, ev, func(tx pgx.Tx) error {
		var users []string
		if err := tx.QueryRow(ctx, `SELECT coalesce(array_agg(name ORDER BY name), '{}') FROM privilege WHERE attrs->'scopes' ? $1`,
			name).Scan(&users); err != nil {
			return err
		}
		if len(users) > 0 {
			return &ConflictError{"content scope " + name + " is used by privileges " + strings.Join(users, ", ")}
		}
		tag, err := tx.Exec(ctx, `DELETE FROM content_scope WHERE name = $1`, name)
		if err == nil && tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return err
	})
}

// lockScopes checks that every named scope exists and holds it against a
// concurrent delete until the transaction ends.
func lockScopes(ctx context.Context, tx pgx.Tx, names []string) error {
	if len(names) == 0 {
		return nil
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM (SELECT 1 FROM content_scope WHERE name = ANY($1) FOR SHARE) x`, names).Scan(&n); err != nil {
		return err
	}
	if n != len(names) {
		return &ValidationError{map[string]string{"scopes": "every scope must exist"}}
	}
	return nil
}
