package external

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"rsg/internal/security/audit"
)

var (
	// ErrConflict: the username belongs to a local user or another provider's user.
	ErrConflict = errors.New("username belongs to another account")
	// ErrBadName: the provider's username does not fit the user name rule.
	ErrBadName  = errors.New("username not allowed")
	ErrDisabled = errors.New("user is disabled")
)

var userRE = regexp.MustCompile(`^[a-z0-9][a-z0-9._@-]{0,127}$`)

// Identity is what a provider proved about a user.
type Identity struct {
	Username, Email, ExternalID string
	Groups                      []string
}

// provision creates or refreshes the provider's user and replaces its managed
// roles; login also stamps last_login_at. It returns the user id.
func (s *Service) provision(ctx context.Context, r row, id Identity, login bool) (int64, error) {
	name := strings.ToLower(strings.TrimSpace(id.Username))
	if !userRE.MatchString(name) {
		return 0, ErrBadName
	}
	if id.ExternalID == "" {
		return 0, ErrBadName
	}
	var uid int64
	changed := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// Parallel first sign-ins (build tools) race on the insert: the loser reads the winner's row.
		tag, err := tx.Exec(ctx, `INSERT INTO users (username, source, provider_id, external_id, email)
			VALUES ($1, $2, $3, $4, $5) ON CONFLICT DO NOTHING`, name, r.Type, r.id, id.ExternalID, id.Email)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 1 {
			if err := audit.Write(ctx, tx, audit.Entry{Actor: "system", Action: "user.provision", TargetType: "user", TargetID: name,
				Details: map[string]any{"provider": r.Name}}); err != nil {
				return err
			}
		}
		var pid *int64
		var ext *string
		var status string
		err = tx.QueryRow(ctx, `SELECT id, provider_id, external_id, status FROM users WHERE username = $1 FOR UPDATE`, name).
			Scan(&uid, &pid, &ext, &status)
		switch {
		case errors.Is(err, pgx.ErrNoRows): // the identity holds another name here (unique provider + external id)
			return ErrConflict
		case err != nil:
			return err
		case pid == nil || *pid != r.id || ext == nil || *ext != id.ExternalID:
			// A local user, another provider's user, or another identity (reassigned name) owns the name.
			return ErrConflict
		case status != "active":
			return ErrDisabled
		default:
			if _, err := tx.Exec(ctx, `UPDATE users SET email = $2, external_id = $3,
				last_login_at = CASE WHEN $4 THEN now() ELSE last_login_at END WHERE id = $1`, uid, id.Email, id.ExternalID, login); err != nil {
				return err
			}
		}
		var err2 error
		changed, err2 = syncRoles(ctx, tx, r, uid, name, id.Groups)
		return err2
	})
	if changed {
		s.bump()
	}
	return uid, err
}

// syncRoles replaces the user's managed roles with default roles plus the
// roles mapped from groups (compared case-insensitively).
func syncRoles(ctx context.Context, tx pgx.Tx, r row, uid int64, name string, groups []string) (bool, error) {
	lower := make([]string, len(groups))
	for i, g := range groups {
		lower[i] = strings.ToLower(g)
	}
	rows, _ := tx.Query(ctx, `SELECT id FROM role WHERE name = ANY($2)
		UNION SELECT role_id FROM auth_group_mapping WHERE provider_id = $1 AND lower(group_name) = ANY($3)
		ORDER BY 1`, r.id, r.DefaultRoles, lower)
	want, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return false, err
	}
	// Hand-granted roles that are also mapped count as present (they stay unmanaged).
	rows, _ = tx.Query(ctx, `SELECT role_id FROM user_role WHERE user_id = $1 AND (managed OR role_id = ANY($2)) ORDER BY 1`, uid, want)
	have, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil || slices.Equal(want, have) {
		return false, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM user_role WHERE user_id = $1 AND managed`, uid); err != nil {
		return false, err
	}
	// A role the administrator granted by hand stays unmanaged.
	if _, err := tx.Exec(ctx, `INSERT INTO user_role (user_id, role_id, managed) SELECT $1, unnest($2::bigint[]), true
		ON CONFLICT (user_id, role_id) DO NOTHING`, uid, want); err != nil {
		return false, err
	}
	return true, audit.Write(ctx, tx, audit.Entry{Actor: "system", Action: "user.roles.sync", TargetType: "user", TargetID: name,
		Details: map[string]any{"provider": r.Name, "groups": groups}})
}

// disable marks a provider's user disabled (gone from the directory).
func (s *Service) disable(ctx context.Context, uid int64, name, provider string) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE users SET status = 'disabled' WHERE id = $1`, uid); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM session WHERE user_id = $1`, uid); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{Actor: "system", Action: "user.deprovision", TargetType: "user", TargetID: name,
			Details: map[string]any{"provider": provider}})
	})
	if err == nil {
		s.bump()
	}
	return err
}
