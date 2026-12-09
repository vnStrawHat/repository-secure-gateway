package blob

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"rsg/internal/security/audit"
)

// Opener builds a Store from a blob_store row (type + config JSON).
type Opener func(ctx context.Context, typ string, config json.RawMessage) (Store, error)

// Info is one configured blob store. Config may hold sealed secrets.
type Info struct {
	ID     int64
	Name   string
	Type   string
	Config json.RawMessage
	Store  Store
}

// ErrInUse: a repository or a blob still uses the store.
var ErrInUse = errors.New("blob store is in use")

// ErrExists: a store with this name exists.
var ErrExists = errors.New("blob store exists")

// Manager owns the configured stores and the blob table (spec 007).
type Manager struct {
	pool   *pgxpool.Pool
	open   Opener
	tmpDir string

	mu     sync.RWMutex
	byID   map[int64]*Info
	byName map[string]*Info
}

// DefaultStore is created when blob_store is empty.
const DefaultStore = "file-default"

// NewManager loads every blob store from the DB, creating DefaultStore
// (type file, at defaultPath) first if the table is empty.
func NewManager(ctx context.Context, pool *pgxpool.Pool, open Opener, defaultPath, tmpDir string) (*Manager, error) {
	cfg, _ := json.Marshal(map[string]string{"path": defaultPath})
	if _, err := pool.Exec(ctx, `INSERT INTO blob_store (name, type, config)
		SELECT $1, 'file', $2 WHERE NOT EXISTS (SELECT 1 FROM blob_store)`, DefaultStore, cfg); err != nil {
		return nil, err
	}
	rows, err := pool.Query(ctx, `SELECT id, name, type, config FROM blob_store ORDER BY id`)
	if err != nil {
		return nil, err
	}
	type row struct {
		id        int64
		name, typ string
		config    json.RawMessage
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		return x, r.Scan(&x.id, &x.name, &x.typ, &x.config)
	})
	if err != nil {
		return nil, err
	}
	m := &Manager{pool: pool, open: open, tmpDir: tmpDir, byID: map[int64]*Info{}, byName: map[string]*Info{}}
	for _, x := range list {
		s, err := open(ctx, x.typ, x.config)
		if err != nil {
			return nil, fmt.Errorf("blob store %q: %w", x.name, err)
		}
		m.put(&Info{ID: x.id, Name: x.name, Type: x.typ, Config: x.config, Store: s})
	}
	return m, nil
}

func (m *Manager) put(in *Info) {
	m.mu.Lock()
	m.byID[in.ID], m.byName[in.Name] = in, in
	m.mu.Unlock()
}

// All returns the stores sorted by id.
func (m *Manager) All() []*Info {
	m.mu.RLock()
	defer m.mu.RUnlock()
	all := make([]*Info, 0, len(m.byID))
	for _, in := range m.byID {
		all = append(all, in)
	}
	slices.SortFunc(all, func(a, b *Info) int { return cmp.Compare(a.ID, b.ID) })
	return all
}

func (m *Manager) ByID(id int64) (*Info, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	in, ok := m.byID[id]
	return in, ok
}

func (m *Manager) ByName(n string) (*Info, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	in, ok := m.byName[n]
	return in, ok
}

// Add opens and checks a new store, then saves it with its audit row in one
// transaction. Secrets in config must already be sealed.
func (m *Manager) Add(ctx context.Context, name, typ string, config json.RawMessage, ev audit.Entry) (*Info, error) {
	if _, ok := m.ByName(name); ok {
		return nil, ErrExists
	}
	s, err := m.open(ctx, typ, config)
	if err != nil {
		return nil, err
	}
	if err := s.Check(ctx); err != nil {
		return nil, fmt.Errorf("store check failed: %w", err)
	}
	in := &Info{Name: name, Type: typ, Config: config, Store: s}
	err = pgx.BeginFunc(ctx, m.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO blob_store (name, type, config) VALUES ($1, $2, $3) RETURNING id`,
			name, typ, config).Scan(&in.ID); err != nil {
			return err
		}
		ev.TargetType, ev.TargetID = "blob_store", name
		return audit.Write(ctx, tx, ev)
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return nil, ErrExists
	}
	if err != nil {
		return nil, err
	}
	m.put(in)
	return in, nil
}

// Remove deletes an unused store row with its audit row. Objects of a store
// that holds no blob rows are already gone, so nothing is deleted on disk.
func (m *Manager) Remove(ctx context.Context, name string, ev audit.Entry) error {
	in, ok := m.ByName(name)
	if !ok {
		return ErrNotFound
	}
	err := pgx.BeginFunc(ctx, m.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM blob_store WHERE id = $1`, in.ID); err != nil {
			return err
		}
		ev.TargetType, ev.TargetID = "blob_store", name
		return audit.Write(ctx, tx, ev)
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && (pg.Code == "23001" || pg.Code == "23503") {
		return ErrInUse
	}
	if err != nil {
		return err
	}
	m.mu.Lock()
	delete(m.byID, in.ID)
	delete(m.byName, in.Name)
	m.mu.Unlock()
	return nil
}

// Commit runs steps 2-3 of the write order inside the caller's transaction:
// upsert the blob row (row lock, refreshes last_touched), then move the temp
// copy to its final key. The caller writes the asset in the same tx and
// commits; on error it must roll back.
func (m *Manager) Commit(ctx context.Context, tx pgx.Tx, storeID int64, tw TempWriter) (sha256 string, size int64, err error) {
	sha256, size = tw.Sum()
	if _, err = tx.Exec(ctx, `INSERT INTO blob (store_id, sha256, size) VALUES ($1, $2, $3)
		ON CONFLICT (store_id, sha256) DO UPDATE SET last_touched = now()`, storeID, sha256, size); err != nil {
		return "", 0, err
	}
	if err = tw.Commit(ctx); err != nil {
		return "", 0, err
	}
	return sha256, size, nil
}
