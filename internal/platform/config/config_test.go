package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const key = "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=" // 32 bytes

func write(t *testing.T, s string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "rsg.yaml")
	if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDefaultsAndFile(t *testing.T) {
	c, err := Load(write(t, "database: {dsn: postgres://x}\nsecret_key: "+key+"\ntrusted_proxies: [10.0.0.0/8]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != "127.0.0.1:8080" || c.DataDir != "./data" || c.Log.Format != "json" || c.Log.Level != "info" || c.Maintenance.ContentCheckWorkers != 5 {
		t.Fatalf("defaults not applied: %+v", c)
	}
	if len(c.TrustedProxies) != 1 || c.TrustedProxies[0].String() != "10.0.0.0/8" {
		t.Fatalf("trusted proxies: %v", c.TrustedProxies)
	}
}

func TestEnvOverrides(t *testing.T) {
	t.Setenv("RSG_LISTEN", ":9999")
	t.Setenv("RSG_DATABASE_DSN", "postgres://env")
	t.Setenv("RSG_SECRET_KEY", key)
	t.Setenv("RSG_TRUSTED_PROXIES", "127.0.0.1/32, 192.168.0.0/16")
	t.Setenv("RSG_CONTENT_CHECK_WORKERS", "12")
	t.Setenv("RSG_CLUSTER_ENABLED", "true")
	t.Setenv("RSG_NODE_NAME", "rsg-0")
	t.Setenv("RSG_ADVERTISE_URL", "http://10.0.0.5:8080")
	c, err := Load(write(t, "listen: ':1'\ndatabase: {dsn: postgres://file}\nmaintenance: {content_check_workers: 3}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != ":9999" || c.Database.DSN != "postgres://env" || len(c.TrustedProxies) != 2 || c.Maintenance.ContentCheckWorkers != 12 ||
		!c.Cluster.Enabled || c.Cluster.NodeName != "rsg-0" || c.Cluster.AdvertiseURL != "http://10.0.0.5:8080" {
		t.Fatalf("env not applied: %+v", c)
	}
}

func TestValidationListsEveryField(t *testing.T) {
	_, err := Load(write(t, "listen: ''\ntls: {cert: a}\nsecret_key: short\nlog: {format: xml, level: loud}\nmaintenance: {content_check_workers: 0}\ncluster: {enabled: true, advertise_url: 'ftp://x'}\n"))
	if err == nil {
		t.Fatal("expected error")
	}
	for _, f := range []string{"listen", "tls", "database.dsn", "secret_key", "log.format", "log.level", "maintenance.content_check_workers", "cluster.advertise_url"} {
		if !strings.Contains(err.Error(), f+":") {
			t.Errorf("error does not mention %s: %v", f, err)
		}
	}
}

// TestHostPort: RSG_HOST and RSG_PORT replace one part of the listen
// address, after RSG_LISTEN (spec 045).
func TestHostPort(t *testing.T) {
	file := write(t, "database: {dsn: postgres://x}\nsecret_key: "+key+"\n")
	for _, tc := range []struct{ listen, host, port, want string }{
		{"", "", "", "127.0.0.1:8080"},
		{"", "0.0.0.0", "", "0.0.0.0:8080"},
		{"", "", "9090", "127.0.0.1:9090"},
		{"", "::1", "9090", "[::1]:9090"},
		{":7000", "", "", ":7000"},
		{"10.0.0.1:7000", "", "7001", "10.0.0.1:7001"},
	} {
		for k, v := range map[string]string{"RSG_LISTEN": tc.listen, "RSG_HOST": tc.host, "RSG_PORT": tc.port} {
			if v == "" {
				t.Setenv(k, "") // registers the restore
				os.Unsetenv(k)
				continue
			}
			t.Setenv(k, v)
		}
		c, err := Load(file)
		if err != nil || c.Listen != tc.want {
			t.Errorf("%+v: %q %v", tc, c.Listen, err)
		}
	}
	for _, bad := range []string{"http", "0", "70000"} {
		t.Setenv("RSG_PORT", bad)
		if _, err := Load(file); err == nil || !strings.Contains(err.Error(), "listen:") {
			t.Errorf("port %q: %v", bad, err)
		}
	}
}
