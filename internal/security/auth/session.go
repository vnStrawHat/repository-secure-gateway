package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"rsg/internal/platform/httpjson"
)

func (s *Service) login(w http.ResponseWriter, r *http.Request) {
	var in struct{ Username, Password string }
	if !httpjson.Decode(w, r, &in) {
		return
	}
	p, err := s.byPassword(r.Context(), in.Username, in.Password)
	if errors.Is(err, errBadCredentials) {
		s.AuditFailure(r, in.Username, nil)
		httpjson.Error(w, http.StatusUnauthorized, "invalid username or password", nil)
		return
	}
	if err != nil {
		s.internal(w, r, err)
		return
	}
	if err := s.StartSession(w, r, p.UserID, p.Username, nil); err != nil {
		s.internal(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// StartSession opens a UI session for a signed-in user: the session row, the
// cookie, last_login_at and the auth.login audit entry (details may name the
// provider). Browser sign-in flows of specs 025–027 share it.
func (s *Service) StartSession(w http.ResponseWriter, r *http.Request, userID int64, username string, details any) error {
	id := randomString()
	if _, err := s.pool.Exec(r.Context(), `INSERT INTO session (id_hash, user_id, expires_at) VALUES ($1, $2, $3)`,
		sha(id), userID, time.Now().Add(sessionMaxAge)); err != nil {
		return err
	}
	s.pool.Exec(r.Context(), `UPDATE users SET last_login_at = now() WHERE id = $1`, userID)
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: id, Path: "/", MaxAge: int(sessionMaxAge.Seconds()),
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: Secure(r),
	})
	s.audit(r, &Principal{UserID: userID, Username: username}, "auth.login", "user", username, details)
	return nil
}

// Secure reports whether the request came over TLS (directly or through a
// trusted proxy: the header only survives from trusted proxies).
func Secure(r *http.Request) bool {
	return r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
}

// AuditFailure records a refused sign-in (auth.login.failed).
func (s *Service) AuditFailure(r *http.Request, username string, details any) {
	if len(username) > 100 {
		username = username[:100]
	}
	s.audit(r, nil, "auth.login.failed", "user", username, details)
}

func (s *Service) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
		h := sha(c.Value)
		if _, err := s.pool.Exec(r.Context(), `DELETE FROM session WHERE id_hash = $1`, h); err != nil {
			s.internal(w, r, err)
			return
		}
		s.cacheDel("s:" + fmt.Sprintf("%x", h))
		s.audit(r, From(r.Context()), "auth.logout", "", "", nil)
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Path: "/", MaxAge: -1, HttpOnly: true})
	w.WriteHeader(http.StatusNoContent)
}

// DeleteExpiredSessions is part of the db-maintenance task.
func (s *Service) DeleteExpiredSessions(ctx context.Context) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM session WHERE expires_at < now()
		OR last_seen_at < now() - $1 * interval '1 second'`, sessionIdle.Seconds())
	return tag.RowsAffected(), err
}
