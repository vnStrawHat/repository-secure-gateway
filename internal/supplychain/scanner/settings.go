// Package scanner runs the Trivy CLI on images held by the registry and keeps
// its databases current with a periodic download (spec 031). Trivy never
// goes online itself: scans run offline against the downloaded databases.
package scanner

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"rsg/internal/security/audit"
)

const (
	settingKey = "scanner"
	statusKey  = "scanner.sync"
)

// Settings are the editable scanner settings.
type Settings struct {
	DBRepository     string `json:"db_repository"`
	JavaDBRepository string `json:"java_db_repository"`
}

func defaults() Settings {
	return Settings{DBRepository: "mirror.gcr.io/aquasec/trivy-db:2", JavaDBRepository: "mirror.gcr.io/aquasec/trivy-java-db:1"}
}

// SyncStatus is the outcome of the last database sync.
type SyncStatus struct {
	At      *time.Time        `json:"at"`
	Status  string            `json:"status"` // ok | failed | ""
	Error   string            `json:"error,omitempty"`
	Digests map[string]string `json:"digests,omitempty"` // db / java-db → layer digest in use
}

// ValidationError lists invalid fields.
type ValidationError struct{ Fields map[string]string }

func (e *ValidationError) Error() string { return "invalid scanner settings" }

// Scanner owns the Trivy binary, its cache directory and databases.
type Scanner struct {
	pool   *pgxpool.Pool
	log    *slog.Logger
	bin    string // trivy binary
	dir    string // data_dir/scanner: Trivy's cache directory
	tmp    string // data_dir/tmp
	client func() (*http.Client, error)

	mu sync.RWMutex // scans read, database swaps write
}

// New returns the scanner; dir is created.
func New(pool *pgxpool.Pool, log *slog.Logger, bin, dir, tmp string, client func() (*http.Client, error)) (*Scanner, error) {
	for _, d := range []string{dir, filepath.Join(dir, "work"), filepath.Join(dir, "home"), tmp} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			return nil, err
		}
	}
	if strings.ContainsAny(bin, `/\`) { // a relative path would resolve against the scanner's working directory
		var err error
		if bin, err = filepath.Abs(bin); err != nil {
			return nil, err
		}
	}
	return &Scanner{pool: pool, log: log, bin: bin, dir: dir, tmp: tmp, client: client}, nil
}

// Load returns the settings, defaults filled in.
func (s *Scanner) Load(ctx context.Context) (Settings, error) {
	v := defaults()
	var b []byte
	err := s.pool.QueryRow(ctx, `SELECT value FROM setting WHERE key = $1`, settingKey).Scan(&b)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &v)
	}
	return v, err
}

// refPattern is <registry host[:port]>/<repository path>:<tag>.
var refPattern = regexp.MustCompile(`^[a-zA-Z0-9.-]+(:[0-9]+)?(/[a-z0-9]+([._-][a-z0-9]+)*)+:[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)

// Save validates and stores the settings; audited.
func (s *Scanner) Save(ctx context.Context, in Settings, ev audit.Entry) (Settings, error) {
	in.DBRepository, in.JavaDBRepository = strings.TrimSpace(in.DBRepository), strings.TrimSpace(in.JavaDBRepository)
	bad := map[string]string{}
	for field, v := range map[string]string{"db_repository": in.DBRepository, "java_db_repository": in.JavaDBRepository} {
		if !refPattern.MatchString(v) {
			bad[field] = "must be <registry>/<repository>:<tag>"
		}
	}
	if len(bad) > 0 {
		return in, &ValidationError{bad}
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO setting (key, value) VALUES ($1, $2)
			ON CONFLICT (key) DO UPDATE SET value = $2, updated_at = now()`, settingKey, in); err != nil {
			return err
		}
		ev.Action, ev.TargetType, ev.TargetID, ev.Details = "settings.scanner.update", "setting", settingKey, in
		return audit.Write(ctx, tx, ev)
	})
	return in, err
}

func (s *Scanner) syncStatus(ctx context.Context) (SyncStatus, error) {
	var st SyncStatus
	var b []byte
	err := s.pool.QueryRow(ctx, `SELECT value FROM setting WHERE key = $1`, statusKey).Scan(&b)
	if errors.Is(err, pgx.ErrNoRows) {
		return st, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &st)
	}
	return st, err
}

func (s *Scanner) saveSyncStatus(ctx context.Context, st SyncStatus) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO setting (key, value) VALUES ($1, $2)
		ON CONFLICT (key) DO UPDATE SET value = $2, updated_at = now()`, statusKey, st)
	return err
}

// DBMeta is a database's metadata.json.
type DBMeta struct {
	Version      int        `json:"Version"`
	UpdatedAt    *time.Time `json:"UpdatedAt"`
	NextUpdate   *time.Time `json:"NextUpdate"`
	DownloadedAt *time.Time `json:"DownloadedAt"`
}

// Status is what the settings page shows.
type Status struct {
	Settings
	Trivy struct {
		Path    string `json:"path"`
		Version string `json:"version"`
		Error   string `json:"error,omitempty"`
	} `json:"trivy"`
	DB       *DBMeta    `json:"db"`      // nil: not downloaded
	JavaDB   *DBMeta    `json:"java_db"` // nil: not downloaded
	LastSync SyncStatus `json:"last_sync"`
}

// Status reports settings, the binary, the databases and the last sync.
func (s *Scanner) Status(ctx context.Context) (*Status, error) {
	var st Status
	var err error
	if st.Settings, err = s.Load(ctx); err != nil {
		return nil, err
	}
	if st.LastSync, err = s.syncStatus(ctx); err != nil {
		return nil, err
	}
	st.Trivy.Path = s.bin
	st.Trivy.Version, err = s.Version(ctx)
	if err != nil {
		st.Trivy.Error = err.Error()
	}
	st.DB, st.JavaDB = s.meta("db"), s.meta("java-db")
	return &st, nil
}

func (s *Scanner) meta(name string) *DBMeta {
	b, err := os.ReadFile(filepath.Join(s.dir, name, "metadata.json"))
	if err != nil {
		return nil
	}
	var m DBMeta
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	return &m
}

// Ready reports whether both databases are present.
func (s *Scanner) Ready() bool { return s.meta("db") != nil && s.meta("java-db") != nil }

// DBState reports whether both databases are present and when the older one
// was downloaded (for the overview alert).
func (s *Scanner) DBState() (bool, *time.Time) {
	db, java := s.meta("db"), s.meta("java-db")
	if db == nil || java == nil {
		return false, nil
	}
	at := db.DownloadedAt
	if at == nil || (java.DownloadedAt != nil && java.DownloadedAt.Before(*at)) {
		at = java.DownloadedAt
	}
	return true, at
}
