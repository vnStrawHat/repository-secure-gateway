package access

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"rsg/internal/security/audit"
	"rsg/internal/security/auth"
)

type User struct {
	Username    string     `json:"username"`
	Source      string     `json:"source"`
	Email       string     `json:"email"`
	Status      string     `json:"status"`
	Roles       []string   `json:"roles"`
	Managed     []string   `json:"managed_roles"` // granted by the sign-in provider's mapping (spec 025)
	Provider    *string    `json:"provider"`
	CreatedAt   time.Time  `json:"created_at"`
	LastLoginAt *time.Time `json:"last_login_at"`
}

// UserInput is a create (all fields) or update (email, status, roles).
type UserInput struct {
	Username string   `json:"username"`
	Password string   `json:"password"`
	Email    string   `json:"email"`
	Status   string   `json:"status"`
	Roles    []string `json:"roles"`
}

const userQuery = `SELECT u.username, u.source, u.email, u.status,
	coalesce(array_agg(r.name ORDER BY r.name) FILTER (WHERE r.name IS NOT NULL), '{}'),
	coalesce(array_agg(r.name ORDER BY r.name) FILTER (WHERE ur.managed), '{}'),
	(SELECT name FROM auth_provider p WHERE p.id = u.provider_id), u.created_at, u.last_login_at
	FROM users u LEFT JOIN user_role ur ON ur.user_id = u.id LEFT JOIN role r ON r.id = ur.role_id `

// Users lists users whose username or email contains q.
// ponytail: no paging; add it when user counts reach the thousands.
func (s *Service) Users(ctx context.Context, q string) ([]User, error) {
	rows, _ := s.pool.Query(ctx, userQuery+`WHERE strpos(u.username, lower($1)) > 0 OR strpos(lower(u.email), lower($1)) > 0
		GROUP BY u.id ORDER BY u.username`, q)
	return pgx.CollectRows(rows, scanUser)
}

func (s *Service) User(ctx context.Context, name string) (User, error) {
	rows, _ := s.pool.Query(ctx, userQuery+`WHERE u.username = $1 GROUP BY u.id`, name)
	u, err := pgx.CollectExactlyOneRow(rows, scanUser)
	if errors.Is(err, pgx.ErrNoRows) {
		return u, ErrNotFound
	}
	return u, err
}

func scanUser(row pgx.CollectableRow) (User, error) {
	var u User
	err := row.Scan(&u.Username, &u.Source, &u.Email, &u.Status, &u.Roles, &u.Managed, &u.Provider, &u.CreatedAt, &u.LastLoginAt)
	return u, err
}

func (s *Service) CreateUser(ctx context.Context, in UserInput, ev audit.Entry) error {
	if in.Status == "" {
		in.Status = "active"
	}
	bad := map[string]string{}
	if !userName.MatchString(in.Username) {
		bad["username"] = "lowercase letters, digits, '.', '_', '@' or '-', at most 128"
	}
	checkPassword(bad, in.Password)
	checkUser(bad, in.Email, in.Status)
	if len(bad) > 0 {
		return &ValidationError{bad}
	}
	ev.Action, ev.TargetType, ev.TargetID = "user.create", "user", in.Username
	ev.Details = map[string]any{"email": in.Email, "status": in.Status, "roles": in.Roles}
	return s.write(ctx, ev, func(tx pgx.Tx) error {
		var id int64
		err := tx.QueryRow(ctx, `INSERT INTO users (username, password_hash, email, status) VALUES ($1, $2, $3, $4) RETURNING id`,
			in.Username, auth.HashPassword(in.Password), in.Email, in.Status).Scan(&id)
		if pe := (*pgconn.PgError)(nil); errors.As(err, &pe) && pe.Code == "23505" {
			return &ConflictError{"user " + in.Username + " already exists"}
		}
		if err != nil {
			return err
		}
		return setRoles(ctx, tx, id, in.Roles)
	})
}

func (s *Service) UpdateUser(ctx context.Context, name string, in UserInput, ev audit.Entry) error {
	bad := map[string]string{}
	checkUser(bad, in.Email, in.Status)
	if len(bad) > 0 {
		return &ValidationError{bad}
	}
	if name == ev.Actor && in.Status != "active" {
		return &ConflictError{"you cannot disable yourself"}
	}
	ev.Action, ev.TargetType, ev.TargetID = "user.update", "user", name
	ev.Details = map[string]any{"email": in.Email, "status": in.Status, "roles": in.Roles}
	return s.write(ctx, ev, func(tx pgx.Tx) error {
		if err := lockAdmin(ctx, tx); err != nil {
			return err
		}
		var id int64
		if err := tx.QueryRow(ctx, `UPDATE users SET email = $2, status = $3 WHERE username = $1 RETURNING id`,
			name, in.Email, in.Status).Scan(&id); errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if in.Status != "active" {
			if _, err := tx.Exec(ctx, `DELETE FROM session WHERE user_id = $1`, id); err != nil {
				return err
			}
		}
		if err := setRoles(ctx, tx, id, in.Roles); err != nil {
			return err
		}
		return keepAdmin(ctx, tx)
	})
}

// SetPassword is an administrator's reset; it ends the user's sessions.
func (s *Service) SetPassword(ctx context.Context, name, pw string, ev audit.Entry) error {
	bad := map[string]string{}
	checkPassword(bad, pw)
	if len(bad) > 0 {
		return &ValidationError{bad}
	}
	ev.Action, ev.TargetType, ev.TargetID = "user.password.reset", "user", name
	return s.write(ctx, ev, func(tx pgx.Tx) error {
		var id int64
		var source string
		if err := tx.QueryRow(ctx, `SELECT id, source FROM users WHERE username = $1 FOR UPDATE`, name).Scan(&id, &source); errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if source != "local" {
			return &ConflictError{"only local users have a password here"}
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET password_hash = $2 WHERE id = $1`, id, auth.HashPassword(pw)); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM session WHERE user_id = $1`, id)
		return err
	})
}

func (s *Service) DeleteUser(ctx context.Context, name string, ev audit.Entry) error {
	if name == ev.Actor {
		return &ConflictError{"you cannot delete yourself"}
	}
	ev.Action, ev.TargetType, ev.TargetID = "user.delete", "user", name
	return s.write(ctx, ev, func(tx pgx.Tx) error {
		if err := lockAdmin(ctx, tx); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `DELETE FROM users WHERE username = $1`, name)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return keepAdmin(ctx, tx)
	})
}

func setRoles(ctx context.Context, tx pgx.Tx, userID int64, names []string) error {
	roleIDs, err := ids(ctx, tx, "role", "roles", names)
	if err != nil {
		return err
	}
	// Roles a sign-in provider manages (spec 025) are left to the provider.
	if _, err := tx.Exec(ctx, `DELETE FROM user_role WHERE user_id = $1 AND NOT managed`, userID); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO user_role (user_id, role_id) SELECT $1, r FROM unnest($2::bigint[]) r ON CONFLICT DO NOTHING`, userID, roleIDs)
	return err
}
