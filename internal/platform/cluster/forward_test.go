package cluster

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"rsg/internal/platform/server"
)

// TestForwarder: a standby passes requests to the leader, which sees the
// client's IP, Host and scheme; forwarded headers from untrusted clients do
// not survive the hop.
func TestForwarder(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	loopback := []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}
	leader := httptest.NewServer(server.New(server.Options{Log: log, TrustedProxies: loopback, Mount: func(mux *http.ServeMux) {
		mux.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
			n, _ := io.Copy(io.Discard, r.Body)
			fmt.Fprintf(w, "%s %s %s %s %d", r.Method, server.ClientIP(r.Context()), r.Host, r.Header.Get("X-Forwarded-Proto"), n)
		})
	}}))
	defer leader.Close()

	standby := func(trusted []netip.Prefix) (*Forwarder, *httptest.Server) {
		f := NewForwarder(log)
		s := httptest.NewServer(server.New(server.Options{Log: log, TrustedProxies: trusted, Mount: func(mux *http.ServeMux) {
			mux.Handle("/", f)
		}}))
		t.Cleanup(s.Close)
		return f, s
	}
	call := func(s *httptest.Server, method string, body io.Reader, hdr ...string) (int, string, http.Header) {
		req, _ := http.NewRequest(method, s.URL+"/echo", body)
		for i := 0; i+1 < len(hdr); i += 2 {
			req.Header.Set(hdr[i], hdr[i+1])
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b), res.Header
	}

	// No leader known yet.
	f, s := standby(loopback)
	if code, _, h := call(s, "GET", nil); code != 503 || h.Get("Retry-After") == "" {
		t.Fatalf("no leader: %d %v", code, h)
	}

	// Behind a trusted load balancer: the client's IP, Host and scheme reach the leader.
	f.SetTarget(leader.URL)
	code, got, _ := call(s, "PUT", strings.NewReader(strings.Repeat("x", 3<<20)),
		"X-Forwarded-For", "203.0.113.9", "X-Forwarded-Proto", "https", "X-Forwarded-Host", "gw.example")
	if code != 200 || got != "PUT 203.0.113.9 gw.example https 3145728" {
		t.Fatalf("trusted: %d %q", code, got)
	}

	// From an untrusted client: its forwarded headers are dropped by the standby.
	f2, s2 := standby([]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")})
	f2.SetTarget(leader.URL)
	code, got, _ = call(s2, "GET", nil, "X-Forwarded-For", "203.0.113.9", "X-Forwarded-Proto", "https", "X-Forwarded-Host", "evil.example")
	host := strings.TrimPrefix(s2.URL, "http://")
	if code != 200 || got != "GET 127.0.0.1 "+host+"  0" {
		t.Fatalf("untrusted: %d %q", code, got)
	}

	// The leader is gone.
	f.SetTarget("http://127.0.0.1:1")
	if code, _, h := call(s, "GET", nil); code != 503 || h.Get("Retry-After") == "" {
		t.Fatalf("unreachable leader: %d", code)
	}
}
