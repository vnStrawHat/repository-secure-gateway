package access

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"rsg/internal/repository/repo"
	"rsg/internal/security/auth"
	"rsg/internal/security/authz"
)

var (
	userName = regexp.MustCompile(`^[a-z0-9][a-z0-9._@-]{0,127}$`)
	objName  = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
)

const nameRule = "lowercase letters, digits, '.', '_' or '-', starting with a letter or digit, at most 64"

func checkName(bad map[string]string, name string) {
	if !objName.MatchString(name) {
		bad["name"] = nameRule
	}
}

func checkDescription(bad map[string]string, d string) {
	if len(d) > 500 {
		bad["description"] = "at most 500 characters"
	}
}

func checkUser(bad map[string]string, email, status string) {
	if email != "" && (len(email) > 254 || !strings.Contains(email, "@")) {
		bad["email"] = "must be an email address"
	}
	if status != "active" && status != "disabled" {
		bad["status"] = "must be active or disabled"
	}
}

func checkPassword(bad map[string]string, pw string) {
	if err := auth.CheckPassword(pw); err != nil {
		bad["password"] = err.Error()
	}
}

var (
	repoActions  = []string{"browse", "read", "add", "edit", "delete", "*"}
	adminActions = []string{"read", "edit", "*"}
)

// checkPrivilege validates the attributes of p's type and clears the others.
func checkPrivilege(bad map[string]string, p *Privilege) {
	checkName(bad, p.Name)
	checkDescription(bad, p.Description)
	actions := adminActions
	if p.Type != "repo" {
		p.Paths, p.Scopes = nil, nil
	}
	if len(p.Scopes) > 10 {
		bad["scopes"] = "at most 10 scopes"
	}
	for _, sc := range p.Scopes {
		if !objName.MatchString(sc) {
			bad["scopes"] = "every scope must exist"
		}
	}
	if len(p.Paths) > 50 {
		bad["paths"] = "at most 50 patterns"
	}
	for _, pat := range p.Paths {
		if !authz.ValidPathPattern(pat) {
			bad["paths"] = "each must start with /, have no spaces and be at most 200 characters (* within a segment, ** across segments)"
		}
	}
	switch p.Type {
	case "repo", "repo-admin":
		if p.Type == "repo" {
			actions = repoActions
		}
		p.Area, p.Pattern = "", ""
		if !validGlob(p.Repo) {
			bad["repo"] = "must be a repository name or pattern (* matches anything)"
		}
		if p.Format != "*" && !slices.Contains(repo.Formats, p.Format) {
			bad["format"] = "must be one of " + strings.Join(repo.Formats, ", ") + " or *"
		}
	case "system":
		p.Repo, p.Format, p.Pattern = "", "", ""
		if p.Area != "*" && !slices.Contains(auth.Areas, p.Area) {
			bad["area"] = "must be one of " + strings.Join(auth.Areas, ", ") + " or *"
		}
	case "wildcard":
		p.Repo, p.Format, p.Area, p.Actions = "", "", "", nil
		if !validGlob(p.Pattern) {
			bad["pattern"] = "must be a pattern such as system:* or repo:npm:*:read"
		}
		return
	default:
		bad["type"] = "must be repo, repo-admin, system or wildcard"
		return
	}
	if len(p.Actions) == 0 {
		bad["actions"] = "at least one of " + strings.Join(actions, ", ")
	}
	for _, a := range p.Actions {
		if !slices.Contains(actions, a) {
			bad["actions"] = "each must be one of " + strings.Join(actions, ", ")
		}
	}
}

func validGlob(p string) bool {
	_, err := path.Match(p, "")
	return p != "" && len(p) <= 200 && err == nil
}
