package authz_test

import (
	"context"
	"regexp"
	"testing"

	"rsg/internal/platform/dbtest"
	"rsg/internal/security/authz"
)

// TestPathRegex: the expression matches what PathMatch matches, in Go and in
// PostgreSQL (spec 034).
func TestPathRegex(t *testing.T) {
	paths := []string{"/", "/com", "/com/acme", "/com/acme/lib/1.0/lib-1.0.jar", "/com/acmex/lib", "/@acme/ui/-/ui-1.0.0.tgz",
		"/is-odd", "/is-odd/-/is-odd-3.0.1.tgz", "/simple/acme-core/", "/simple/other/", "/a/b/maven-metadata.xml",
		"/a/maven-metadata.xml", "/x]y", "/x-y", "/x^y", "/xdy", "/x.y", "/x/y", "/b", "/z", "/a.b+c(d)", "/a{1}", "/team-a/app/manifests/1",
		"/github.com/acme/x/@v/v1.0.0.zip", "/packages/acme-x/acme_x-1.0-py3-none-any.whl"}
	patterns := []string{"/com/acme/**", "/@acme/**", "/is-odd", "/is-odd/**", "/simple/acme-*/**", "/**/maven-metadata.xml", "/**",
		"/**/**", "/x[]]y", "/x[\\]]y", "/x[-]y", "/x[\\-]y", "/x[^a-z]y", "/x[\\^]y", "/x\\dy", "/x?y", "/[a-c]", "/[^a-c]", "/[!-0]",
		"/x[.-0]y", "/[z-a]", "/[^z-a]", "/a.b+c(d)", "/a{1}", "/team-a/**", "/github.com/acme/**", "/packages/acme-*/**", "/*/b/*"}
	pool := dbtest.Pool(t)
	for _, pat := range patterns {
		valid := authz.ValidPathPattern(pat)
		re, ok := authz.PathRegex(pat)
		for _, p := range paths {
			want := valid && authz.PathMatch(pat, p)
			if !ok {
				if want {
					t.Errorf("%q: no expression, but PathMatch(%q) is true", pat, p)
				}
				continue
			}
			if got := regexp.MustCompile(re).MatchString(p); got != want {
				t.Errorf("Go %q (%s) on %q = %v, want %v", pat, re, p, got, want)
			}
			var got bool
			if err := pool.QueryRow(context.Background(), `SELECT $1::text ~ $2::text`, p, re).Scan(&got); err != nil {
				t.Fatalf("PostgreSQL %q (%s): %v", pat, re, err)
			}
			if got != want {
				t.Errorf("PostgreSQL %q (%s) on %q = %v, want %v", pat, re, p, got, want)
			}
		}
	}
	if re := authz.PathsRegex([]string{"/[z-a]"}); regexp.MustCompile(re).MatchString("/z") || regexp.MustCompile(re).MatchString("/") {
		t.Errorf("an empty union matches: %s", re)
	}
}

func TestScope(t *testing.T) {
	perm := authz.Perm{Type: "repo", Format: "npm", Repo: "npm-public", Action: "browse"}
	scoped := priv("repo", `{"repo":"npm-*","format":"npm","actions":["browse","read"],"paths":["/@acme/**"]}`)
	other := priv("repo", `{"repo":"npm-*","format":"npm","actions":["read"],"paths":["/is-odd"]}`)
	open := priv("repo", `{"repo":"npm-public","format":"npm","actions":["browse"]}`)
	unrelated := priv("repo", `{"repo":"maven-*","format":"maven","actions":["browse"]}`)
	readPerm := perm
	readPerm.Action = "read"
	if paths, all := authz.Scope([]authz.Privilege{scoped, other, unrelated}, perm, readPerm); all || len(paths) != 2 {
		t.Errorf("scoped: %v %v", paths, all)
	}
	if _, all := authz.Scope([]authz.Privilege{scoped, open}, perm); !all {
		t.Error("an unscoped privilege opens everything")
	}
	if _, all := authz.Scope([]authz.Privilege{priv("wildcard", `{"pattern":"repo:*"}`)}, perm); !all {
		t.Error("wildcard")
	}
	if paths, all := authz.Scope([]authz.Privilege{unrelated}, perm); all || len(paths) != 0 {
		t.Errorf("nothing granted: %v %v", paths, all)
	}
}
