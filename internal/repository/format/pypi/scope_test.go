package pypi_test

import (
	"testing"

	"rsg/internal/repository/format/formattest"
)

// TestContentScope: uploads post to the repository root; the scope matches
// the stored file path /packages/<project>/<file> (spec 024).
func TestContentScope(t *testing.T) {
	e := setup(t)
	e.ScopedUser("dev1", "dev1-password-123", "pypi-*", "pypi", []string{"read", "add"}, []string{"/packages/acme-*/**", "/simple/acme-*/**"})
	dev := formattest.Basic("dev1", "dev1-password-123")
	if code, body := upload(e, "pypi-hosted", "acme-core", "1.0", "acme_core-1.0-py3-none-any.whl", "acme", nil, "Authorization", dev); code != 200 {
		t.Fatalf("upload in scope: %d %s", code, body)
	}
	if code, _ := upload(e, "pypi-hosted", "demo-lib", "0.9", "demo_lib-0.9-py3-none-any.whl", "other", nil, "Authorization", dev); code != 403 {
		t.Fatalf("upload out of scope: %d", code)
	}
	if !e.InScope("acme-core", "/packages/acme-*/**") { // search and browse (spec 034)
		t.Fatal("stored file paths do not follow the request paths")
	}
	if code, _, _ := e.Do("GET", "/repo/pypi-hosted/simple/acme-core/", "", "Authorization", dev); code != 200 {
		t.Fatalf("index in scope: %d", code)
	}
	if code, _, _ := e.Do("GET", "/repo/pypi-public/simple/demo-lib/", "", "Authorization", dev); code != 403 {
		t.Fatalf("index out of scope: %d", code)
	}
}
