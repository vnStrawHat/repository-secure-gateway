// Package external signs users in through identity providers (LDAP, OIDC,
// SAML), provisions them on first sign-in and keeps their mapped roles in
// step (specs 025–027).
package external

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"rsg/internal/security/audit"
	"rsg/internal/security/secret"
)

var (
	ErrNotFound = errors.New("sign-in provider not found")
	ErrExists   = errors.New("a sign-in provider with this name exists")
	ErrInUse    = errors.New("users signed in through this provider; disable it instead")
)

// ValidationError maps field names to messages.
type ValidationError struct{ Fields map[string]string }

func (e *ValidationError) Error() string { return "invalid sign-in provider" }

type Mapping struct {
	Group string   `json:"group"`
	Roles []string `json:"roles"`
}

// Provider is the API view. Config secrets (keys ending in "password" or
// "secret") are write-only: responses replace them with <key>_set.
type Provider struct {
	Name         string         `json:"name"`
	Type         string         `json:"type"`
	Enabled      bool           `json:"enabled"`
	Position     int            `json:"position"`
	Config       map[string]any `json:"config"`
	DefaultRoles []string       `json:"default_roles"`
	Mappings     []Mapping      `json:"mappings"`
	Users        int64          `json:"users"`
}

// Service stores providers and signs users in through them.
type Service struct {
	pool    *pgxpool.Pool
	box     *secret.Box
	bump    func()
	ca      func(context.Context) (string, error) // extra trusted CAs (outbound settings)
	client  func() (*http.Client, error)          // outbound HTTP client for OIDC; nil = default
	pending pendingStore                          // SAML requests awaiting a response
}

func New(pool *pgxpool.Pool, box *secret.Box, bump func(), ca func(context.Context) (string, error), client func() (*http.Client, error)) *Service {
	return &Service{pool: pool, box: box, bump: bump, ca: ca, client: client}
}

var nameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

func isSecret(k string) bool {
	return strings.HasSuffix(k, "password") || strings.HasSuffix(k, "secret")
}

type row struct {
	id int64
	Provider
	sealed map[string]any
}

func (s *Service) load(ctx context.Context, q pgx.Tx, where string, args ...any) ([]row, error) {
	var rows pgx.Rows
	sql := `SELECT p.id, p.name, p.type, p.enabled, p.position, p.config, p.default_roles,
		(SELECT count(*) FROM users u WHERE u.provider_id = p.id),
		coalesce((SELECT json_agg(json_build_object('group', g, 'roles', rs) ORDER BY g) FROM (
			SELECT m.group_name g, array_agg(r.name ORDER BY r.name) rs FROM auth_group_mapping m
			JOIN role r ON r.id = m.role_id WHERE m.provider_id = p.id GROUP BY m.group_name) x), '[]')
		FROM auth_provider p ` + where + ` ORDER BY p.position, p.name`
	if q != nil {
		rows, _ = q.Query(ctx, sql, args...)
	} else {
		rows, _ = s.pool.Query(ctx, sql, args...)
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		var cfg, maps []byte
		if err := r.Scan(&x.id, &x.Name, &x.Type, &x.Enabled, &x.Position, &cfg, &x.DefaultRoles, &x.Users, &maps); err != nil {
			return x, err
		}
		if err := json.Unmarshal(cfg, &x.sealed); err != nil {
			return x, err
		}
		x.Config = map[string]any{}
		for k, v := range x.sealed {
			if isSecret(k) {
				x.Config[k+"_set"] = v != ""
				continue
			}
			x.Config[k] = v
		}
		return x, json.Unmarshal(maps, &x.Mappings)
	})
}

func (s *Service) List(ctx context.Context) ([]Provider, error) {
	rows, err := s.load(ctx, nil, "")
	out := make([]Provider, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.Provider)
	}
	return out, err
}

func (s *Service) Get(ctx context.Context, name string) (*Provider, error) {
	rows, err := s.load(ctx, nil, "WHERE p.name = $1", name)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrNotFound
	}
	return &rows[0].Provider, nil
}

