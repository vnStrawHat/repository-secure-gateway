package auth

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"

	"rsg/internal/security/audit"
)

// ErrBadCredentials is a refused username and password.
var ErrBadCredentials = errBadCredentials

// IssueToken signs a client in with a password and creates a user token for
// it (`npm login`, spec 035). A refusal is audited as a failed sign-in.
func (s *Service) IssueToken(r *http.Request, username, password, name string) (string, error) {
	p, err := s.byPassword(r.Context(), username, password)
	if errors.Is(err, errBadCredentials) {
		s.AuditFailure(r, username, map[string]string{"client": name})
		return "", err
	}
	if err != nil {
		return "", err
	}
	tok, hash := NewToken()
	err = pgx.BeginFunc(r.Context(), s.pool, func(tx pgx.Tx) error {
		var id int64
		if err := tx.QueryRow(r.Context(), `INSERT INTO user_token (user_id, name, token_hash, hint)
			VALUES ($1, $2, $3, $4) RETURNING id`, p.UserID, name, hash, tok[len(tok)-4:]).Scan(&id); err != nil {
			return err
		}
		return audit.Write(r.Context(), tx, auditEntry(r, p, "token.create", "token", strconv.FormatInt(id, 10), map[string]any{"name": name}))
	})
	return tok, err
}

// RevokeTokenValue deletes p's token with this value (`npm logout`). It
// reports whether there was one.
func (s *Service) RevokeTokenValue(ctx context.Context, r *http.Request, p *Principal, tok string) (bool, error) {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var id int64
		var name string
		if err := tx.QueryRow(ctx, `DELETE FROM user_token WHERE token_hash = $1 AND user_id = $2 RETURNING id, name`,
			sha(tok), p.UserID).Scan(&id, &name); err != nil {
			return err
		}
		return audit.Write(ctx, tx, auditEntry(r, p, "token.revoke", "token", strconv.FormatInt(id, 10), map[string]any{"name": name}))
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	s.Bump()
	return true, nil
}
