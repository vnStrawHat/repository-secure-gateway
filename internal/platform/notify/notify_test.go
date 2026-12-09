package notify_test

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"rsg/internal/platform/dbtest"
	"rsg/internal/platform/notify"
	"rsg/internal/security/audit"
	"rsg/internal/security/secret"
)

const key = "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="

func setup(t *testing.T) (*pgxpool.Pool, *notify.Service) {
	pool := dbtest.Pool(t)
	box, err := secret.New(key)
	if err != nil {
		t.Fatal(err)
	}
	return pool, notify.New(pool, box, func() (*http.Client, error) { return &http.Client{}, nil }, slog.New(slog.DiscardHandler))
}

func count(t *testing.T, pool *pgxpool.Pool, q string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

type receiver struct {
	mu     sync.Mutex
	status int
	got    []map[string]any
	bad    int
}

func (rc *receiver) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	rc.mu.Lock()
	defer rc.mu.Unlock()
	if r.Header.Get("X-Rsg-Signature") != notify.Sign("0123456789abcdef-secret", r.Header.Get("X-Rsg-Timestamp"), body) {
		rc.bad++
	}
	var m map[string]any
	json.Unmarshal(body, &m)
	rc.got = append(rc.got, m)
	w.WriteHeader(rc.status)
}

