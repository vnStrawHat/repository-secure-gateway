package auth

import (
	"net/http"

	"github.com/jackc/pgx/v5"

	"rsg/internal/security/authz"

	"rsg/internal/platform/httpjson"
	"rsg/internal/security/audit"
)

func (s *Service) me(w http.ResponseWriter, r *http.Request) {
	p := From(r.Context())
	if p == nil {
		httpjson.Error(w, http.StatusUnauthorized, "sign in required", nil)
		return
	}
	names := make([]string, 0, len(p.Privs))
	for _, pr := range p.Privs {
		names = append(names, pr.Name)
	}
	system := []string{}
	for _, area := range Areas {
		for _, action := range []string{"read", "edit"} {
			if p.Can(authz.Perm{Type: "system", Area: area, Action: action}) {
				system = append(system, area+":"+action)
			}
		}
	}
	source := "" // anonymous has none; external users have no password here (spec 025)
	if !p.Anonymous {
		s.pool.QueryRow(r.Context(), `SELECT source FROM users WHERE id = $1`, p.UserID).Scan(&source)
	}
	httpjson.Write(w, http.StatusOK, map[string]any{"username": p.Username, "anonymous": p.Anonymous, "source": source, "privileges": names, "system": system})
}

// Areas are the system privilege areas. /me reports on each, so the UI can hide what the
// user cannot use (spec 013 "API additions").
var Areas = []string{"repositories", "blobstores", "settings", "users", "roles", "audit", "tasks", "intel", "policy"}

func (s *Service) changePassword(w http.ResponseWriter, r *http.Request, p *Principal) {
	var in struct{ Current, New string }
	if !httpjson.Decode(w, r, &in) {
		return
	}
	if err := CheckPassword(in.New); err != nil {
		httpjson.Error(w, http.StatusBadRequest, "new password "+err.Error(), nil)
		return
	}
	var hash *string
	if err := s.pool.QueryRow(r.Context(), `SELECT password_hash FROM users WHERE id = $1 AND source = 'local'`, p.UserID).Scan(&hash); err != nil || hash == nil {
		httpjson.Error(w, http.StatusBadRequest, "password cannot be changed for this user", nil)
		return
	}
	if ok, err := VerifyPassword(*hash, in.Current); err != nil || !ok {
		httpjson.Error(w, http.StatusForbidden, "current password is wrong", nil)
		return
	}
	keep := []byte{} // the caller's own session stays signed in
	if c, err := r.Cookie(sessionCookie); err == nil {
		keep = sha(c.Value)
	}
	err := pgx.BeginFunc(r.Context(), s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `UPDATE users SET password_hash = $2 WHERE id = $1`, p.UserID, HashPassword(in.New)); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `DELETE FROM session WHERE user_id = $1 AND id_hash <> $2`, p.UserID, keep); err != nil {
			return err
		}
		return audit.Write(r.Context(), tx, auditEntry(r, p, "user.password.change", "user", p.Username, nil))
	})
	if err != nil {
		s.internal(w, r, err)
		return
	}
	s.Bump()
	w.WriteHeader(http.StatusNoContent)
}
