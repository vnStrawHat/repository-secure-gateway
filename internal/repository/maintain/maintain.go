// Package maintain runs repository maintenance actions (spec 050):
// invalidating a proxy's cached metadata and rebuilding indexes.
package maintain

import (
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"

	"rsg/internal/repository/format"
	"rsg/internal/repository/repo"
)

var (
	ErrNotFound      = errors.New("repository not found")
	ErrNotApplicable = errors.New("not available for this repository")
)

type Service struct {
	pool       *pgxpool.Pool
	repos      *repo.Store
	svc        *format.Services
	rebuilders map[string]format.Rebuilder // by format
	workers    int                         // content check (spec 052)
}

func New(pool *pgxpool.Pool, repos *repo.Store, svc *format.Services, rebuilders map[string]format.Rebuilder, workers int) *Service {
	return &Service{pool: pool, repos: repos, svc: svc, rebuilders: rebuilders, workers: max(workers, 1)}
}
