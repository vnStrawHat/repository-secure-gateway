package browse

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Node is one tree entry. Level is "namespace", "name", "version" or "file".
type Node struct {
	Level      string `json:"level"`
	Label      string `json:"label"`
	Namespace  string `json:"namespace"`
	Name       string `json:"name,omitempty"`
	Version    string `json:"version,omitempty"`
	Path       string `json:"path,omitempty"`
	Size       int64  `json:"size,omitempty"`
	Count      int64  `json:"count"`
	Repository string `json:"repository,omitempty"`
	// Action is set by the API on a version: the decision a client gets for it (spec 070).
	Action string `json:"action,omitempty"`
}

// At addresses a node: nothing set is the root; HasNS marks a namespace
// level (the empty namespace is valid).
type At struct {
	HasNS                    bool
	Namespace, Name, Version string
}

type Page struct {
	Total int64  `json:"total"`
	Nodes []Node `json:"nodes"`
}

// Children lists the children of at inside the leaf repositories (in lookup
// order: for a version present in several, the first one holds it), within sc.
func Children(ctx context.Context, pool *pgxpool.Pool, leaves []int64, sc Scope, at At, filter string, limit, offset int) (*Page, error) {
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	like := "%" + likeEscape(strings.ToLower(filter)) + "%"
	var sql string
	args := append([]any{leaves}, sc.args()...)
	in := `c.repo_id = ANY($1) AND ` + Visible("c", 2)
	switch {
	case !at.HasNS: // root: non-empty namespaces, and names without a namespace
		sql = `SELECT 'namespace', c.namespace, c.namespace, '', '', '', 0::bigint, count(DISTINCT c.name), ''
			FROM component c WHERE ` + in + ` AND c.namespace <> '' AND lower(c.name) LIKE $4 GROUP BY c.namespace
			UNION ALL
			SELECT 'name', c.name, '', c.name, '', '', 0, count(DISTINCT c.version), ''
			FROM component c WHERE ` + in + ` AND c.namespace = '' AND lower(c.name) LIKE $4 GROUP BY c.name`
		args = append(args, like)
	case at.Name == "":
		sql = `SELECT 'name', c.name, c.namespace, c.name, '', '', 0::bigint, count(DISTINCT c.version), ''
			FROM component c WHERE ` + in + ` AND c.namespace = $4 AND lower(c.name) LIKE $5 GROUP BY c.namespace, c.name`
		args = append(args, at.Namespace, like)
	case at.Version == "":
		sql = `SELECT DISTINCT ON (c.version) 'version', c.version, c.namespace, c.name, c.version, '', 0::bigint,
			(SELECT count(*) FROM asset a WHERE a.component_id = c.id), p.name
			FROM component c JOIN repository p ON p.id = c.repo_id
			WHERE ` + in + ` AND c.namespace = $4 AND c.name = $5
			ORDER BY c.version, array_position($1, c.repo_id)`
		args = append(args, at.Namespace, at.Name)
	default:
		sql = `SELECT 'file', substring(a.path from '[^/]*$'), c.namespace, c.name, c.version, a.path, a.size, 0::bigint, p.name
			FROM asset a JOIN component c ON c.id = a.component_id JOIN repository p ON p.id = a.repo_id
			WHERE c.id = (SELECT c.id FROM component c WHERE ` + in + ` AND c.namespace = $4 AND c.name = $5 AND c.version = $6
			              ORDER BY array_position($1, c.repo_id) LIMIT 1)`
		args = append(args, at.Namespace, at.Name, at.Version)
	}
	page := &Page{}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM (`+sql+`) t`, args...).Scan(&page.Total); err != nil {
		return nil, err
	}
	n := len(args)
	rows, _ := pool.Query(ctx, fmt.Sprintf(`SELECT * FROM (%s) t ORDER BY 2 LIMIT $%d OFFSET $%d`, sql, n+1, n+2), append(args, limit, offset)...)
	var err error
	page.Nodes, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Node, error) {
		var n Node
		return n, row.Scan(&n.Level, &n.Label, &n.Namespace, &n.Name, &n.Version, &n.Path, &n.Size, &n.Count, &n.Repository)
	})
	return page, err
}
