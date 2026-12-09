package docker_test

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"rsg/internal/repository/format/formattest"
)

// TestContentScope: the token endpoint grants only images inside the
// privilege's paths (spec 024).
func TestContentScope(t *testing.T) {
	e := setup(t)
	e.ScopedUser("dev1", "dev1-password-123", "docker-*", "docker", []string{"read", "add"}, []string{"/team-a/**"})
	code, body, _ := e.Do("GET", "/auth/token?service=rsg&scope=repository:docker-hosted/team-a/app:pull,push&scope=repository:docker-hosted/team-b/app:pull,push",
		"", "Authorization", formattest.Basic("dev1", "dev1-password-123"))
	var out struct{ Token string }
	if code != 200 || json.Unmarshal([]byte(body), &out) != nil {
		t.Fatalf("token: %d %s", code, body)
	}
	parts := strings.Split(out.Token, ".")
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	var claims struct {
		Access []struct {
			Name    string
			Actions []string
		}
	}
	json.Unmarshal(raw, &claims)
	got := map[string]string{}
	for _, a := range claims.Access {
		got[a.Name] = strings.Join(a.Actions, ",")
	}
	if got["docker-hosted/team-a/app"] != "pull,push" || got["docker-hosted/team-b/app"] != "" {
		t.Fatalf("granted: %v", got)
	}
}
