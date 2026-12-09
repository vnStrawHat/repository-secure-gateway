package format

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"rsg/internal/platform/db"
	"rsg/internal/platform/httpjson"
	"rsg/internal/repository/repo"
	"rsg/internal/repository/upstream"
	"rsg/internal/security/auth"
	"rsg/internal/security/authz"
	"rsg/internal/security/signing"
	"rsg/internal/storage/asset"
	"rsg/internal/storage/blob"
	"rsg/internal/supplychain/intel"
	"rsg/internal/supplychain/policy"
)

// Services are the core services format modules call (002 §3).
type Services struct {
	Log     *slog.Logger
	Pool    *pgxpool.Pool // audit rows
	Repos   *repo.Store
	Assets  *asset.Store
	Blobs   *blob.Manager
	Fetcher *upstream.Fetcher
	Policy  policy.Evaluator
	// Auth signs clients in (npm login, spec 035).
	Auth *auth.Service
	// Advisories lists the advisories of a package (npm audit); nil means none.
	Advisories func(ctx context.Context, ecosystem, key string) ([]intel.PackageAdvisory, error)
	// SigningKey returns the private key a repository signs its indexes
	// with (spec 041).
	SigningKey func(ctx context.Context, name string) (*signing.Private, error)
}

var (
	ErrNotFound = errors.New("not found")
	// ErrUnavailable matches every upstream failure; upstream.Reasons(err)
	// lists the client-safe reasons it carries (spec 035).
	ErrUnavailable = upstream.ErrUnavailable
)

// maxGroupDepth bounds group nesting; repo validation already rejects cycles.
const maxGroupDepth = 8

// Target is the policy target of a repository.
func Target(r *repo.Repository) policy.Target {
	return policy.Target{RepoID: r.ID, RepoName: r.Name, Format: r.Format}
}

// Can reports whether the request's principal holds action on rc.Repo for
// the request path (content scopes, spec 024).
func (rc *RequestContext) Can(action string) bool {
	return rc.Principal.Can(authz.Perm{Type: "repo", Format: rc.Repo.Format, Repo: rc.Repo.Name, Action: action, Path: rc.Path})
}

// Leaves returns the hosted and proxy repositories behind r in lookup order:
// r itself, or a group's members with nested groups expanded. Missing and
// offline members are skipped.
func (s *Services) Leaves(ctx context.Context, r *repo.Repository) ([]*repo.Repository, error) {
	var out []*repo.Repository
	seen := map[int64]bool{}
	var walk func(r *repo.Repository, depth int) error
	walk = func(r *repo.Repository, depth int) error {
		if seen[r.ID] || depth > maxGroupDepth || r.Status == "offline" {
			return nil
		}
		seen[r.ID] = true
		if r.Type != "group" {
			out = append(out, r)
			return nil
		}
		for _, name := range r.Members {
			m, err := s.Repos.Get(ctx, name)
			if errors.Is(err, repo.ErrNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			if err := walk(m, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	return out, walk(r, 0)
}

// WriteError maps content errors to responses.
func (s *Services) WriteError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		httpjson.Error(w, http.StatusNotFound, "not found", nil)
	case errors.Is(err, ErrUnavailable):
		s.Log.WarnContext(r.Context(), "upstream unavailable", "path", r.URL.Path, "err", err)
		httpjson.Error(w, http.StatusBadGateway, UnavailableText(err), nil)
	default:
		s.Log.ErrorContext(r.Context(), "content request failed", "path", r.URL.Path, "err", err)
		httpjson.Error(w, db.Status(err), "internal error", nil)
	}
}

// UnavailableText is the client message of an upstream failure: every
// failing proxy with its reason, never the upstream's address.
func UnavailableText(err error) string {
	if rs := upstream.Reasons(err); len(rs) > 0 {
		return "upstream unavailable: " + strings.Join(rs, "; ")
	}
	return "upstream unavailable"
}
