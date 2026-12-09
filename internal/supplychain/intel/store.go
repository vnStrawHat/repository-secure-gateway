package intel

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	neturl "net/url"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"rsg/internal/platform/task"
	"rsg/internal/security/audit"
)

// allEcosystems are the ecosystems a source loads, in display order.
var allEcosystems = []string{"Maven", "npm", "PyPI", "Go", "Alpine", "Debian", "AlmaLinux", "Rocky Linux", "Ubuntu", "Red Hat"}

// staleAfter is the age after which a source's data is shown as stale.
const staleAfter = 24 * time.Hour // 001 §6.1 default

var (
	ErrNotFound     = errors.New("intel source not found")
	ErrNotEcosystem = errors.New("unknown ecosystem")
)

// ValidationError lists invalid fields of a source update.
type ValidationError struct{ Fields map[string]string }

func (e *ValidationError) Error() string { return "invalid intel source" }

// Service owns intel data: sources, loads, lookups and readiness (spec 017).
type Service struct {
	pool   *pgxpool.Pool
	log    *slog.Logger
	client func() (*http.Client, error) // outbound settings
	tmpDir string

	mu      sync.Mutex
	gen     int64           // bumped by every load; keys the lookup cache
	loaded  map[string]bool // ecosystems with an ok snapshot
	cache   map[cacheKey][]entry
	keys    map[string]map[string]bool // per ecosystem, the package keys with advisories
	warming map[string]bool            // key sets being read
	off     map[string]bool            // switched-off ecosystems (spec 047)
}

func New(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger, client func() (*http.Client, error), tmpDir string) (*Service, error) {
	s := &Service{pool: pool, log: log, client: client, tmpDir: tmpDir, loaded: map[string]bool{}, cache: map[cacheKey][]entry{}, keys: map[string]map[string]bool{}, warming: map[string]bool{}, off: map[string]bool{}}
	rows, _ := pool.Query(ctx, `SELECT DISTINCT ecosystem FROM intel_snapshot WHERE status = 'ok'`)
	ecos, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return s, err
	}
	for _, e := range ecos {
		s.loaded[e] = true
	}
	rows, _ = pool.Query(ctx, `SELECT ecosystem FROM intel_ecosystem_disabled`)
	off, err := pgx.CollectRows(rows, pgx.RowTo[string])
	for _, e := range off {
		s.off[e] = true
	}
	return s, err
}

// Source is an intel source with the state of each ecosystem.
type Source struct {
	ID         int64             `json:"-"`
	Name       string            `json:"name"`
	Type       string            `json:"type"`
	Mode       string            `json:"mode"`
	Schedule   string            `json:"schedule"`
	BaseURL    string            `json:"base_url"`
	Ecosystems []EcosystemStatus `json:"ecosystems"`
}

// EcosystemStatus is the latest load of one ecosystem.
type EcosystemStatus struct {
	Ecosystem string     `json:"ecosystem"`
	Status    string     `json:"status"` // fresh | stale | failed | never | disabled
	Enabled   bool       `json:"enabled"`
	LoadedAt  *time.Time `json:"loaded_at"`
	Snapshot
}

// Snapshot is the outcome of one load.
type Snapshot struct {
	Records int    `json:"records"`
	Added   int    `json:"added"`
	Updated int    `json:"updated"`
	Removed int    `json:"removed"`
	Error   string `json:"error,omitempty"`
}

func taskName(source string) string { return "intel-sync:" + source }

const sourceCols = `s.id, s.name, s.type, s.mode, coalesce(t.schedule, ''), coalesce(s.config->>'base_url', '')`

func scanSource(row pgx.Row) (*Source, error) {
	var src Source
	err := row.Scan(&src.ID, &src.Name, &src.Type, &src.Mode, &src.Schedule, &src.BaseURL)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &src, err
}

func (s *Service) source(ctx context.Context, name string) (*Source, error) {
	return scanSource(s.pool.QueryRow(ctx, `SELECT `+sourceCols+` FROM intel_source s
		LEFT JOIN task t ON t.name = 'intel-sync:' || s.name WHERE s.name = $1`, name))
}

