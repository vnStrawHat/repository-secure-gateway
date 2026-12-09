package npm_test

import (
	"context"
	"testing"

	"rsg/internal/repository/format/formattest"
)

// TestContentScope: a privilege limited to /@acme/** (spec 024).
func TestContentScope(t *testing.T) {
	e := setup(t)
	e.Want("PUT", "/repo/npm-hosted/is-thing", publishBody("is-thing", "0.9.0", "hosted"), 201)
	e.Want("PUT", "/repo/npm-hosted/@acme%2fui", publishBody("@acme/ui", "1.0.0", "acme"), 201)
	e.ScopedUser("dev1", "dev1-password-123", "npm-*", "npm", []string{"read", "add"}, []string{"/@acme/**"})
	dev := formattest.Basic("dev1", "dev1-password-123")
	want := func(method, path, body string, code int) {
		t.Helper()
		if got, b, _ := e.Do(method, path, body, "Authorization", dev); got != code {
			t.Fatalf("%s %s: %d, want %d (%s)", method, path, got, code, b)
		}
	}
	want("GET", "/repo/npm-public/@acme%2fui", "", 200) // through the group
	want("GET", "/repo/npm-public/@acme/ui/-/ui-1.0.0.tgz", "", 200)
	want("GET", "/repo/npm-public/is-thing", "", 403)
	if !e.InScope("ui", "/@acme/**") || e.InScope("is-thing", "/@acme/**") { // search and browse (spec 034)
		t.Fatal("stored tarball paths do not follow the request paths")
	}
	want("PUT", "/repo/npm-open/@acme%2fkit", publishBody("@acme/kit", "1.0.0", "k"), 201)
	want("PUT", "/repo/npm-open/other", publishBody("other", "1.0.0", "o"), 403)
	// The body must name the URL's package, so a scoped URL cannot carry another package.
	want("PUT", "/repo/npm-open/@acme%2fkit", publishBody("other", "1.0.0", "o"), 400)

	// Anonymous (spec 049): the whole repository that allows it, nothing else.
	if _, err := e.Pool.Exec(context.Background(), `UPDATE repository SET config = config || '{"anonymous": true}' WHERE name = 'npm-public'`); err != nil {
		t.Fatal(err)
	}
	e.Svc.Repos.Invalidate()
	for _, p := range []string{"/repo/npm-public/@acme%2fui", "/repo/npm-public/is-thing"} {
		if code, _, _ := e.Do("GET", p, "", "Authorization", ""); code != 200 {
			t.Fatalf("anonymous %s: %d", p, code)
		}
	}
	if code, _, _ := e.Do("GET", "/repo/npm-hosted/is-thing", "", "Authorization", ""); code != 401 {
		t.Fatalf("anonymous on a closed repository: %d", code)
	}
}
