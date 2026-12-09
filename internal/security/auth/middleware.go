package auth

import (
	"errors"
	"net/http"
	"strings"

	"rsg/internal/platform/db"
	"rsg/internal/platform/httpjson"
)

// authenticate resolves the request's principal. errBadCredentials means
// the request carried credentials that failed; clearCookie means a stale
// session cookie was ignored.
func (s *Service) authenticate(r *http.Request) (p *Principal, clearCookie bool, err error) {
	ctx := r.Context()
	if h := r.Header.Get("Authorization"); h != "" {
		if user, pw, ok := r.BasicAuth(); ok {
			if strings.HasPrefix(pw, tokenPrefix) {
				p, err = s.byToken(ctx, pw) // username is ignored with a token
			} else {
				p, err = s.byPassword(ctx, user, pw)
			}
			return p, false, err
		}
		if tok, ok := strings.CutPrefix(h, "Bearer "); ok && strings.HasPrefix(tok, tokenPrefix) {
			p, err = s.byToken(ctx, tok)
			return p, false, err
		}
		return nil, false, errBadCredentials
	}
	if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
		p, err := s.bySession(ctx, c.Value)
		if err == nil {
			return p, false, nil
		}
		if !errors.Is(err, errBadCredentials) {
			return nil, false, err
		}
		clearCookie = true // stale cookie: treat as absent
	}
	p, err = s.anonymous(ctx)
	return p, clearCookie, err
}

// Middleware puts the principal in the request context. Bad Basic/Bearer
// credentials get 401; challenge adds WWW-Authenticate (client routes only).
func (s *Service) Middleware(challenge bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, clearCookie, err := s.authenticate(r)
			if errors.Is(err, errBadCredentials) {
				if challenge {
					w.Header().Set("WWW-Authenticate", `Basic realm="rsg"`)
				}
				httpjson.Error(w, http.StatusUnauthorized, "invalid credentials", nil)
				return
			}
			if err != nil {
				s.log.ErrorContext(r.Context(), "authentication failed", "err", err)
				httpjson.Error(w, db.Status(err), "internal error", nil)
				return
			}
			if clearCookie {
				http.SetCookie(w, &http.Cookie{Name: sessionCookie, Path: "/", MaxAge: -1, HttpOnly: true})
			}
			next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), p)))
		})
	}
}

var cop = http.NewCrossOriginProtection()

// API wraps an /api/v1 handler: cross-origin protection for cookie-driven
// browsers, then authentication (no Basic challenge).
func (s *Service) API(h http.Handler) http.Handler { return cop.Handler(s.Middleware(false)(h)) }
