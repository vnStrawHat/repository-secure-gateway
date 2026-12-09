package docker

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWriteError(t *testing.T) {
	cases := []struct {
		status        int
		code, message string
		detail        any
		want          string
	}{
		{http.StatusNotFound, CodeManifestUnknown, "manifest unknown", map[string]string{"tag": "1.0"},
			`{"errors":[{"code":"MANIFEST_UNKNOWN","message":"manifest unknown","detail":{"tag":"1.0"}}]}` + "\n"},
		{http.StatusUnauthorized, CodeUnauthorized, "authentication required", nil,
			`{"errors":[{"code":"UNAUTHORIZED","message":"authentication required","detail":null}]}` + "\n"},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		WriteError(rec, c.status, c.code, c.message, c.detail)
		if rec.Code != c.status || rec.Header().Get("Content-Type") != "application/json" || rec.Body.String() != c.want {
			t.Errorf("%s: %d %q %s", c.code, rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
		}
	}
}
