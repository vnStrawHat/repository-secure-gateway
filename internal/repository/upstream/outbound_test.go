package upstream

import (
	"context"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"rsg/internal/platform/dbtest"
	"rsg/internal/security/audit"
	"rsg/internal/security/secret"
)

const testKey = "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="

// forwardProxy answers absolute-URI requests itself and counts them.
func forwardProxy(t *testing.T) (*httptest.Server, *atomic.Int32, *atomic.Value) {
	var hits atomic.Int32
	var auth atomic.Value
	auth.Store("")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		auth.Store(r.Header.Get("Proxy-Authorization"))
		io.WriteString(w, "via proxy: "+r.URL.String())
	}))
	t.Cleanup(srv.Close)
	return srv, &hits, &auth
}

func client(t *testing.T, o Outbound) *http.Client {
	tr, err := o.Transport()
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Transport: tr}
}

func TestOutboundProxyAndNoProxy(t *testing.T) {
	px, hits, auth := forwardProxy(t)
	o := Outbound{ProxyURL: px.URL, NoProxy: []string{".internal.test"}, Username: "u", plain: "p"}
	res, err := client(t, o).Get("http://upstream.example.test/a")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if hits.Load() != 1 || !strings.Contains(string(body), "upstream.example.test/a") {
		t.Fatalf("request did not go through the proxy: %q", body)
	}
	if auth.Load().(string) == "" {
		t.Error("proxy credentials not sent")
	}
	// A non-proxy host is dialled directly (and fails to resolve here).
	if _, err := client(t, o).Get("http://repo.internal.test/a"); err == nil {
		t.Fatal("expected a direct dial error")
	}
	if hits.Load() != 1 {
		t.Fatal("non-proxy host went through the proxy")
	}
	// No proxy configured: environment proxy variables are ignored.
	t.Setenv("HTTP_PROXY", px.URL)
	if _, err := client(t, Outbound{}).Get("http://upstream.example.test/a"); err == nil || hits.Load() != 1 {
		t.Fatal("environment proxy must not be used")
	}
}

func TestOutboundExtraCA(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
	defer srv.Close()
	if _, err := client(t, Outbound{}).Get(srv.URL); err == nil {
		t.Fatal("self-signed server trusted without its CA")
	}
	ca := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
	res, err := client(t, Outbound{CAPEM: ca}).Get(srv.URL)
	if err != nil {
		t.Fatalf("extra CA not trusted: %v", err)
	}
	res.Body.Close()
}

func TestOutboundSaveLoad(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.Pool(t)
	box, _ := secret.New(testKey)
	if o, err := LoadOutbound(ctx, pool, box); err != nil || o.ProxyURL != "" {
		t.Fatalf("empty load: %+v %v", o, err)
	}
	ev := audit.Entry{Actor: "t", Action: "settings.outbound.update"}
	var ve *ValidationError
	if _, err := SaveOutbound(ctx, pool, box, Outbound{ProxyURL: "ftp://x", CAPEM: "nope"}, ev); !errors.As(err, &ve) || len(ve.Fields) != 2 {
		t.Fatalf("validation: %v", err)
	}
	if _, err := SaveOutbound(ctx, pool, box, Outbound{ProxyURL: "http://px:3128", NoProxy: []string{"a"}, Username: "u", Password: "pw-123"}, ev); err != nil {
		t.Fatal(err)
	}
	var raw string
	pool.QueryRow(ctx, `SELECT value::text FROM setting WHERE key = 'outbound'`).Scan(&raw)
	if strings.Contains(raw, "pw-123") || !strings.Contains(raw, "sealed:") {
		t.Fatalf("password not sealed: %s", raw)
	}
	// Empty password keeps the stored one.
	if _, err := SaveOutbound(ctx, pool, box, Outbound{ProxyURL: "http://px:3128", Username: "u"}, ev); err != nil {
		t.Fatal(err)
	}
	o, _ := LoadOutbound(ctx, pool, box)
	if o.plain != "pw-123" || !o.PasswordSet || o.Password != "" {
		t.Fatalf("kept password: %+v", o)
	}
	// Empty username clears both.
	SaveOutbound(ctx, pool, box, Outbound{ProxyURL: "http://px:3128"}, ev)
	if o, _ = LoadOutbound(ctx, pool, box); o.PasswordSet {
		t.Fatal("password not cleared")
	}
	var n int
	pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'settings.outbound.update' AND details::text NOT LIKE '%pw-123%'`).Scan(&n)
	if n != 3 {
		t.Fatalf("audit rows without secret: %d", n)
	}
}