// secretOf returns the opened secret key of a provider's stored config.
func (s *Service) secretOf(r row, key string) (string, error) {
	v, _ := r.sealed[key].(string)
	if v == "" {
		return "", nil
	}
	return s.box.Open(v)
}

// Save creates (create = true) or updates a provider; name and type are kept on update.
func (s *Service) Save(ctx context.Context, p Provider, create bool, ev audit.Entry) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var old map[string]any
		var id int64
		if !create {
			rows, err := s.load(ctx, tx, "WHERE p.name = $1", p.Name)
			if err != nil {
				return err
			}
			if len(rows) == 0 {
				return ErrNotFound
			}
			id, p.Type, old = rows[0].id, rows[0].Type, rows[0].sealed
		}
		cfg, err := s.check(&p, create, old)
		if err != nil {
			return err
		}
		raw, _ := json.Marshal(cfg)
		if create {
			err = tx.QueryRow(ctx, `INSERT INTO auth_provider (name, type, enabled, position, config, default_roles)
				VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`, p.Name, p.Type, p.Enabled, p.Position, raw, p.DefaultRoles).Scan(&id)
			var pe *pgconn.PgError
			if errors.As(err, &pe) && pe.Code == "23505" {
				return ErrExists
			}
		} else {
			_, err = tx.Exec(ctx, `UPDATE auth_provider SET enabled = $2, position = $3, config = $4, default_roles = $5,
				updated_at = now() WHERE id = $1`, id, p.Enabled, p.Position, raw, p.DefaultRoles)
		}
		if err != nil {
			return err
		}
		if err := saveMappings(ctx, tx, id, p); err != nil {
			return err
		}
		ev.Action, ev.TargetType, ev.TargetID = "auth_provider.update", "auth_provider", p.Name
		if create {
			ev.Action = "auth_provider.create"
		}
		ev.Details = map[string]any{"type": p.Type, "enabled": p.Enabled, "default_roles": p.DefaultRoles, "mappings": p.Mappings}
		return audit.Write(ctx, tx, ev)
	})
	if err == nil {
		s.bump()
	}
	return err
}

func saveMappings(ctx context.Context, tx pgx.Tx, id int64, p Provider) error {
	bad := map[string]string{}
	for _, r := range p.DefaultRoles {
		var ok bool
		if tx.QueryRow(ctx, `SELECT true FROM role WHERE name = $1`, r).Scan(&ok); !ok {
			bad["default_roles"] = "unknown role " + r
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM auth_group_mapping WHERE provider_id = $1`, id); err != nil {
		return err
	}
	for _, m := range p.Mappings {
		if strings.TrimSpace(m.Group) == "" || len(m.Group) > 256 {
			bad["mappings"] = "each group needs a name of at most 256 characters"
			continue
		}
		for _, r := range m.Roles {
			tag, err := tx.Exec(ctx, `INSERT INTO auth_group_mapping (provider_id, group_name, role_id)
				SELECT $1, $2, id FROM role WHERE name = $3 ON CONFLICT DO NOTHING`, id, strings.TrimSpace(m.Group), r)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				bad["mappings"] = "unknown role " + r
			}
		}
	}
	if len(bad) > 0 {
		return &ValidationError{bad}
	}
	return nil
}

func (s *Service) Delete(ctx context.Context, name string, ev audit.Entry) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var users int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM users u JOIN auth_provider p ON p.id = u.provider_id
			WHERE p.name = $1`, name).Scan(&users); err != nil {
			return err
		}
		if users > 0 {
			return ErrInUse
		}
		tag, err := tx.Exec(ctx, `DELETE FROM auth_provider WHERE name = $1`, name)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		ev.Action, ev.TargetType, ev.TargetID = "auth_provider.delete", "auth_provider", name
		return audit.Write(ctx, tx, ev)
	})
}