func TestWebhook(t *testing.T) {
	pool, svc := setup(t)
	ctx := context.Background()
	rc := &receiver{status: 204}
	srv := httptest.NewServer(rc)
	defer srv.Close()
	ev := audit.Entry{Actor: "admin"}
	upload := audit.Entry{Actor: "dev", Action: "content.upload", TargetType: "component", TargetID: "maven:com.acme/x@1.0"}

	audit.Write(ctx, pool, upload)
	if n := count(t, pool, `SELECT count(*) FROM notification_event`); n != 0 {
		t.Fatalf("events without a channel: %d", n)
	}
	for _, bad := range []notify.Channel{
		{Name: "a", Kind: "webhook", Enabled: true, URL: srv.URL, Secret: "short", Events: []string{"*"}},
		{Name: "a", Kind: "webhook", Enabled: true, URL: "ftp://x", Secret: "0123456789abcdef-secret", Events: []string{"*"}},
		{Name: "a", Kind: "webhook", Enabled: true, URL: srv.URL, Secret: "0123456789abcdef-secret", Events: []string{"[x"}},
		{Name: "a", Kind: "email", Enabled: true, Recipients: []string{"Bob <b@x>"}, Events: []string{"*"}},
	} {
		if _, ok := svc.Create(ctx, bad, ev).(*notify.ValidationError); !ok {
			t.Fatalf("accepted %+v", bad)
		}
	}
	if err := svc.Create(ctx, notify.Channel{Name: "ci", Kind: "webhook", Enabled: true, URL: srv.URL, Secret: "0123456789abcdef-secret",
		Events: []string{"content.*", "policy.block"}}, ev); err != nil {
		t.Fatal(err)
	}
	if err := svc.Create(ctx, notify.Channel{Name: "ci", Kind: "email", Recipients: []string{"a@x"}, Events: []string{"*"}}, ev); err != notify.ErrExists {
		t.Fatalf("duplicate: %v", err)
	}

	audit.Write(ctx, pool, upload)
	audit.Write(ctx, pool, audit.Entry{Actor: "dev", Action: "user.create"}) // not subscribed
	for range 3 {                                                            // a client retrying: one notification
		audit.Write(ctx, pool, audit.Entry{Actor: "dev", Action: "policy.block", TargetType: "component", TargetID: "npm:evil@1.0",
			Details: map[string]any{"repository": "npm-proxy"}})
	}
	pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { // rolled back: nothing sent
		audit.Write(ctx, tx, audit.Entry{Actor: "dev", Action: "content.delete"})
		return io.EOF
	})
	if err := svc.Pass(ctx); err != nil {
		t.Fatal(err)
	}
	sort.Slice(rc.got, func(i, j int) bool { return rc.got[i]["id"].(float64) < rc.got[j]["id"].(float64) }) // sent in parallel
	if len(rc.got) != 2 || rc.bad != 0 || rc.got[0]["event"] != "content.upload" || rc.got[1]["event"] != "policy.block" {
		t.Fatalf("received %v (bad signatures %d)", rc.got, rc.bad)
	}
	if d := rc.got[0]["data"].(map[string]any); d["target_id"] != "maven:com.acme/x@1.0" || d["actor"] != "dev" {
		t.Fatalf("payload %v", d)
	}
	if n := count(t, pool, `SELECT count(*) FROM notification_event`); n != 0 {
		t.Fatalf("outbox not emptied: %d", n)
	}

	// The secret is never returned.
	c, err := svc.Channel(ctx, "ci")
	if err != nil || !c.SecretSet || c.LastDelivery == nil || c.LastDelivery.Status != "delivered" {
		t.Fatalf("channel %+v %v", c, err)
	}
	if b, _ := json.Marshal(c); strings.Contains(string(b), "abcdef-secret") {
		t.Fatalf("secret leaked: %s", b)
	}
	// An update without a secret keeps it.
	c.URL = srv.URL + "/hook"
	if err := svc.Update(ctx, "ci", c, ev); err != nil {
		t.Fatal(err)
	}

	// A failing receiver is retried, then given up on.
	rc.status = 500
	if r, err := svc.Test(ctx, "ci"); err != nil || r.OK || r.Status != 500 || !strings.Contains(r.Error, "500") {
		t.Fatalf("test: %+v %v", r, err)
	}
	if rc.bad != 0 {
		t.Fatal("update lost the secret")
	}
	audit.Write(ctx, pool, upload)
	for range 6 {
		if err := svc.Pass(ctx); err != nil {
			t.Fatal(err)
		}
		pool.Exec(ctx, `UPDATE notification_delivery SET next_attempt_at = now() WHERE status = 'pending'`)
	}
	ds, err := svc.Deliveries(ctx, "ci")
	if err != nil || len(ds) != 3 || ds[0].Status != "failed" || ds[0].Attempts != 6 || *ds[0].LastStatus != 500 {
		t.Fatalf("deliveries %+v %v", ds, err)
	}

	// Disabled: nothing is queued.
	c.Enabled = false
	svc.Update(ctx, "ci", c, ev)
	audit.Write(ctx, pool, upload)
	if n := count(t, pool, `SELECT count(*) FROM notification_event`); n != 0 {
		t.Fatalf("events with only a disabled channel: %d", n)
	}
	if err := svc.Delete(ctx, "ci", ev); err != nil || count(t, pool, `SELECT count(*) FROM notification_delivery`) != 0 {
		t.Fatalf("delete: %v", err)
	}
}

// fakeSMTP accepts one session at a time and keeps each message's data.
func fakeSMTP(t *testing.T) (string, *[]string) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	var mu sync.Mutex
	msgs := []string{}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			r, w := bufio.NewReader(conn), conn
			io.WriteString(w, "220 fake\r\n")
			var data strings.Builder
			inData := false
			for {
				line, err := r.ReadString('\n')
				if err != nil {
					break
				}
				if inData {
					if line == ".\r\n" {
						inData = false
						mu.Lock()
						msgs = append(msgs, data.String())
						mu.Unlock()
						io.WriteString(w, "250 ok\r\n")
						continue
					}
					data.WriteString(line)
					continue
				}
				switch cmd := strings.ToUpper(strings.Fields(line + " x")[0]); cmd {
				case "EHLO":
					io.WriteString(w, "250-fake\r\n250 AUTH PLAIN\r\n")
				case "AUTH":
					io.WriteString(w, "235 ok\r\n") // any credentials
					data.WriteString("AUTH " + strings.TrimSpace(line) + "\r\n")
				case "DATA":
					inData = true
					io.WriteString(w, "354 go\r\n")
				case "QUIT":
					io.WriteString(w, "221 bye\r\n")
					conn.Close()
				default:
					io.WriteString(w, "250 ok\r\n")
				}
			}
			conn.Close()
		}
	}()
	return ln.Addr().String(), &msgs
}

