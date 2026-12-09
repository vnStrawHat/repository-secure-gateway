package external

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// ErrRejected wraps every reason a sign-in is refused (unknown user, wrong
// password, conflict, disabled); other errors are provider failures.
var ErrRejected = errors.New("external sign-in rejected")

func rejected(why error) error { return fmt.Errorf("%w: %w", ErrRejected, why) }

// Rejected marks why as a refusal; Reason gives the message without the marker.
func Rejected(why error) error { return rejected(why) }

func Reason(err error) string { return strings.TrimPrefix(err.Error(), ErrRejected.Error()+": ") }

// Login checks username and password against the enabled LDAP providers in
// order and provisions the user. It implements the auth password hook.
func (s *Service) Login(ctx context.Context, username, password string) (int64, string, error) {
	rows, err := s.load(ctx, nil, "WHERE p.enabled AND p.type = 'ldap'")
	if err != nil {
		return 0, "", err
	}
	var failures []error
	for _, r := range rows {
		id, err := s.identify(ctx, r, username, password, true)
		switch {
		case errors.Is(err, errNoUser):
			continue
		case errors.Is(err, errBadPassword):
			return 0, r.Name, rejected(err)
		case err != nil:
			failures = append(failures, fmt.Errorf("%s: %w", r.Name, err))
			continue
		}
		uid, err := s.provision(ctx, r, *id, true)
		if errors.Is(err, ErrConflict) || errors.Is(err, ErrBadName) || errors.Is(err, ErrDisabled) {
			return 0, r.Name, rejected(err)
		}
		return uid, r.Name, err
	}
	if len(failures) > 0 {
		return 0, "", errors.Join(failures...)
	}
	return 0, "", rejected(errNoUser)
}

// Step is one line of a connection test.
type Step struct {
	Step   string `json:"step"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// TestResult reports a connection test; User is set when a username was given and found.
type TestResult struct {
	OK    bool      `json:"ok"`
	Steps []Step    `json:"steps"`
	User  *TestUser `json:"user,omitempty"`
}

type TestUser struct {
	DN     string   `json:"dn"`
	Email  string   `json:"email"`
	Groups []string `json:"groups"`
	Roles  []string `json:"roles"`
}

// Test connects with the stored settings and optionally looks a user up
// (and checks the password when given). It never provisions.
func (s *Service) Test(ctx context.Context, name, username, password string) (*TestResult, error) {
	rows, err := s.load(ctx, nil, "WHERE p.name = $1", name)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrNotFound
	}
	r := rows[0]
	res := &TestResult{}
	step := func(n string, err error, ok string) bool {
		st := Step{Step: n, OK: err == nil, Detail: ok}
		if err != nil {
			st.Detail = err.Error()
		}
		res.Steps = append(res.Steps, st)
		return err == nil
	}
	if r.Type != "ldap" {
		step("connect", errors.New("testing is available for LDAP providers"), "")
		return res, nil
	}
	c, err := s.dial(ctx, r)
	if !step("connect and service bind", err, "connected to "+str(r.sealed, "url")) {
		return res, nil
	}
	c.Close()
	res.OK = true
	if username == "" {
		return res, nil
	}
	id, err := s.identify(ctx, r, username, password, password != "")
	what := "user found"
	if password != "" {
		what = "user found and password accepted"
	}
	if !step("user "+username, err, what) {
		res.OK = false
		return res, nil
	}
	roles, err := s.mappedRoles(ctx, r, id.Groups)
	if err != nil {
		return nil, err
	}
	res.User = &TestUser{DN: id.ExternalID, Email: id.Email, Groups: nonNil(id.Groups), Roles: roles}
	return res, nil
}

func (s *Service) mappedRoles(ctx context.Context, r row, groups []string) ([]string, error) {
	lower := make([]string, len(groups))
	for i, g := range groups {
		lower[i] = strings.ToLower(g)
	}
	rows, _ := s.pool.Query(ctx, `SELECT name FROM role WHERE name = ANY($2)
		UNION SELECT r.name FROM auth_group_mapping m JOIN role r ON r.id = m.role_id
		WHERE m.provider_id = $1 AND lower(m.group_name) = ANY($3) ORDER BY 1`, r.id, r.DefaultRoles, lower)
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	return nonNil(out), err
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// Recheck refreshes every active LDAP user: gone from the directory →
// disabled; otherwise email and managed roles follow the directory.
func (s *Service) Recheck(ctx context.Context, logf func(string, ...any)) error {
	rows, err := s.load(ctx, nil, "WHERE p.type = 'ldap'")
	if err != nil {
		return err
	}
	for _, r := range rows {
		users, _ := s.pool.Query(ctx, `SELECT id, username FROM users WHERE provider_id = $1 AND status = 'active' ORDER BY username`, r.id)
		type u struct {
			id   int64
			name string
		}
		list, err := pgx.CollectRows(users, func(row pgx.CollectableRow) (u, error) {
			var x u
			return x, row.Scan(&x.id, &x.name)
		})
		if err != nil {
			return err
		}
		if len(list) == 0 {
			continue
		}
		if !r.Enabled {
			logf("%s: disabled, %d users not checked", r.Name, len(list))
			continue
		}
		var gone, kept int
		// ponytail: all users missing usually means a wrong base DN or ACL, not a mass departure; check one by one if that ever is legitimate.
		missing := 0
		for _, x := range list {
			if _, err := s.identify(ctx, r, x.name, "", false); errors.Is(err, errNoUser) {
				missing++
			}
		}
		if len(list) > 1 && missing == len(list) {
			return fmt.Errorf("%s: none of %d users found; check the base DN and filter (nothing changed)", r.Name, len(list))
		}
		for _, x := range list {
			id, err := s.identify(ctx, r, x.name, "", false)
			switch {
			case errors.Is(err, errNoUser):
				if err := s.disable(ctx, x.id, x.name, r.Name); err != nil {
					return err
				}
				gone++
			case err != nil:
				return fmt.Errorf("%s: %w", r.Name, err) // directory unreachable: change nothing
			default:
				if _, err := s.provision(ctx, r, *id, false); err != nil && !errors.Is(err, ErrDisabled) {
					return err
				}
				kept++
			}
		}
		logf("%s: %d users checked, %d disabled", r.Name, kept+gone, gone)
	}
	return nil
}
