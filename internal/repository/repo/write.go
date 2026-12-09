package repo

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"rsg/internal/security/audit"
)

// Create validates r (filling defaults into it) and inserts it.
func (s *Store) Create(ctx context.Context, r *Repository, ev audit.Entry) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		r.Status = "active"
		fields := map[string]string{}
		members, err := s.check(ctx, tx, r, 0, fields)
		if err != nil {
			return err
		}
		if len(fields) > 0 {
			return &ValidationError{fields}
		}
		sealed := ""
		if r.Proxy != nil {
			sealed = s.box.Seal(r.Proxy.Password)
		}
		cfg, err := config(r, sealed)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `INSERT INTO repository (name, format, type, blob_store_id, status, config)
			VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`, r.Name, r.Format, r.Type, nullID(r.BlobStoreID), r.Status, cfg).Scan(&r.ID)
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			return ErrExists
		}
		if err != nil {
			return err
		}
		return s.finish(ctx, tx, r.ID, r.Name, members, ev, "repository.create")
	})
	if err == nil {
		s.invalidate()
	}
	return err
}

// Update replaces the settings of the named repository with r (defaults filled
// into r). Name, format, type and blob store cannot change; status is kept.
// An empty proxy password keeps the stored one; an empty username clears both.
func (s *Store) Update(ctx context.Context, name string, r *Repository, ev audit.Entry) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM repository WHERE name = $1 FOR UPDATE`, name); err != nil {
			return err
		}
		m, err := load(ctx, tx, name)
		if err != nil {
			return err
		}
		old := m[name]
		if old == nil {
			return ErrNotFound
		}
		r.ID, r.Status = old.ID, old.Status
		fields := map[string]string{}
		for f, v := range map[string][2]string{"name": {r.Name, old.Name}, "format": {r.Format, old.Format}, "type": {r.Type, old.Type}} {
			if v[0] != v[1] {
				fields[f] = "cannot be changed"
			}
		}
		members, err := s.check(ctx, tx, r, old.ID, fields)
		if err != nil {
			return err
		}
		if _, bad := fields["blob_store"]; !bad && r.BlobStore != old.BlobStore {
			fields["blob_store"] = "cannot be changed"
		}
		if len(fields) > 0 {
			return &ValidationError{fields}
		}
		sealed := ""
		if p := r.Proxy; p != nil && p.Username != "" {
			sealed = s.box.Seal(p.Password)
			if p.Password == "" && old.Proxy != nil {
				sealed = old.Proxy.sealed
			}
		}
		cfg, err := config(r, sealed)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE repository SET config = $2, updated_at = now() WHERE id = $1`, old.ID, cfg); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM group_member WHERE group_id = $1`, old.ID); err != nil {
			return err
		}
		return s.finish(ctx, tx, old.ID, name, members, ev, "repository.update")
	})
	if err == nil {
		s.invalidate()
	}
	return err
}

// Delete removes the named repository; ErrInUse while a group lists it.
func (s *Store) Delete(ctx context.Context, name string, ev audit.Entry) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		m, err := load(ctx, tx, name)
		if err != nil {
			return err
		}
		r := m[name]
		if r == nil {
			return ErrNotFound
		}
		_, err = tx.Exec(ctx, `DELETE FROM repository WHERE id = $1`, r.ID)
		var pg *pgconn.PgError
		if errors.As(err, &pg) && (pg.Code == "23001" || pg.Code == "23503") {
			return ErrInUse
		}
		if err != nil {
			return err
		}
		return writeAudit(ctx, tx, r, ev, "repository.delete")
	})
	if err == nil {
		s.invalidate()
	}
	return err
}

// finish inserts the group members and writes the audit row with the
// repository as Get will return it.
func (s *Store) finish(ctx context.Context, tx pgx.Tx, id int64, name string, members []int64, ev audit.Entry, action string) error {
	for i, mid := range members {
		if _, err := tx.Exec(ctx, `INSERT INTO group_member (group_id, member_id, position) VALUES ($1, $2, $3)`, id, mid, i); err != nil {
			return err
		}
	}
	m, err := load(ctx, tx, name)
	if err != nil {
		return err
	}
	return writeAudit(ctx, tx, m[name], ev, action)
}

func writeAudit(ctx context.Context, tx pgx.Tx, r *Repository, ev audit.Entry, action string) error {
	if ev.Action == "" {
		ev.Action = action
	}
	ev.TargetType, ev.TargetID, ev.Details = "repository", r.Name, r
	return audit.Write(ctx, tx, ev)
}

// config is the JSONB for r with the proxy password replaced by sealed.
func config(r *Repository, sealed string) ([]byte, error) {
	c := stored{Hosted: r.Hosted, Signing: r.Signing, Apt: r.Apt, Intel: r.Intel, WhitelistEnabled: r.WhitelistEnabled, Anonymous: r.Anonymous}
	if r.Proxy != nil {
		p := *r.Proxy
		p.Password, p.PasswordSet = sealed, false
		if p.Username == "" {
			p.Password = ""
		}
		c.Proxy = &p
	}
	return json.Marshal(c)
}

func nullID(id int64) *int64 {
	if id == 0 {
		return nil
	}
	return &id
}