// Sources lists the sources with the latest load of each ecosystem.
func (s *Service) Sources(ctx context.Context) ([]*Source, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+sourceCols+` FROM intel_source s
		LEFT JOIN task t ON t.name = 'intel-sync:' || s.name ORDER BY s.name`)
	if err != nil {
		return nil, err
	}
	srcs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*Source, error) { return scanSource(r) })
	if err != nil {
		return nil, err
	}
	for _, src := range srcs {
		for _, eco := range allEcosystems {
			st := EcosystemStatus{Ecosystem: eco, Status: "never"}
			var status string
			var at time.Time
			err := s.pool.QueryRow(ctx, `SELECT status, loaded_at, record_count, added_count, updated_count, removed_count, error
				FROM intel_snapshot WHERE source_id = $1 AND ecosystem = $2 ORDER BY id DESC LIMIT 1`, src.ID, eco).
				Scan(&status, &at, &st.Records, &st.Added, &st.Updated, &st.Removed, &st.Error)
			switch {
			case errors.Is(err, pgx.ErrNoRows):
			case err != nil:
				return nil, err
			case status == "failed":
				st.Status, st.LoadedAt = "failed", &at
			case time.Since(at) > staleAfter:
				st.Status, st.LoadedAt = "stale", &at
			default:
				st.Status, st.LoadedAt = "fresh", &at
			}
			if st.Enabled = s.Enabled(eco); !st.Enabled {
				st.Status = "disabled"
			}
			src.Ecosystems = append(src.Ecosystems, st)
		}
	}
	return srcs, nil
}

// SourceUpdate is the editable part of a source.
type SourceUpdate struct {
	Mode     string `json:"mode"`
	Schedule string `json:"schedule"`
	BaseURL  string `json:"base_url"`
}

// UpdateSource changes mode, schedule and base URL; scheduled syncs run only
// in online mode.
func (s *Service) UpdateSource(ctx context.Context, name string, in SourceUpdate, ev audit.Entry) error {
	bad := map[string]string{}
	if in.Mode != "online" && in.Mode != "import" {
		bad["mode"] = "must be online or import"
	}
	if task.ValidSchedule(in.Schedule) != nil {
		bad["schedule"] = "must be a 5-field cron schedule"
	}
	if u, err := neturl.Parse(in.BaseURL); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		bad["base_url"] = "must be an http(s) URL"
	}
	if len(bad) > 0 {
		return &ValidationError{bad}
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE intel_source SET mode = $2, config = jsonb_set(config, '{base_url}', to_jsonb($3::text))
			WHERE name = $1`, name, in.Mode, in.BaseURL)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		if err := task.SetSchedule(ctx, tx, taskName(name), in.Schedule, in.Mode == "online"); err != nil {
			return err
		}
		ev.Action, ev.TargetType, ev.TargetID, ev.Details = "intel.source.update", "intel_source", name, in
		return audit.Write(ctx, tx, ev)
	})
}

// named reports whether a repository names a distribution ecosystem for
// its advisories; scheduled syncs load only those (spec 046).
func (s *Service) named(ctx context.Context, ecosystem string) bool {
	var ok bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM repository WHERE config->'intel'->>'ecosystem' = $1)`, ecosystem).Scan(&ok)
	return err != nil || ok // when unsure, load
}

// EnsureLoaded queues a sync of a distribution ecosystem a repository
// names, when it has no data yet, from every online source.
func (s *Service) EnsureLoaded(ctx context.Context, ecosystem string) error {
	s.mu.Lock()
	skip := s.loaded[ecosystem] || s.off[ecosystem]
	s.mu.Unlock()
	if !IsDistro(ecosystem) || skip {
		return nil
	}
	return s.queueSync(ctx, ecosystem)
}

// RequestSync queues a sync of one ecosystem, or all when ecosystem is "".
func (s *Service) RequestSync(ctx context.Context, name, ecosystem string) error {
	src, err := s.source(ctx, name)
	if err != nil {
		return err
	}
	if ecosystem != "" && !known(ecosystem) {
		return ErrNotEcosystem
	}
	if ecosystem != "" && !s.Enabled(ecosystem) {
		return ErrDisabled
	}
	return task.Enqueue(ctx, s.pool, "intel-sync", SyncPayload{Source: src.Name, Ecosystem: ecosystem})
}

func known(ecosystem string) bool {
	for _, e := range allEcosystems {
		if e == ecosystem {
			return true
		}
	}
	return false
}
