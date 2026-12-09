package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"rsg/internal/security/auth"
	"rsg/internal/security/secret"
)

type Store struct {
	pool *pgxpool.Pool
	box  *secret.Box

	mu    sync.Mutex
	cache map[string]*Repository // nil until loaded; dropped after every write
}

func NewStore(pool *pgxpool.Pool, box *secret.Box) *Store {
	return &Store{pool: pool, box: box}
}

// List returns all repositories sorted by name. Callers must not modify them.
func (s *Store) List(ctx context.Context) ([]*Repository, error) {
	m, err := s.all(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*Repository, 0, len(m))
	for _, r := range m {
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b *Repository) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// Get returns the named repository or ErrNotFound. Callers must not modify it.
func (s *Store) Get(ctx context.Context, name string) (*Repository, error) {
	m, err := s.all(ctx)
	if err != nil {
		return nil, err
	}
	if r := m[name]; r != nil {
		return r, nil
	}
	return nil, ErrNotFound
}

// UpstreamPassword opens the sealed proxy password of r ("" if none).
func (s *Store) UpstreamPassword(r *Repository) (string, error) {
	if r.Proxy == nil {
		return "", nil
	}
	return s.box.Open(r.Proxy.sealed)
}

// all holds the mutex across the load so a load that read pre-commit state
// cannot overwrite the clear that follows the commit.
func (s *Store) all(ctx context.Context) (map[string]*Repository, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cache == nil {
		m, err := load(ctx, s.pool, "")
		if err != nil {
			return nil, err
		}
		s.cache = m
	}
	return s.cache, nil
}

// AnonymousRepos lists the repositories that allow anonymous access (spec 049).
func (s *Store) AnonymousRepos(ctx context.Context) ([]auth.RepoRef, error) {
	m, err := s.all(ctx)
	var out []auth.RepoRef
	for _, r := range m {
		if r.Anonymous {
			out = append(out, auth.RepoRef{Name: r.Name, Format: r.Format})
		}
	}
	return out, err
}

// Invalidate drops the cache after a change made outside the store.
func (s *Store) Invalidate() { s.invalidate() }

func (s *Store) invalidate() {
	s.mu.Lock()
	s.cache = nil
	s.mu.Unlock()
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// stored is the shape of repository.config; Proxy.Password holds the sealed value.
type stored struct {
	Proxy            *Proxy   `json:"proxy,omitempty"`
	Hosted           *Hosted  `json:"hosted,omitempty"`
	Signing          *Signing `json:"signing,omitempty"`
	Apt              *Apt     `json:"apt,omitempty"`
	Intel            *Intel   `json:"intel,omitempty"`
	WhitelistEnabled bool     `json:"whitelist_enabled"`
	Anonymous        bool     `json:"anonymous,omitempty"`
}

// load reads the named repository, or all of them when name is "".
func load(ctx context.Context, q querier, name string) (map[string]*Repository, error) {
	rows, err := q.Query(ctx, `SELECT r.id, r.name, r.format, r.type, coalesce(b.name, ''), coalesce(r.blob_store_id, 0), r.status, r.config, r.cache_invalidated_at
		FROM repository r LEFT JOIN blob_store b ON b.id = r.blob_store_id WHERE $1 = '' OR r.name = $1`, name)
	if err != nil {
		return nil, err
	}
	m := map[string]*Repository{}
	for rows.Next() {
		r := &Repository{}
		var cfg []byte
		if err := rows.Scan(&r.ID, &r.Name, &r.Format, &r.Type, &r.BlobStore, &r.BlobStoreID, &r.Status, &cfg, &r.CacheInvalidatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		var c stored
		if err := json.Unmarshal(cfg, &c); err != nil {
			rows.Close()
			return nil, fmt.Errorf("repository %s: config: %w", r.Name, err)
		}
		if c.Proxy != nil {
			c.Proxy.sealed, c.Proxy.Password = c.Proxy.Password, ""
			c.Proxy.PasswordSet = c.Proxy.sealed != ""
		}
		r.Proxy, r.Hosted, r.Signing, r.Apt, r.Intel, r.WhitelistEnabled, r.Anonymous = c.Proxy, c.Hosted, c.Signing, c.Apt, c.Intel, c.WhitelistEnabled, c.Anonymous
		m[r.Name] = r
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = q.Query(ctx, `SELECT g.name, m.name FROM group_member gm
		JOIN repository g ON g.id = gm.group_id JOIN repository m ON m.id = gm.member_id
		WHERE $1 = '' OR g.name = $1 ORDER BY gm.group_id, gm.position`, name)
	if err != nil {
		return nil, err
	}
	var g, member string
	_, err = pgx.ForEachRow(rows, []any{&g, &member}, func() error {
		if r := m[g]; r != nil {
			r.Members = append(r.Members, member)
		}
		return nil
	})
	return m, err
}