func TestEmail(t *testing.T) {
	pool, svc := setup(t)
	ctx := context.Background()
	addr, msgs := fakeSMTP(t)
	host, port, _ := net.SplitHostPort(addr)
	var p int
	json.Unmarshal([]byte(port), &p)
	ev := audit.Entry{Actor: "admin"}

	if _, err := svc.SaveSMTP(ctx, notify.SMTP{Host: "mail.example.com", Port: 25, TLS: "none", Username: "u", Password: "p", From: "rsg@example.com"}, ev); err == nil {
		t.Fatal("clear-text authentication to a remote host accepted")
	}
	m, err := svc.SaveSMTP(ctx, notify.SMTP{Host: host, Port: p, TLS: "none", Username: "rsg", Password: "smtp-pass", From: "rsg@example.com"}, ev)
	if err != nil || !m.PasswordSet || m.Password != "" {
		t.Fatalf("save: %+v %v", m, err)
	}
	if err := svc.TestSMTP(ctx, "ops@example.com"); err != nil {
		t.Fatal(err)
	}
	if err := svc.Create(ctx, notify.Channel{Name: "sec", Kind: "email", Enabled: true, Recipients: []string{"sec@example.com"},
		Events: []string{"alert.*", "policy.block"}}, ev); err != nil {
		t.Fatal(err)
	}
	audit.Write(ctx, pool, audit.Entry{Actor: "dev", Action: "policy.block", TargetType: "component", TargetID: "npm:evil@1.0\r\nBcc: x@evil"})
	if err := svc.Pass(ctx); err != nil {
		t.Fatal(err)
	}
	if len(*msgs) != 2 {
		t.Fatalf("messages: %q", *msgs)
	}
	got := (*msgs)[1]
	if !strings.Contains(got, "AUTH PLAIN") || !strings.Contains(got, "Subject: [rsg] policy.block: component npm:evil@1.0  Bcc: x@evil\r\n") ||
		strings.Contains(got, "\r\nBcc:") || !strings.Contains(got, "Event: policy.block") {
		t.Fatalf("message:\n%s", got)
	}
	if b, _ := json.Marshal(m); strings.Contains(string(b), "smtp-pass") {
		t.Fatal("password returned")
	}
}

func TestTriggers(t *testing.T) {
	pool, svc := setup(t)
	ctx := context.Background()
	if err := svc.Create(ctx, notify.Channel{Name: "all", Kind: "email", Enabled: true, Recipients: []string{"a@example.com"}, Events: []string{"*"}}, audit.Entry{Actor: "t"}); err != nil {
		t.Fatal(err)
	}
	pool.Exec(ctx, `DELETE FROM notification_event`) // the create's own audit row
	var id int64
	pool.QueryRow(ctx, `INSERT INTO job (type, status) VALUES ('demo', 'running') RETURNING id`).Scan(&id)
	pool.Exec(ctx, `UPDATE job SET status = 'failed', error = 'boom' WHERE id = $1`, id)
	pool.Exec(ctx, `UPDATE job SET log = 'x' WHERE id = $1`, id) // still failed: no second event
	pool.Exec(ctx, `INSERT INTO alert (kind, key, title) VALUES ('malicious', 'k', 'evil 1.0')`)
	rows, _ := pool.Query(ctx, `SELECT type || ' ' || coalesce(payload->>'error', payload->>'title') FROM notification_event ORDER BY id`)
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || strings.Join(got, ",") != "job.failed boom,alert.malicious evil 1.0" {
		t.Fatalf("events %v %v", got, err)
	}
}
