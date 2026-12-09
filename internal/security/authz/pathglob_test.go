package authz

import (
	"encoding/json"
	"testing"
)

func TestPathMatch(t *testing.T) {
	for _, c := range []struct {
		pat, p string
		want   bool
	}{
		{"/com/acme/**", "/com/acme/lib/1.0/lib-1.0.jar", true},
		{"/com/acme/**", "/com/acme", true},
		{"/com/acme/**", "/com/acmex/lib", false},
		{"/@acme/**", "/@acme/ui/-/ui-1.0.0.tgz", true},
		{"/is-odd", "/is-odd", true},
		{"/is-odd", "/is-odd/-/is-odd-3.0.1.tgz", false},
		{"/simple/acme-*/**", "/simple/acme-core/", true},
		{"/simple/acme-*/**", "/simple/other/", false},
		{"/**/maven-metadata.xml", "/a/b/maven-metadata.xml", true},
		{"/**", "/", true},
		{"com/**", "/com/x", false},
		{"/[", "/[", false},
	} {
		if got := PathMatch(c.pat, c.p); got != c.want {
			t.Errorf("PathMatch(%q, %q) = %v", c.pat, c.p, got)
		}
	}
	if ValidPathPattern("com/x") || ValidPathPattern("/a b") || ValidPathPattern("/[") || !ValidPathPattern("/@acme/**") {
		t.Error("ValidPathPattern")
	}
}

func TestScopedPrivilege(t *testing.T) {
	pr := Privilege{Name: "p", Type: "repo", Attrs: json.RawMessage(`{"repo":"npm-*","format":"npm","actions":["read"],"paths":["/is-odd","/is-odd/**"]}`)}
	perm := func(path string) Perm {
		return Perm{Type: "repo", Format: "npm", Repo: "npm-public", Action: "read", Path: path}
	}
	if !Allows([]Privilege{pr}, perm("")) {
		t.Error("repository-level question must pass")
	}
	if !Allows([]Privilege{pr}, perm("/is-odd/-/is-odd-3.0.1.tgz")) || Allows([]Privilege{pr}, perm("/is-number")) {
		t.Error("path scope")
	}
	open := Privilege{Name: "o", Type: "repo", Attrs: json.RawMessage(`{"repo":"*","format":"*","actions":["read"]}`)}
	if !Allows([]Privilege{open}, perm("/anything")) {
		t.Error("unscoped privilege grants every path")
	}
}
