package auth

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"rsg/internal/platform/httpjson"
	"rsg/internal/security/audit"
)

type tokenInfo struct {
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	Hint       string     `json:"hint"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  *time.Time `json:"expires_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
}

func (s *Service) listTokens(w http.ResponseWriter, r *http.Request, p *Principal) {
	rows, _ := s.pool.Query(r.Context(), `SELECT id, name, hint, created_at, expires_at, last_used_at
		FROM user_token WHERE user_id = $1 ORDER BY id`, p.UserID)
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[tokenInfo])
	if err != nil {
		s.internal(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusOK, list)
}

func (s *Service) createToken(w http.ResponseWriter, r *http.Request, p *Principal) {
	var in struct {
		Name        string `json:"name"`
		ExpiresDays int    `json:"expires_days"` // 0 = never
	}
	if !httpjson.Decode(w, r, &in) {
		return
	}
	if in.Name == "" || len(in.Name) > 100 || in.ExpiresDays < 0 {
		httpjson.Error(w, http.StatusBadRequest, "name (1-100 chars) required; expires_days must be >= 0", nil)
		return
	}
	var expires *time.Time
	if in.ExpiresDays > 0 {
		t := time.Now().AddDate(0, 0, in.ExpiresDays)
		expires = &t
	}
	tok, hash := NewToken()
	var id int64
	err := pgx.BeginFunc(r.Context(), s.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `INSERT INTO user_token (user_id, name, token_hash, hint, expires_at)
			VALUES ($1, $2, $3, $4, $5) RETURNING id`, p.UserID, in.Name, hash, tok[len(tok)-4:], expires).Scan(&id); err != nil {
			return err
		}
		return audit.Write(r.Context(), tx, auditEntry(r, p, "token.create", "token", strconv.FormatInt(id, 10),
			map[string]any{"name": in.Name, "expires_days": in.ExpiresDays}))
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		httpjson.Error(w, http.StatusConflict, "a token with this name exists", nil)
		return
	}
	if err != nil {
		s.internal(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusCreated, map[string]any{"id": id, "token": tok})
}

func (s *Service) revokeToken(w http.ResponseWriter, r *http.Request, p *Principal) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		httpjson.Error(w, http.StatusNotFound, "token not found", nil)
		return
	}
	err = pgx.BeginFunc(r.Context(), s.pool, func(tx pgx.Tx) error {
		var name string
		if err := tx.QueryRow(r.Context(), `DELETE FROM user_token WHERE id = $1 AND user_id = $2 RETURNING name`, id, p.UserID).Scan(&name); err != nil {
			return err
		}
		return audit.Write(r.Context(), tx, auditEntry(r, p, "token.revoke", "token", strconv.FormatInt(id, 10), map[string]any{"name": name}))
	})
	if errors.Is(err, pgx.ErrNoRows) {
		httpjson.Error(w, http.StatusNotFound, "token not found", nil)
		return
	}
	if err != nil {
		s.internal(w, r, err)
		return
	}
	s.Bump()
	w.WriteHeader(http.StatusNoContent)
}
