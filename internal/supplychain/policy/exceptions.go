package policy

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"rsg/internal/security/audit"
)

var formats = map[string]bool{"maven": true, "npm": true, "pypi": true, "go": true, "docker": true, "helm": true, "apk": true, "apt": true, "yum": true}

// Exceptions lists active exceptions, or expired ones.
func (e *Engine) Exceptions(ctx context.Context, expired bool) ([]Exception, error) {
	cond := `x.expires_at IS NULL OR x.expires_at > now()`
	if expired {
		cond = `x.expires_at <= now()`
	}
	rows, _ := e.pool.Query(ctx, `SELECT `+exceptionCols+` FROM policy_exception x LEFT JOIN repository rp ON rp.id = x.repo_id
		WHERE `+cond+` ORDER BY x.id DESC`)
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Exception, error) {
		x, err := scanException(r)
		x.Expired = expired
		return x, err
	})
}

// CreateException adds an exception approved by the caller (ev.Actor).
func (e *Engine) CreateException(ctx context.Context, in Exception, ev audit.Entry) (Exception, error) {
	bad := map[string]string{}
	in.Package, in.Versions, in.AdvisoryID, in.Reason = strings.TrimSpace(in.Package), strings.TrimSpace(in.Versions), strings.TrimSpace(in.AdvisoryID), strings.TrimSpace(in.Reason)
	if !formats[in.Format] {
		bad["format"] = "must be maven, npm, pypi, go, docker or helm"
	}
	if in.Package == "" {
		bad["package"] = "required"
	}
	if !ValidRange(in.Format, in.Versions) {
		bad["versions"] = "comma-separated comparators such as >=1.2.0, <2.0.0"
	}
	if in.Reason == "" {
		bad["reason"] = "required"
	}
	if in.ExpiresAt != nil && !in.ExpiresAt.After(time.Now()) {
		bad["expires_at"] = "must be in the future"
	}
	var out Exception
	err := e.change(ctx, func(tx pgx.Tx) error {
		rid := repoID(ctx, tx, in.Repository, "repository", bad)
		if len(bad) > 0 {
			return &ValidationError{bad}
		}
		var id int64
		if err := tx.QueryRow(ctx, `INSERT INTO policy_exception (repo_id, format, package, versions, advisory_id, reason, approved_by, expires_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id`,
			rid, in.Format, in.Package, in.Versions, in.AdvisoryID, in.Reason, ev.Actor, in.ExpiresAt).Scan(&id); err != nil {
			return err
		}
		var err error
		out, err = scanException(tx.QueryRow(ctx, `SELECT `+exceptionCols+` FROM policy_exception x LEFT JOIN repository rp ON rp.id = x.repo_id WHERE x.id = $1`, id))
		if err != nil {
			return err
		}
		ev.Action, ev.TargetType, ev.TargetID, ev.Details = "policy.exception.create", "policy_exception", fmt.Sprint(id), out
		return audit.Write(ctx, tx, ev)
	})
	return out, err
}

// DeleteException removes an exception.
func (e *Engine) DeleteException(ctx context.Context, id int64, ev audit.Entry) error {
	return e.change(ctx, func(tx pgx.Tx) error {
		var pkg string
		if err := tx.QueryRow(ctx, `DELETE FROM policy_exception WHERE id = $1 RETURNING package`, id).Scan(&pkg); errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		ev.Action, ev.TargetType, ev.TargetID, ev.Details = "policy.exception.delete", "policy_exception", fmt.Sprint(id), map[string]string{"package": pkg}
		return audit.Write(ctx, tx, ev)
	})
}

// GetWhitelist returns a repository's whitelist.
func (e *Engine) GetWhitelist(ctx context.Context, repo string) (Whitelist, error) {
	w := Whitelist{Entries: []WhitelistEntry{}}
	var id int64
	if err := e.pool.QueryRow(ctx, `SELECT id, coalesce((config->>'whitelist_enabled')::bool, false) FROM repository WHERE name = $1`,
		repo).Scan(&id, &w.Enabled); errors.Is(err, pgx.ErrNoRows) {
		return w, ErrNotFound
	} else if err != nil {
		return w, err
	}
	rows, _ := e.pool.Query(ctx, `SELECT package, versions FROM whitelist_entry WHERE repo_id = $1 ORDER BY id`, id)
	entries, err := pgx.CollectRows(rows, pgx.RowToStructByPos[WhitelistEntry])
	if len(entries) > 0 {
		w.Entries = entries
	}
	return w, err
}

// SaveWhitelist replaces a repository's whitelist entries and sets its
// whitelist_enabled setting.
func (e *Engine) SaveWhitelist(ctx context.Context, repo string, in Whitelist, ev audit.Entry) error {
	defer e.repos.Invalidate()
	return e.change(ctx, func(tx pgx.Tx) error {
		var id int64
		var format string
		if err := tx.QueryRow(ctx, `SELECT id, format FROM repository WHERE name = $1 AND type <> 'group'`, repo).Scan(&id, &format); errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		bad := map[string]string{}
		for i := range in.Entries {
			en := &in.Entries[i]
			en.Package, en.Versions = strings.TrimSpace(en.Package), strings.TrimSpace(en.Versions)
			if en.Package == "" {
				bad[fmt.Sprintf("entries[%d].package", i)] = "required"
			}
			if !ValidRange(format, en.Versions) {
				bad[fmt.Sprintf("entries[%d].versions", i)] = "comma-separated comparators such as >=1.2.0, <2.0.0"
			}
		}
		if len(bad) > 0 {
			return &ValidationError{bad}
		}
		if _, err := tx.Exec(ctx, `UPDATE repository SET config = jsonb_set(config, '{whitelist_enabled}', to_jsonb($2::bool)),
			updated_at = now() WHERE id = $1`, id, in.Enabled); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM whitelist_entry WHERE repo_id = $1`, id); err != nil {
			return err
		}
		for _, en := range in.Entries {
			if _, err := tx.Exec(ctx, `INSERT INTO whitelist_entry (repo_id, package, versions, created_by) VALUES ($1, $2, $3, $4)`,
				id, en.Package, en.Versions, ev.Actor); err != nil {
				return err
			}
		}
		ev.Action, ev.TargetType, ev.TargetID, ev.Details = "policy.whitelist.update", "repository", repo, in
		return audit.Write(ctx, tx, ev)
	})
}
