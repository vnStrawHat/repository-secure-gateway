package format

import (
	"net/http"
	"strings"

	"rsg/internal/platform/httpjson"
	"rsg/internal/repository/repo"
	"rsg/internal/storage/asset"
	"rsg/internal/supplychain/policy"
)

// Permit enforces the policy on a package download and writes the 403 when
// it blocks; it reports whether to serve.
func (s *Services) Permit(w http.ResponseWriter, r *http.Request, rc *RequestContext, holder *repo.Repository, c asset.Coord) bool {
	d, err := s.Enforce(r, rc, holder, c)
	if err != nil {
		s.WriteError(w, r, err)
		return false
	}
	if d.Action == policy.Block {
		httpjson.Error(w, http.StatusForbidden, "blocked by policy: "+strings.Join(d.Reasons, "; "), nil)
		return false
	}
	return true
}
