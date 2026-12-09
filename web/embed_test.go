package web

import (
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func get(t *testing.T, root fstest.MapFS, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	handler(root).ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	return rec
}

func TestHandler(t *testing.T) {
	ui := fstest.MapFS{
		"index.html":      {Data: []byte("<html>app</html>")},
		"assets/app-1.js": {Data: []byte("js")},
		"favicon.svg":     {Data: []byte("<svg/>")},
	}
	cases := []struct {
		path, body, cache string
		code              int
	}{
		{"/", "app", "no-cache", 200},
		{"/repositories/maven-central", "app", "no-cache", 200}, // deep link
		{"/assets/app-1.js", "js", "immutable", 200},
		{"/favicon.svg", "<svg/>", "", 200},
		{"/api/v1/nope", `"error"`, "", 404},
		{"/repo/x/y", `"error"`, "", 404},
	}
	for _, c := range cases {
		rec := get(t, ui, c.path)
		if rec.Code != c.code || !strings.Contains(rec.Body.String(), c.body) || !strings.Contains(rec.Header().Get("Cache-Control"), c.cache) {
			t.Errorf("%s: %d %q cache=%q", c.path, rec.Code, rec.Body, rec.Header().Get("Cache-Control"))
		}
		if c.code == 200 && rec.Header().Get("Content-Security-Policy") == "" {
			t.Errorf("%s: no CSP", c.path)
		}
	}
	if rec := get(t, fstest.MapFS{".keep": {}}, "/"); rec.Code != 503 {
		t.Errorf("unbuilt UI: %d", rec.Code)
	}
}
