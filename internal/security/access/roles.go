package access

import (
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"rsg/internal/security/audit"
	"rsg/internal/security/authz"
)

type Role struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Children    []string `json:"children"`
	Privileges  []string `json:"privileges"`
	Builtin     bool     `json:"builtin"`
}

const roleQuery = `SELECT r.name, r.description,
	coalesce((SELECT array_agg(c.name ORDER BY c.name) FROM role_child rc JOIN role c ON c.id = rc.child_id WHERE rc.role_id = r.id), '{}'),
	coalesce((SELECT array_agg(p.name ORDER BY p.name) FROM role_privilege rp JOIN privilege p ON p.id = rp.privilege_id WHERE rp.role_id = r.id), '{}'),
	r.builtin FROM role r `

func (s *Service) Roles(ctx context.Context) ([]Role, error) {
	rows, _ := s.pool.Query(ctx, roleQuery+`ORDER BY r.name`)
	return pgx.CollectRows(rows, scanRole)
}

func (s *Service) Role(ctx context.Context, name string) (Role, error) {
	rows, _ := s.pool.Query(ctx, roleQuery+`WHERE r.name = $1`, name)
	r, err := pgx.CollectExactlyOneRow(rows, scanRole)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

func scanRole(row pgx.CollectableRow) (Role, error) {
	var r Role
	err := row.Scan(&r.Name, &r.Description, &r.Children, &r.Privileges, &r.Builtin)
	return r, err
}

func (s *Service) CreateRole(ctx context.Context, in Role, ev audit.Entry) error {
	bad := map[string]string{}
	checkName(bad, in.Name)
	checkDescription(bad, in.Description)
	if len(bad) > 0 {
		return &ValidationError{bad}
	}
	ev.Action, ev.TargetType, ev.TargetID = "role.create", "role", in.Name
	ev.Details = map[string]any{"children": in.Children, "privileges": in.Privileges}
	return s.write(ctx, ev, func(tx pgx.Tx) error {
		var id int64
		err := tx.QueryRow(ctx, `INSERT INTO role (name, description) VALUES ($1, $2) RETURNING id`, in.Name, in.Description).Scan(&id)
		if pe := (*pgconn.PgError)(nil); errors.As(err, &pe) && pe.Code == "23505" {
			return &ConflictError{"role " + in.Name + " already exists"}
		}
		if err != nil {
			return err
		}
		return setRoleLinks(ctx, tx, id, in)
	})
}

// UpdateRole changes the description, children and privileges. The admin
// role's children and privileges are fixed: it must always grant everything.
func (s *Service) UpdateRole(ctx context.Context, name string, in Role, ev audit.Entry) error {
	bad := map[string]string{}
	checkDescription(bad, in.Description)
	if len(bad) > 0 {
		return &ValidationError{bad}
	}
	ev.Action, ev.TargetType, ev.TargetID = "role.update", "role", name
	ev.Details = map[string]any{"children": in.Children, "privileges": in.Privileges}
	return s.write(ctx, ev, func(tx pgx.Tx) error {
		if err := lockAdmin(ctx, tx); err != nil {
			return err
		}
		rows, _ := tx.Query(ctx, roleQuery+`WHERE r.name = $1`, name)
		cur, err := pgx.CollectExactlyOneRow(rows, scanRole)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if name == "admin" && !(sameSet(cur.Children, in.Children) && sameSet(cur.Privileges, in.Privileges)) {
			return &ConflictError{"the admin role's children and privileges cannot change"}
		}
		var id int64
		if err := tx.QueryRow(ctx, `UPDATE role SET description = $2 WHERE name = $1 RETURNING id`, name, in.Description).Scan(&id); err != nil {
			return err
		}
		if err := setRoleLinks(ctx, tx, id, in); err != nil {
			return err
		}
		return keepAdmin(ctx, tx)
	})
}

func (s *Service) DeleteRole(ctx context.Context, name string, ev audit.Entry) error {
	ev.Action, ev.TargetType, ev.TargetID = "role.delete", "role", name
	return s.write(ctx, ev, func(tx pgx.Tx) error {
		if err := lockAdmin(ctx, tx); err != nil {
			return err
		}
		var builtin bool
		if err := tx.QueryRow(ctx, `DELETE FROM role WHERE name = $1 RETURNING builtin`, name).Scan(&builtin); errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if builtin {
			return &ConflictError{"built-in roles cannot be deleted"}
		}
		return keepAdmin(ctx, tx)
	})
}

func setRoleLinks(ctx context.Context, tx pgx.Tx, id int64, in Role) error {
	children, err := ids(ctx, tx, "role", "children", in.Children)
	if err != nil {
		return err
	}
	if err := authz.SetRoleChildren(ctx, tx, id, children); errors.Is(err, authz.ErrCycle) {
		return &ValidationError{map[string]string{"children": "would make the role include itself"}}
	} else if err != nil {
		return err
	}
	privs, err := ids(ctx, tx, "privilege", "privileges", in.Privileges)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM role_privilege WHERE role_id = $1`, id); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO role_privilege SELECT $1, p FROM unnest($2::bigint[]) p ON CONFLICT DO NOTHING`, id, privs)
	return err
}

func sameSet(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(slices.Compact(a), slices.Compact(b))
}
