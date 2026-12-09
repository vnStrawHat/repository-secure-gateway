// Package cleanup stores cleanup policies and removes the components they
// match (spec 023). Blobs are left to blob-gc.
package cleanup

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"rsg/internal/security/audit"
)

var (
	ErrNotFound = errors.New("cleanup policy not found")
	ErrExists   = errors.New("a cleanup policy with this name exists")
)

// ValidationError maps field names to messages.
type ValidationError struct{ Fields map[string]string }

func (e *ValidationError) Error() string { return "invalid cleanup policy" }

type Policy struct {
	Name               string   `json:"name"`
	Format             string   `json:"format"`
	Description        string   `json:"description"`
	LastDownloadedDays *int     `json:"last_downloaded_days"`
	PublishedDays      *int     `json:"published_days"`
	PathRegex          *string  `json:"path_regex"`
	ReleaseType        *string  `json:"release_type"` // prerelease | release
	Retain             *int     `json:"retain"`
	KeepRegex          *string  `json:"keep_regex"`
	Repositories       []string `json:"repositories"`
}

// Removed is what a run took out of one repository.
type Removed struct {
	Names   [][2]string // (namespace, name) of the removed components
	SHA256s []string    // content of their assets
}

type Store struct {
	pool *pgxpool.Pool
	// Reindex rewrites the indexes of a repository of a format after a run
	// removed components from it (specs 034, 036).
	Reindex map[string]func(ctx context.Context, repository string, removed Removed) error
}

func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// Formats that cleanup policies apply to.
var Formats = []string{"maven", "npm", "pypi", "go", "docker", "raw", "helm", "apk", "apt", "yum"}

var nameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

const selectPolicy = `SELECT p.name, p.format, p.description, p.last_downloaded_days, p.published_days, p.path_regex,
	p.release_type, p.retain, p.keep_regex,
	coalesce(array_agg(r.name ORDER BY r.name) FILTER (WHERE r.name IS NOT NULL), '{}')
	FROM cleanup_policy p LEFT JOIN cleanup_policy_repo pr ON pr.policy_id = p.id LEFT JOIN repository r ON r.id = pr.repo_id`

func scan(row pgx.CollectableRow) (Policy, error) {
	var p Policy
	return p, row.Scan(&p.Name, &p.Format, &p.Description, &p.LastDownloadedDays, &p.PublishedDays, &p.PathRegex,
		&p.ReleaseType, &p.Retain, &p.KeepRegex, &p.Repositories)
}

func (s *Store) List(ctx context.Context) ([]Policy, error) {
	rows, _ := s.pool.Query(ctx, selectPolicy+` GROUP BY p.id ORDER BY p.name`)
	return pgx.CollectRows(rows, scan)
}

func (s *Store) Get(ctx context.Context, name string) (*Policy, error) {
	rows, _ := s.pool.Query(ctx, selectPolicy+` WHERE p.name = $1 GROUP BY p.id`, name)
	p, err := pgx.CollectExactlyOneRow(rows, scan)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &p, err
}

