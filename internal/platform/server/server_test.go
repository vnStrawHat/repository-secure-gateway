package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func TestTrustedProxy(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	var gotIP netip.Addr
	var gotXFF string
	h := trustedProxyMW(trusted)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotIP, gotXFF = ClientIP(r.Context()), r.Header.Get("X-Forwarded-For")
	}))
	cases := []struct{ peer, xff, want string }{
		{"10.1.1.1:5000", "203.0.113.7", "203.0.113.7"},               // trusted proxy: use header
		{"10.1.1.1:5000", "203.0.113.7, 10.2.2.2", "203.0.113.7"},     // skip our own proxies from the right
		{"10.1.1.1:5000", "198.51.100.1, 203.0.113.7", "203.0.113.7"}, // spoofed left entry ignored
		{"192.0.2.9:5000", "203.0.113.7", "192.0.2.9"},                // untrusted peer: header ignored
		{"10.1.1.1:5000", "not-an-ip", "10.1.1.1"},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.peer
		r.Header.Set("X-Forwarded-For", c.xff)
		h.ServeHTTP(httptest.NewRecorder(), r)
		if gotIP.String() != c.want {
			t.Errorf("peer %s xff %q: got %s, want %s", c.peer, c.xff, gotIP, c.want)
		}
		if strings.HasPrefix(c.peer, "192.") && gotXFF != "" {
			t.Errorf("untrusted peer: X-Forwarded-For not removed")
		}
	}
}

func TestPanicIsLoggedAndCountedAs500(t *testing.T) {
	reg := prometheus.NewRegistry()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /boom", func(http.ResponseWriter, *http.Request) { panic("boom") })
	h := Chain(mux, observeMW(quiet, reg), recoverMW(quiet))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/boom", nil))
	if w.Code != 500 {
		t.Fatalf("status %d", w.Code)
	}
	mfs, _ := reg.Gather()
	for _, mf := range mfs {
		if mf.GetName() != "rsg_http_requests_total" {
			continue
		}
		for _, m := range mf.GetMetric() {
			labels := map[string]string{}
			for _, l := range m.GetLabel() {
				labels[l.GetName()] = l.GetValue()
			}
			if labels["route"] == "GET /boom" && labels["code"] == "500" {
				return
			}
		}
	}
	t.Fatal("no rsg_http_requests_total{route=\"GET /boom\",code=\"500\"}")
}

func TestOperationsEndpoints(t *testing.T) {
	ready := errors.New("down")
	h := New(Options{Log: quiet, Ready: []Check{
		{"db", func(context.Context) error { return ready }},
		{"data_dir", func(context.Context) error { return nil }},
	}})
	get := func(path string) (int, string) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w.Code, w.Body.String()
	}
	if code, _ := get("/healthz"); code != 200 {
		t.Errorf("healthz %d", code)
	}
	if code, body := get("/readyz"); code != 503 || !strings.Contains(body, "db: down") || strings.Contains(body, "data_dir") {
		t.Errorf("readyz failing: %d %q", code, body)
	}
	ready = nil
	if code, _ := get("/readyz"); code != 200 {
		t.Errorf("readyz ok: %d", code)
	}
	if code, body := get("/metrics"); code != 200 || !strings.Contains(body, `rsg_http_requests_total{code="200",method="GET",route="GET /healthz"}`) {
		t.Errorf("metrics %d missing healthz counter", code)
	}
	if code, _ := get("/nope"); code != 404 {
		t.Errorf("unknown route %d", code)
	}
}
