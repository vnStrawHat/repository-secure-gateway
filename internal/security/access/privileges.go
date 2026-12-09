package access

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"rsg/internal/security/audit"
)

// Privilege is a privilege row with its attributes flattened; only those of
// its type are set (spec 020 table).
type Privilege struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Description string   `json:"description"`
	Repo        string   `json:"repo,omitempty"`
	Format      string   `json:"format,omitempty"`
	Area        string   `json:"area,omitempty"`
	Actions     []string `json:"actions,omitempty"`
	Pattern     string   `json:"pattern,omitempty"`
	Paths       []string `json:"paths,omitempty"`  // repo only: content scope (spec 024)
	Scopes      []string `json:"scopes,omitempty"` // repo only: shared scopes (spec 037)
	Builtin     bool     `json:"builtin"`
}

// attrs is the stored form that authz reads.
type attrs struct {
	Repo    string   `json:"repo,omitempty"`
	Format  string   `json:"format,omitempty"`
	Area    string   `json:"area,omitempty"`
	Actions []string `json:"actions,omitempty"`
	Pattern string   `json:"pattern,omitempty"`
	Paths   []string `json:"paths,omitempty"`
	Scopes  []string `json:"scopes,omitempty"`
}

const privQuery = `SELECT name, type, description, attrs, builtin FROM privilege `

func (s *Service) Privileges(ctx context.Context) ([]Privilege, error) {
	rows, _ := s.pool.Query(ctx, privQuery+`ORDER BY name`)
	return pgx.CollectRows(rows, scanPrivilege)
}

func (s *Service) Privilege(ctx context.Context, name string) (Privilege, error) {
	rows, _ := s.pool.Query(ctx, privQuery+`WHERE name = $1`, name)
	p, err := pgx.CollectExactlyOneRow(rows, scanPrivilege)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, err
}

func scanPrivilege(row pgx.CollectableRow) (Privilege, error) {
	var p Privilege
	var raw []byte
	if err := row.Scan(&p.Name, &p.Type, &p.Description, &raw, &p.Builtin); err != nil {
		return p, err
	}
	var a attrs
	err := json.Unmarshal(raw, &a)
	p.Repo, p.Format, p.Area, p.Actions, p.Pattern, p.Paths, p.Scopes = a.Repo, a.Format, a.Area, a.Actions, a.Pattern, a.Paths, a.Scopes
	return p, err
}

func (s *Service) CreatePrivilege(ctx context.Context, in Privilege, ev audit.Entry) error {
	raw, err := checked(&in)
	if err != nil {
		return err
	}
	ev.Action, ev.TargetType, ev.TargetID, ev.Details = "privilege.create", "privilege", in.Name, json.RawMessage(raw)
	return s.write(ctx, ev, func(tx pgx.Tx) error {
		if err := lockScopes(ctx, tx, in.Scopes); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO privilege (name, type, attrs, description) VALUES ($1, $2, $3, $4)`,
			in.Name, in.Type, raw, in.Description)
		if pe := (*pgconn.PgError)(nil); errors.As(err, &pe) && pe.Code == "23505" {
			return &ConflictError{"privilege " + in.Name + " already exists"}
		}
		return err
	})
}

// UpdatePrivilege changes everything but the name; built-in ones are fixed.
func (s *Service) UpdatePrivilege(ctx context.Context, name string, in Privilege, ev audit.Entry) error {
	in.Name = name
	raw, err := checked(&in)
	if err != nil {
		return err
	}
	ev.Action, ev.TargetType, ev.TargetID, ev.Details = "privilege.update", "privilege", name, json.RawMessage(raw)
	return s.write(ctx, ev, func(tx pgx.Tx) error {
		var builtin bool
		if err := tx.QueryRow(ctx, `SELECT builtin FROM privilege WHERE name = $1 FOR UPDATE`, name).Scan(&builtin); errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if builtin {
			return &ConflictError{"built-in privileges cannot change"}
		}
		if err := lockScopes(ctx, tx, in.Scopes); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE privilege SET type = $2, attrs = $3, description = $4 WHERE name = $1`,
			name, in.Type, raw, in.Description)
		return err
	})
}

// DeletePrivilege removes it from every role that had it.
func (s *Service) DeletePrivilege(ctx context.Context, name string, ev audit.Entry) error {
	ev.Action, ev.TargetType, ev.TargetID = "privilege.delete", "privilege", name
	return s.write(ctx, ev, func(tx pgx.Tx) error {
		var builtin bool
		if err := tx.QueryRow(ctx, `DELETE FROM privilege WHERE name = $1 RETURNING builtin`, name).Scan(&builtin); errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if builtin {
			return &ConflictError{"built-in privileges cannot be deleted"}
		}
		return nil
	})
}

func checked(p *Privilege) ([]byte, error) {
	bad := map[string]string{}
	checkPrivilege(bad, p)
	if len(bad) > 0 {
		return nil, &ValidationError{bad}
	}
	return json.Marshal(attrs{p.Repo, p.Format, p.Area, p.Actions, p.Pattern, p.Paths, p.Scopes})
}
