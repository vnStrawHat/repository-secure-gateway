// Package authz matches privileges against permissions and loads the
// effective privileges of a user (nested roles flattened) from the DB.
package authz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Privilege is one row of the privilege table.
type Privilege struct {
	Name, Type string
	Attrs      json.RawMessage
}

// Perm is a permission asked for by code. Type is "repo", "repo-admin" or
// "system"; repo types use Format, Repo, Action; system uses Area, Action.
// Path, when set, is the repository-relative request path that content scopes
// (a repo privilege's paths) must match; empty asks about the repository as a whole.
type Perm struct {
	Type, Format, Repo, Area, Action, Path string
}

// String is the form wildcard patterns match against.
func (p Perm) String() string {
	if p.Type == "system" {
		return "system:" + p.Area + ":" + p.Action
	}
	return p.Type + ":" + p.Format + ":" + p.Repo + ":" + p.Action
}

// Allows reports whether any privilege grants p.
func Allows(privs []Privilege, p Perm) bool {
	for _, pr := range privs {
		if grants(pr, p) {
			return true
		}
	}
	return false
}

// Scope reports which request paths the privileges granting any of perms
// (repository-level questions) confine the holder to: all when one of them
// is unscoped (no paths, a wildcard or a repo-admin privilege), else the
// union of their patterns (spec 034).
func Scope(privs []Privilege, perms ...Perm) (paths []string, all bool) {
	for _, pr := range privs {
		for _, p := range perms {
			p.Path = ""
			if !grants(pr, p) {
				continue
			}
			var a struct{ Paths []string }
			json.Unmarshal(pr.Attrs, &a)
			if pr.Type != "repo" || len(a.Paths) == 0 {
				return nil, true
			}
			paths = append(paths, a.Paths...)
			break
		}
	}
	return paths, false
}

func grants(pr Privilege, p Perm) bool {
	var a struct {
		Repo, Format, Area, Pattern string
		Actions, Paths              []string
	}
	if json.Unmarshal(pr.Attrs, &a) != nil {
		return false
	}
	switch {
	case pr.Type == "wildcard":
		return glob(a.Pattern, p.String())
	case pr.Type != p.Type:
		return false
	case pr.Type == "repo" || pr.Type == "repo-admin":
		return glob(a.Repo, p.Repo) && exactOrAny(a.Format, p.Format) && action(a.Actions, p.Action) && inScope(a.Paths, p.Path)
	case pr.Type == "system":
		return exactOrAny(a.Area, p.Area) && action(a.Actions, p.Action)
	}
	return false
}

// glob fails closed on an empty or bad pattern.
func glob(pattern, s string) bool {
	ok, err := path.Match(pattern, s)
	return pattern != "" && err == nil && ok
}

// inScope: no paths or no request path (a repository-level question) passes;
// otherwise one pattern must match.
func inScope(paths []string, p string) bool {
	if len(paths) == 0 || p == "" {
		return true
	}
	for _, pat := range paths {
		if PathMatch(pat, p) {
			return true
		}
	}
	return false
}

func exactOrAny(want, got string) bool {
	return want != "" && (want == "*" || want == got)
}

func action(actions []string, a string) bool {
	return a != "" && (slices.Contains(actions, "*") || slices.Contains(actions, a))
}

// Store loads effective privileges and caches them per generation.
type Store struct {
	pool *pgxpool.Pool
	mu   sync.Mutex
	// ponytail: unbounded map, one entry per user; fine
	// up to ~100k users, switch to an LRU if user counts grow past that.
	cache map[string]entry
}

type entry struct {
	gen   uint64
	privs []Privilege
}

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool, cache: map[string]entry{}}
}

