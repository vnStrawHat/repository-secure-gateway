package api_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestNotificationChannels: channels and SMTP settings through the API;
// secrets are write-only (spec 038).
func TestNotificationChannels(t *testing.T) {
	e, _ := setup(t)
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.Header.Get("X-Rsg-Event") != "ping" || !strings.HasPrefix(r.Header.Get("X-Rsg-Signature"), "sha256=") {
			w.WriteHeader(400)
		}
	}))
	defer srv.Close()

	code, out := e.admin("POST", "/api/v1/notification-channels", `{"name":"ci","kind":"webhook","enabled":true,"url":"`+srv.URL+`","secret":"0123456789abcdef-secret","events":["content.*"]}`)
	expect(t, code, 201, "create", out)
	if out["secret_set"] != true || out["secret"] != nil {
		t.Fatalf("secret in reply: %v", out)
	}
	code, out = e.admin("POST", "/api/v1/notification-channels", `{"name":"x","kind":"webhook","url":"`+srv.URL+`","events":["*"]}`)
	expect(t, code, 422, "no secret", out)
	code, out = e.admin("POST", "/api/v1/notification-channels/ci/test", "")
	expect(t, code, 200, "test", out)
	if out["ok"] != true || out["status"] != 204.0 && out["status"] != 200.0 || hits != 1 {
		t.Fatalf("test result %v (hits %d)", out, hits)
	}
	code, out = e.admin("PUT", "/api/v1/notification-channels/ci", `{"enabled":false,"url":"`+srv.URL+`","events":["content.*","policy.block"]}`)
	expect(t, code, 200, "update keeps the secret", out)
	code, out = e.admin("GET", "/api/v1/notification-channels/ci/deliveries", "")
	expect(t, code, 200, "deliveries", out)

	code, out = e.admin("PUT", "/api/v1/settings/smtp", `{"host":"mail.example.com","port":587,"tls":"starttls","username":"rsg","password":"smtp-pass","from":"rsg@example.com"}`)
	expect(t, code, 200, "smtp", out)
	code, out = e.admin("GET", "/api/v1/settings/smtp", "")
	if code != 200 || out["password_set"] != true || out["password"] != nil {
		t.Fatalf("smtp read: %d %v", code, out)
	}
	code, out = e.admin("POST", "/api/v1/settings/smtp/test", `{"to":"not an address"}`)
	expect(t, code, 422, "smtp test address", out)
	code, out = e.admin("DELETE", "/api/v1/notification-channels/ci", "")
	expect(t, code, 204, "delete", out)
	code, out = e.admin("DELETE", "/api/v1/notification-channels/ci", "")
	expect(t, code, 404, "delete again", out)
}
