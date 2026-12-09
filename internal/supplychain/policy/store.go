package policy

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"rsg/internal/security/audit"
)

var (
	ErrNotFound  = errors.New("not found")
	ErrDuplicate = errors.New("a rule with this name exists")
)

// ValidationError lists invalid fields.
type ValidationError struct{ Fields map[string]string }

func (e *ValidationError) Error() string { return "invalid policy input" }

// Rule blocks or warns on advisories at or above a threshold (spec 018).
type Rule struct {
	ID             int64     `json:"id"`
	Name           string    `json:"name"`
	Repository     *string   `json:"repository"` // nil: global
	MinSeverity    *string   `json:"min_severity"`
	MinCVSS        *float64  `json:"min_cvss"`
	Fix            string    `json:"fix"` // any | available | none
	IncludeUnknown bool      `json:"include_unknown"`
	Scope          string    `json:"scope"`  // packages | images | all (spec 030)
	Action         string    `json:"action"` // block | warn
	Enabled        bool      `json:"enabled"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// Exception lets advisories of a package through (spec 018).
type Exception struct {
	ID         int64      `json:"id"`
	Repository *string    `json:"repository"` // nil: every repository
	Format     string     `json:"format"`
	Package    string     `json:"package"`
	Versions   string     `json:"versions"`
	AdvisoryID string     `json:"advisory_id"` // "": any
	Reason     string     `json:"reason"`
	ApprovedBy string     `json:"approved_by"`
	ExpiresAt  *time.Time `json:"expires_at"`
	CreatedAt  time.Time  `json:"created_at"`
	Expired    bool       `json:"expired"`
}

type WhitelistEntry struct {
	Package  string `json:"package"`
	Versions string `json:"versions"`
}

type Whitelist struct {
	Enabled bool             `json:"enabled"`
	Entries []WhitelistEntry `json:"entries"`
}

func repoName(r *string) string {
	if r == nil {
		return ""
	}
	return *r
}

const ruleCols = `r.id, r.name, rp.name, r.min_severity, r.min_cvss::float8, r.fix, r.include_unknown, r.scope, r.action, r.enabled, r.created_at, r.updated_at`

func scanRule(row pgx.Row) (Rule, error) {
	var r Rule
	err := row.Scan(&r.ID, &r.Name, &r.Repository, &r.MinSeverity, &r.MinCVSS, &r.Fix, &r.IncludeUnknown, &r.Scope, &r.Action, &r.Enabled, &r.CreatedAt, &r.UpdatedAt)
	return r, err
}

const exceptionCols = `x.id, rp.name, x.format, x.package, x.versions, x.advisory_id, x.reason, x.approved_by, x.expires_at, x.created_at`

func scanException(row pgx.Row) (Exception, error) {
	var x Exception
	err := row.Scan(&x.ID, &x.Repository, &x.Format, &x.Package, &x.Versions, &x.AdvisoryID, &x.Reason, &x.ApprovedBy, &x.ExpiresAt, &x.CreatedAt)
	return x, err
}

// reload reads rules, exceptions and whitelist entries into memory.
func (e *Engine) reload(ctx context.Context) error {
	rows, _ := e.pool.Query(ctx, `SELECT `+ruleCols+` FROM policy_rule r LEFT JOIN repository rp ON rp.id = r.repo_id ORDER BY r.id`)
	rules, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Rule, error) { return scanRule(r) })
	if err != nil {
		return err
	}
	rows, _ = e.pool.Query(ctx, `SELECT `+exceptionCols+` FROM policy_exception x LEFT JOIN repository rp ON rp.id = x.repo_id ORDER BY x.id`)
	exceptions, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Exception, error) { return scanException(r) })
	if err != nil {
		return err
	}
	rows, _ = e.pool.Query(ctx, `SELECT rp.name, w.package, w.versions FROM whitelist_entry w JOIN repository rp ON rp.id = w.repo_id ORDER BY w.id`)
	lists := map[string][]WhitelistEntry{}
	var name string
	var en WhitelistEntry
	if _, err := pgx.ForEachRow(rows, []any{&name, &en.Package, &en.Versions}, func() error {
		lists[name] = append(lists[name], en)
		return nil
	}); err != nil {
		return err
	}
	e.mu.Lock()
	e.rules, e.exceptions, e.whitelists = rules, exceptions, lists
	e.mu.Unlock()
	return nil
}

// change runs f in a transaction with its audit entry, then reloads.
func (e *Engine) change(ctx context.Context, f func(tx pgx.Tx) error) error {
	if err := pgx.BeginFunc(ctx, e.pool, f); err != nil {
		return err
	}
	return e.reload(ctx)
}

// repoID resolves an optional repository name; "" or nil is NULL.
func repoID(ctx context.Context, tx pgx.Tx, name *string, field string, bad map[string]string) any {
	if name == nil || *name == "" {
		return nil
	}
	var id int64
	var typ string
	if err := tx.QueryRow(ctx, `SELECT id, type FROM repository WHERE name = $1`, *name).Scan(&id, &typ); err != nil {
		bad[field] = "no such repository"
		return nil
	}
	if typ == "group" { // decisions are made for the member that serves
		bad[field] = "must be a hosted or proxy repository"
		return nil
	}
	return id
}

// Rules lists the rules.
func (e *Engine) Rules(ctx context.Context) ([]Rule, error) {
	rows, _ := e.pool.Query(ctx, `SELECT `+ruleCols+` FROM policy_rule r LEFT JOIN repository rp ON rp.id = r.repo_id ORDER BY r.name`)
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Rule, error) { return scanRule(r) })
}

func (r *Rule) validate(bad map[string]string) {
	r.Name = strings.TrimSpace(r.Name)
	if r.Name == "" {
		bad["name"] = "required"
	}
	if r.MinSeverity != nil && *r.MinSeverity == "" {
		r.MinSeverity = nil
	}
	if r.MinSeverity != nil && severityRank[*r.MinSeverity] == 0 {
		bad["min_severity"] = "must be LOW, MEDIUM, HIGH or CRITICAL"
	}
	if r.MinCVSS != nil && (*r.MinCVSS < 0 || *r.MinCVSS > 10) {
		bad["min_cvss"] = "must be between 0 and 10"
	}
	if r.MinSeverity == nil && r.MinCVSS == nil {
		bad["min_severity"] = "set a severity or a CVSS threshold"
	}
	if r.Fix == "" {
		r.Fix = "any"
	}
	if r.Fix != "any" && r.Fix != "available" && r.Fix != "none" {
		bad["fix"] = "must be any, available or none"
	}
	if r.Action != Block && r.Action != Warn {
		bad["action"] = "must be block or warn"
	}
	if r.Scope == "" {
		r.Scope = "packages"
	}
	if r.Scope != "packages" && r.Scope != "images" && r.Scope != "all" {
		bad["scope"] = "must be packages, images or all"
	}
}

// SaveRule creates (id 0) or replaces a rule.
func (e *Engine) SaveRule(ctx context.Context, id int64, in Rule, ev audit.Entry) (Rule, error) {
	bad := map[string]string{}
	in.validate(bad)
	var out Rule
	err := e.change(ctx, func(tx pgx.Tx) error {
		rid := repoID(ctx, tx, in.Repository, "repository", bad)
		if len(bad) > 0 {
			return &ValidationError{bad}
		}
		args := []any{in.Name, rid, in.MinSeverity, in.MinCVSS, in.Fix, in.IncludeUnknown, in.Action, in.Enabled, in.Scope}
		var err error
		if id == 0 {
			err = tx.QueryRow(ctx, `INSERT INTO policy_rule (name, repo_id, min_severity, min_cvss, fix, include_unknown, action, enabled, scope)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING id`, args...).Scan(&id)
			ev.Action = "policy.rule.create"
		} else {
			var tag pgconn.CommandTag
			tag, err = tx.Exec(ctx, `UPDATE policy_rule SET name = $1, repo_id = $2, min_severity = $3, min_cvss = $4, fix = $5,
				include_unknown = $6, action = $7, enabled = $8, scope = $9, updated_at = now() WHERE id = $10`, append(args, id)...)
			if err == nil && tag.RowsAffected() == 0 {
				return ErrNotFound
			}
			ev.Action = "policy.rule.update"
		}
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			return ErrDuplicate
		}
		if err != nil {
			return err
		}
		out, err = scanRule(tx.QueryRow(ctx, `SELECT `+ruleCols+` FROM policy_rule r LEFT JOIN repository rp ON rp.id = r.repo_id WHERE r.id = $1`, id))
		if err != nil {
			return err
		}
		ev.TargetType, ev.TargetID, ev.Details = "policy_rule", fmt.Sprint(id), out
		return audit.Write(ctx, tx, ev)
	})
	return out, err
}

// DeleteRule removes a rule.
func (e *Engine) DeleteRule(ctx context.Context, id int64, ev audit.Entry) error {
	return e.change(ctx, func(tx pgx.Tx) error {
		var name string
		if err := tx.QueryRow(ctx, `DELETE FROM policy_rule WHERE id = $1 RETURNING name`, id).Scan(&name); errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		ev.Action, ev.TargetType, ev.TargetID, ev.Details = "policy.rule.delete", "policy_rule", fmt.Sprint(id), map[string]string{"name": name}
		return audit.Write(ctx, tx, ev)
	})
}
