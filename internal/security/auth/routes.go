package auth

import (
	"net/http"

	"rsg/internal/platform/db"
	"rsg/internal/platform/httpjson"
	"rsg/internal/platform/server"
)

// Routes mounts the M3 /api/v1 routes. Cookie-driven unsafe requests are
// checked by the stdlib cross-origin protection.
func (s *Service) Routes(mux server.Mux) {
	api := func(h http.HandlerFunc) http.Handler { return s.API(h) }
	user := func(h func(http.ResponseWriter, *http.Request, *Principal)) http.Handler {
		return api(func(w http.ResponseWriter, r *http.Request) {
			p := From(r.Context())
			if p == nil || p.Anonymous {
				httpjson.Error(w, http.StatusUnauthorized, "sign in required", nil)
				return
			}
			h(w, r, p)
		})
	}
	mux.Handle("POST /api/v1/session", api(s.login))
	mux.Handle("DELETE /api/v1/session", api(s.logout))
	mux.Handle("GET /api/v1/me", api(s.me))
	mux.Handle("PUT /api/v1/me/password", user(s.changePassword))
	mux.Handle("GET /api/v1/me/tokens", user(s.listTokens))
	mux.Handle("POST /api/v1/me/tokens", user(s.createToken))
	mux.Handle("DELETE /api/v1/me/tokens/{id}", user(s.revokeToken))
}

func (s *Service) internal(w http.ResponseWriter, r *http.Request, err error) {
	s.log.ErrorContext(r.Context(), "request failed", "err", err)
	httpjson.Error(w, db.Status(err), "internal error", nil)
}
