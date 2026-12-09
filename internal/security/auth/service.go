// Package auth authenticates requests (local passwords, user tokens,
// cookie sessions) and owns the security generation (spec 008).
package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"rsg/internal/security/authz"
)

const (
	tokenPrefix   = "rsg_"
	sessionCookie = "rsg_session"
	sessionMaxAge = 12 * time.Hour
	sessionIdle   = 30 * time.Minute
	tokenTTL      = time.Minute
	passwordTTL   = 5 * time.Minute
	refuseTTL     = 30 * time.Second
	sessionTTL    = time.Minute
	cacheMax      = 10000
)

// errBadCredentials means the client sent credentials that do not authenticate.
var errBadCredentials = errors.New("bad credentials")

type Service struct {
	pool    *pgxpool.Pool
	authz   *authz.Store
	log     *slog.Logger
	gen     atomic.Uint64
	hmacKey []byte // per process: the cache never outlives it

	mu    sync.Mutex
	cache map[string]entry

	// AnonymousRepos lists the repositories that allow anonymous browse and
	// read (spec 049); nil means none.
	AnonymousRepos func(ctx context.Context) ([]RepoRef, error)

	external ExternalLogin        // password sign-in through providers (spec 025); nil = local only
	refused  map[string]time.Time // external password refusals by credential key, until
}

// RepoRef names a repository.
type RepoRef struct{ Name, Format string }

// ExternalLogin signs a user in with a password through identity providers,
// provisioning them; it returns the user id and the provider name. Errors
// wrapping external.ErrRejected are refusals, others provider failures.
type ExternalLogin interface {
	Login(ctx context.Context, username, password string) (int64, string, error)
}

// SetExternal installs the provider hook. Call before serving.
func (s *Service) SetExternal(x ExternalLogin) { s.external = x }

func New(pool *pgxpool.Pool, az *authz.Store, log *slog.Logger) *Service {
	key := make([]byte, 32)
	rand.Read(key)
	s := &Service{pool: pool, authz: az, log: log, hmacKey: key, cache: map[string]entry{}, refused: map[string]time.Time{}}
	s.gen.Store(1)
	return s
}

// Bump invalidates every cached authentication and privilege set. Call it
// after the transaction that changed security data has committed.
func (s *Service) Bump() { s.gen.Add(1) }

func (s *Service) Generation() uint64 { return s.gen.Load() }