// flatten expands the anchor roles through role_child; UNION stops on cycles.
// A privilege's shared scopes (spec 037) are resolved into its paths; a
// scope that no longer exists adds "/[]", which matches nothing.
const flatten = `
	UNION
	SELECT rc.child_id FROM role_child rc JOIN r ON rc.role_id = r.id
)
SELECT DISTINCT p.name, p.type, CASE WHEN jsonb_array_length(coalesce(p.attrs->'scopes', '[]')) = 0 THEN p.attrs
	ELSE jsonb_set(p.attrs, '{paths}', coalesce(p.attrs->'paths', '[]') || (
		SELECT coalesce(jsonb_agg(coalesce(x, '/[]')), '[]') FROM jsonb_array_elements_text(p.attrs->'scopes') n(name)
		LEFT JOIN content_scope s ON s.name = n.name LEFT JOIN unnest(s.paths) x ON true)) END
FROM r JOIN role_privilege rp ON rp.role_id = r.id JOIN privilege p ON p.id = rp.privilege_id`

const userQuery = `WITH RECURSIVE r(id) AS (
	SELECT ur.role_id FROM user_role ur JOIN users u ON u.id = ur.user_id
	WHERE ur.user_id = $1 AND u.status = 'active'` + flatten

// ForUser returns the privileges of an active user's roles and all their
// descendants, sorted by name. The result is shared: do not modify it.
func (s *Store) ForUser(ctx context.Context, userID int64, gen uint64) ([]Privilege, error) {
	return s.load(ctx, "u:"+strconv.FormatInt(userID, 10), gen, userQuery, userID)
}

func (s *Store) load(ctx context.Context, key string, gen uint64, query string, arg any) ([]Privilege, error) {
	s.mu.Lock()
	e, ok := s.cache[key]
	s.mu.Unlock()
	if ok && e.gen == gen {
		return e.privs, nil
	}
	rows, err := s.pool.Query(ctx, query, arg)
	if err != nil {
		return nil, err
	}
	privs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Privilege, error) {
		var p Privilege
		err := r.Scan(&p.Name, &p.Type, &p.Attrs)
		return p, err
	})
	if err != nil {
		return nil, err
	}
	// Names are unique, so DISTINCT already de-duplicated; sort in Go to
	// avoid depending on the DB collation.
	slices.SortFunc(privs, func(a, b Privilege) int { return strings.Compare(a.Name, b.Name) })
	s.mu.Lock()
	// Generations only grow: never replace a newer entry with an older one.
	if cur, ok := s.cache[key]; !ok || cur.gen <= gen {
		s.cache[key] = entry{gen, privs}
	}
	s.mu.Unlock()
	return privs, nil
}

// ErrCycle is returned when a role would become its own descendant.
var ErrCycle = errors.New("role cycle")

// SetRoleChildren replaces the children of roleID inside tx. On ErrCycle the
// rows are already written: the caller must roll back.
//
// ponytail: checked under tx's own view only; two concurrent transactions can
// each add half of a cycle. Flattening still terminates (UNION). Lock
// role_child in the caller if that ever matters.
func SetRoleChildren(ctx context.Context, tx pgx.Tx, roleID int64, children []int64) error {
	if slices.Contains(children, roleID) {
		return fmt.Errorf("role %d as its own child: %w", roleID, ErrCycle)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM role_child WHERE role_id = $1`, roleID); err != nil {
		return err
	}
	if len(children) == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `INSERT INTO role_child (role_id, child_id)
		SELECT $1, c FROM unnest($2::bigint[]) c ON CONFLICT DO NOTHING`, roleID, children); err != nil {
		return err
	}
	var cycle bool
	err := tx.QueryRow(ctx, `WITH RECURSIVE r(id) AS (
		SELECT child_id FROM role_child WHERE role_id = $1
		UNION
		SELECT rc.child_id FROM role_child rc JOIN r ON rc.role_id = r.id
	) SELECT EXISTS (SELECT 1 FROM r WHERE id = $1)`, roleID).Scan(&cycle)
	if err != nil {
		return err
	}
	if cycle {
		return fmt.Errorf("role %d reaches itself: %w", roleID, ErrCycle)
	}
	return nil
}
