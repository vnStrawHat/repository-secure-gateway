package auth

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/jackc/pgx/v5"

	"rsg/internal/security/audit"
)

// EnsureInitialAdmin creates the first user (role admin) when users is
// empty. An empty password gets a random one written to
// <dataDir>/initial-admin-password; the returned path is "" otherwise.
func (s *Service) EnsureInitialAdmin(ctx context.Context, username, password, dataDir string) (created bool, pwFile string, err error) {
	var n int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&n); err != nil || n > 0 {
		return false, "", err
	}
	if password == "" {
		for password == "" || strings.HasPrefix(password, tokenPrefix) {
			password = randomString()[:24]
		}
		pwFile = filepath.Join(dataDir, "initial-admin-password")
		if err := os.WriteFile(pwFile, []byte(password+"\n"), 0o600); err != nil {
			return false, "", err
		}
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var id int64
		if err := tx.QueryRow(ctx, `INSERT INTO users (username, password_hash) VALUES ($1, $2) RETURNING id`,
			username, HashPassword(password)).Scan(&id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO user_role SELECT $1, id FROM role WHERE name = 'admin'`, id); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{Actor: "system", Action: "user.create", TargetType: "user",
			TargetID: username, Details: map[string]any{"initial_admin": true, "roles": []string{"admin"}}})
	})
	if err != nil {
		if pwFile != "" {
			os.Remove(pwFile)
		}
		return false, "", err
	}
	return true, pwFile, nil
}
