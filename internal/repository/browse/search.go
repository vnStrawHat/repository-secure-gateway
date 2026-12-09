// Package browse answers search across repositories and the per-repository
// tree with its detail pane (spec 022). Callers pass the ids of the hosted and
// proxy repositories the principal may see; this package never checks access.
package browse

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Query is a search request. Repos are the visible leaf repository ids after
// the repository filter; AllRepos are all visible ones (for the repository facet).
type Query struct {
	Q, Format       string
	Repos, AllRepos []int64
	Scope           Scope
	Limit, Offset   int
}

type Item struct {
	Repository     string     `json:"repository"`
	Format         string     `json:"format"`
	Namespace      string     `json:"namespace"`
	Name           string     `json:"name"`
	Version        string     `json:"version"`
	CreatedAt      time.Time  `json:"created_at"`
	LastDownloaded *time.Time `json:"last_downloaded"`
}

type Facet struct {
	Value string `json:"value"`
	Count int64  `json:"count"`
}

type File struct {
	Repository string `json:"repository"`
	Path       string `json:"path"`
	Size       int64  `json:"size"`
	Namespace  string `json:"namespace"`
	Name       string `json:"name"`
	Version    string `json:"version"`
}

type Result struct {
	Total  int64              `json:"total"`
	Items  []Item             `json:"items"`
	Facets map[string][]Facet `json:"facets"`
	File   *File              `json:"file,omitempty"`
}

var sha256RE = regexp.MustCompile(`^[0-9a-f]{64}$`)

// match is the WHERE clause on component c: $1 repo ids, $2 like pattern,
// $3 exact text, $4 sha256, $5 and $6 the scope.
var match = `c.repo_id = ANY($1) AND ` + Visible("c", 5) + ` AND (
	($4 = '' AND (lower(c.name) LIKE $2 OR c.version = $3)) OR
	($4 <> '' AND EXISTS (SELECT 1 FROM asset a WHERE a.component_id = c.id AND a.sha256 = $4)))`

// Search finds components by name substring, exact version or file sha256.
func Search(ctx context.Context, pool *pgxpool.Pool, q Query) (*Result, error) {
	if q.Limit <= 0 || q.Limit > 100 {
		q.Limit = 50
	}
	text := strings.TrimSpace(q.Q)
	sha := ""
	if sha256RE.MatchString(strings.ToLower(text)) {
		sha = strings.ToLower(text)
	}
	like := "%" + likeEscape(strings.ToLower(text)) + "%"
	args := func(repos []int64) []any { return append([]any{repos, like, text, sha}, q.Scope.args()...) }

	res := &Result{Items: []Item{}, Facets: map[string][]Facet{}}
	fmtCond := `($7 = '' OR p.format = $7)`
	err := pool.QueryRow(ctx, `SELECT count(*) FROM component c JOIN repository p ON p.id = c.repo_id WHERE `+match+` AND `+fmtCond,
		append(args(q.Repos), q.Format)...).Scan(&res.Total)
	if err != nil {
		return nil, err
	}
	rows, _ := pool.Query(ctx, `
		SELECT p.name, p.format, c.namespace, c.name, c.version, c.created_at,
		       (SELECT max(a.last_downloaded) FROM asset a WHERE a.component_id = c.id)
		FROM component c JOIN repository p ON p.id = c.repo_id
		WHERE `+match+` AND `+fmtCond+`
		ORDER BY lower(c.name), c.namespace, c.version DESC, p.name LIMIT $8 OFFSET $9`,
		append(args(q.Repos), q.Format, q.Limit, q.Offset)...)
	res.Items, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Item, error) {
		var it Item
		return it, row.Scan(&it.Repository, &it.Format, &it.Namespace, &it.Name, &it.Version, &it.CreatedAt, &it.LastDownloaded)
	})
	if err != nil {
		return nil, err
	}
	// Each facet ignores its own filter.
	if res.Facets["format"], err = facet(ctx, pool, `p.format`, `true`, args(q.Repos)); err != nil {
		return nil, err
	}
	if res.Facets["repository"], err = facet(ctx, pool, `p.name`, fmtCond, append(args(q.AllRepos), q.Format)); err != nil {
		return nil, err
	}
	if sha != "" {
		res.File, err = file(ctx, pool, q.Repos, sha, q.Scope)
	}
	return res, err
}

func facet(ctx context.Context, pool *pgxpool.Pool, col, cond string, args []any) ([]Facet, error) {
	rows, _ := pool.Query(ctx, `SELECT `+col+`, count(*) FROM component c JOIN repository p ON p.id = c.repo_id
		WHERE `+match+` AND `+cond+` GROUP BY 1 ORDER BY 2 DESC, 1 LIMIT 20`, args...)
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Facet, error) {
		var f Facet
		return f, row.Scan(&f.Value, &f.Count)
	})
}

func file(ctx context.Context, pool *pgxpool.Pool, repos []int64, sha string, sc Scope) (*File, error) {
	var f File
	err := pool.QueryRow(ctx, `
		SELECT p.name, a.path, a.size, coalesce(c.namespace, ''), coalesce(c.name, ''), coalesce(c.version, '')
		FROM asset a JOIN repository p ON p.id = a.repo_id LEFT JOIN component c ON c.id = a.component_id
		WHERE a.sha256 = $1 AND a.repo_id = ANY($2) AND `+fileVisible("a", 3)+` ORDER BY p.name, a.path LIMIT 1`,
		append([]any{sha, repos}, sc.args()...)...).
		Scan(&f.Repository, &f.Path, &f.Size, &f.Namespace, &f.Name, &f.Version)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return &f, err
}

func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}