// Save creates (create = true) or updates a policy; on update name and format are kept.
func (s *Store) Save(ctx context.Context, p Policy, create bool, e audit.Entry) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var id int64
		if !create {
			err := tx.QueryRow(ctx, `SELECT id, format FROM cleanup_policy WHERE name = $1 FOR UPDATE`, p.Name).Scan(&id, &p.Format)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			if err != nil {
				return err
			}
		}
		repoIDs, err := s.check(ctx, tx, &p)
		if err != nil {
			return err
		}
		if create {
			err = tx.QueryRow(ctx, `INSERT INTO cleanup_policy (name, format, description, last_downloaded_days, published_days, path_regex,
				release_type, retain, keep_regex) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING id`,
				p.Name, p.Format, p.Description, p.LastDownloadedDays, p.PublishedDays, p.PathRegex, p.ReleaseType, p.Retain, p.KeepRegex).Scan(&id)
			var pe *pgconn.PgError
			if errors.As(err, &pe) && pe.Code == "23505" {
				return ErrExists
			}
		} else {
			_, err = tx.Exec(ctx, `UPDATE cleanup_policy SET description = $2, last_downloaded_days = $3, published_days = $4,
				path_regex = $5, release_type = $6, retain = $7, keep_regex = $8, updated_at = now() WHERE id = $1`,
				id, p.Description, p.LastDownloadedDays, p.PublishedDays, p.PathRegex, p.ReleaseType, p.Retain, p.KeepRegex)
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM cleanup_policy_repo WHERE policy_id = $1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO cleanup_policy_repo (policy_id, repo_id) SELECT $1, unnest($2::bigint[])`, id, repoIDs); err != nil {
			return err
		}
		e.Action, e.TargetType, e.TargetID, e.Details = "cleanup_policy.update", "cleanup_policy", p.Name, p
		if create {
			e.Action = "cleanup_policy.create"
		}
		return audit.Write(ctx, tx, e)
	})
}

func (s *Store) Delete(ctx context.Context, name string, e audit.Entry) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM cleanup_policy WHERE name = $1`, name)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		e.Action, e.TargetType, e.TargetID = "cleanup_policy.delete", "cleanup_policy", name
		return audit.Write(ctx, tx, e)
	})
}

// check validates p and returns the ids of its repositories.
func (s *Store) check(ctx context.Context, tx pgx.Tx, p *Policy) ([]int64, error) {
	f := map[string]string{}
	if !nameRE.MatchString(p.Name) {
		f["name"] = "lowercase letters, digits, '.', '_' and '-', at most 64"
	}
	if !slices.Contains(Formats, p.Format) {
		f["format"] = "must be one of " + strings.Join(Formats, ", ")
	}
	if len(p.Description) > 500 {
		f["description"] = "at most 500 characters"
	}
	for k, v := range map[string]*int{"last_downloaded_days": p.LastDownloadedDays, "published_days": p.PublishedDays} {
		if v != nil && (*v < 1 || *v > 3650) {
			f[k] = "must be between 1 and 3650"
		}
	}
	if p.Retain != nil && (*p.Retain < 1 || *p.Retain > 1000) {
		f["retain"] = "must be between 1 and 1000"
	}
	switch {
	case p.ReleaseType == nil || *p.ReleaseType == "":
		p.ReleaseType = nil
	case p.Format == "docker" || p.Format == "raw" || p.Format == "apk" || p.Format == "apt" || p.Format == "yum":
		f["release_type"] = "not available for " + p.Format
	case *p.ReleaseType != "prerelease" && *p.ReleaseType != "release":
		f["release_type"] = "must be prerelease or release"
	}
	for field, re := range map[string]**string{"path_regex": &p.PathRegex, "keep_regex": &p.KeepRegex} {
		if *re != nil && **re == "" {
			*re = nil
		}
		if *re == nil {
			continue
		}
		// Postgres compiles the regex the run will use; a bad one fails here.
		if _, err := tx.Exec(ctx, `SAVEPOINT re`); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `SELECT '' ~ $1`, **re); err != nil {
			if _, err := tx.Exec(ctx, `ROLLBACK TO SAVEPOINT re`); err != nil {
				return nil, err
			}
			f[field] = "not a valid regular expression"
		}
	}
	if p.LastDownloadedDays == nil && p.PublishedDays == nil && p.PathRegex == nil && p.ReleaseType == nil && p.Retain == nil {
		f["criteria"] = "set at least one criterion"
	}
	if p.Repositories == nil {
		p.Repositories = []string{}
	}
	var ids []int64
	for _, name := range p.Repositories {
		var id int64
		err := tx.QueryRow(ctx, `SELECT id FROM repository WHERE name = $1 AND format = $2 AND type IN ('hosted', 'proxy')`, name, p.Format).Scan(&id)
		if err != nil {
			f["repositories"] = name + " is not a hosted or proxy repository of format " + p.Format
			continue
		}
		ids = append(ids, id)
	}
	if len(f) > 0 {
		return nil, &ValidationError{Fields: f}
	}
	return ids, nil
}
