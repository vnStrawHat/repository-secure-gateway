package upstream

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestUnavailableReasons: each failure gives a reason a client may read,
// without the upstream's address (spec 035).
func TestUnavailableReasons(t *testing.T) {
	e := newEnv(t)
	busy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer busy.Close()
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	closed := "http://" + ln.Addr().String()
	ln.Close()
	tlsSrv := httptest.NewTLSServer(http.NotFoundHandler()) // a certificate nobody trusts
	defer tlsSrv.Close()
	cases := []struct{ name, url, want string }{
		{"busy", busy.URL, "upstream answered 503 Service Unavailable"},
		{"refused", closed, "connection refused"},
		{"dns", "http://no-such-host.invalid", "upstream host not found"},
		{"tls", tlsSrv.URL, "TLS handshake failed"},
	}
	for _, c := range cases {
		_, err := e.f.Fetch(bg, Request{Repo: e.proxyRepo(t, c.name, c.url, nil), Path: "/a.jar", Kind: "artifact"})
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("%s: %v", c.name, err)
		}
		rs := Reasons(err)
		if len(rs) != 1 || rs[0] != c.name+": "+c.want {
			t.Errorf("%s: reasons %q, want %q", c.name, rs, c.want)
		}
		host := strings.TrimPrefix(strings.TrimPrefix(c.url, "http://"), "https://")
		if strings.Contains(strings.Join(rs, ""), host) || strings.Contains(strings.Join(rs, ""), "127.0.0.1") {
			t.Errorf("%s: a reason names the upstream: %q", c.name, rs)
		}
	}
	// After repeated failures the breaker answers without a request.
	rp := e.get(t, "busy")
	for range breakerFailures {
		e.f.Fetch(bg, Request{Repo: rp, Path: "/b.jar", Kind: "artifact"})
	}
	_, err := e.f.Fetch(bg, Request{Repo: rp, Path: "/c.jar", Kind: "artifact"})
	if rs := Reasons(errors.Join(err, &Unavailable{Repo: "other", Reason: "x"})); len(rs) != 2 ||
		!strings.HasPrefix(rs[0], "busy: circuit open after repeated failures, next try in ") || rs[1] != "other: x" {
		t.Errorf("breaker reasons: %q", rs)
	}
}
