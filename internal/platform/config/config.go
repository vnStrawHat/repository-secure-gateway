// Package config loads the bootstrap settings of rsg from a YAML file and
// environment overrides. Everything else is configured at runtime in the DB.
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

type Config struct {
	Listen         string         `yaml:"listen"`
	TLS            TLS            `yaml:"tls"`
	TrustedProxies []netip.Prefix `yaml:"trusted_proxies"`
	Database       Database       `yaml:"database"`
	DataDir        string         `yaml:"data_dir"`
	SecretKey      string         `yaml:"secret_key"`
	Log            Log            `yaml:"log"`
	InitialAdmin   InitialAdmin   `yaml:"initial_admin"`
	Scanner        Scanner        `yaml:"scanner"`
	Maintenance    Maintenance    `yaml:"maintenance"`
	Cluster        Cluster        `yaml:"cluster"`
}

// Cluster runs several replicas, one leader at a time (spec 054).
type Cluster struct {
	Enabled bool `yaml:"enabled"`
	// NodeName identifies this replica in the lease; default the hostname.
	NodeName string `yaml:"node_name"`
	// AdvertiseURL is how the other replicas reach this one, e.g.
	// http://10.1.2.3:8080; standbys forward requests to the leader's.
	AdvertiseURL string `yaml:"advertise_url"`
}

// Maintenance tunes repository maintenance jobs.
type Maintenance struct {
	// ContentCheckWorkers: blob checks run at once by a rebuild's content
	// check (spec 052), 1 to 64.
	ContentCheckWorkers int `yaml:"content_check_workers"`
}

// Scanner is the image scanner binary (spec 031).
type Scanner struct {
	Trivy string `yaml:"trivy"` // path; default "trivy" from PATH
}

// InitialAdmin is created on first start, when there are no users.
type InitialAdmin struct {
	Username string `yaml:"username"`
	Password string `yaml:"password"` // empty: random, written to <data_dir>/initial-admin-password
}

type TLS struct {
	Cert string `yaml:"cert"`
	Key  string `yaml:"key"`
}

type Database struct {
	DSN string `yaml:"dsn"`
}

type Log struct {
	Format string `yaml:"format"`
	Level  string `yaml:"level"`
}

func defaults() Config {
	return Config{Listen: "127.0.0.1:8080", DataDir: "./data", Log: Log{Format: "json", Level: "info"}, InitialAdmin: InitialAdmin{Username: "admin"}, Scanner: Scanner{Trivy: "trivy"},
		Maintenance: Maintenance{ContentCheckWorkers: 5}}
}

// Load reads path (optional: an empty path means env only), applies
// RSG_* environment overrides and validates the result.
func Load(path string) (Config, error) {
	c := defaults()
	if path != "" {
		b, err := os.ReadFile(path)
		if err != nil {
			return c, err
		}
		if err := yaml.Unmarshal(b, &c); err != nil {
			return c, fmt.Errorf("%s: %w", path, err)
		}
	}
	var errs []error
	env := func(name string, dst *string) {
		if v, ok := os.LookupEnv(name); ok {
			*dst = v
		}
	}
	env("RSG_LISTEN", &c.Listen)
	env("RSG_TLS_CERT", &c.TLS.Cert)
	env("RSG_TLS_KEY", &c.TLS.Key)
	env("RSG_DATABASE_DSN", &c.Database.DSN)
	env("RSG_DATA_DIR", &c.DataDir)
	env("RSG_SECRET_KEY", &c.SecretKey)
	env("RSG_LOG_FORMAT", &c.Log.Format)
	env("RSG_LOG_LEVEL", &c.Log.Level)
	env("RSG_INITIAL_ADMIN_USERNAME", &c.InitialAdmin.Username)
	env("RSG_INITIAL_ADMIN_PASSWORD", &c.InitialAdmin.Password)
	env("RSG_TRIVY", &c.Scanner.Trivy)
	env("RSG_NODE_NAME", &c.Cluster.NodeName)
	env("RSG_ADVERTISE_URL", &c.Cluster.AdvertiseURL)
	if v, ok := os.LookupEnv("RSG_CLUSTER_ENABLED"); ok {
		b, err := strconv.ParseBool(strings.TrimSpace(v))
		if err != nil {
			errs = append(errs, fmt.Errorf("RSG_CLUSTER_ENABLED: %q is not true or false", v))
		}
		c.Cluster.Enabled = b
	}
	if c.Cluster.NodeName == "" {
		c.Cluster.NodeName, _ = os.Hostname()
	}
	if v, ok := os.LookupEnv("RSG_CONTENT_CHECK_WORKERS"); ok {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			errs = append(errs, fmt.Errorf("RSG_CONTENT_CHECK_WORKERS: %q is not a number", v))
		}
		c.Maintenance.ContentCheckWorkers = n
	}
	// RSG_HOST and RSG_PORT replace one part of the listen address (spec 045).
	host, port, err := net.SplitHostPort(c.Listen)
	if err != nil {
		errs = append(errs, fmt.Errorf("listen: %w", err))
	}
	env("RSG_HOST", &host)
	env("RSG_PORT", &port)
	if n, perr := strconv.Atoi(port); err == nil && (perr != nil || n < 1 || n > 65535) {
		errs = append(errs, fmt.Errorf("listen: port %q is not a number from 1 to 65535", port))
	}
	if err == nil {
		c.Listen = net.JoinHostPort(host, port)
	}
	c.InitialAdmin.Username = strings.ToLower(strings.TrimSpace(c.InitialAdmin.Username))
	if v, ok := os.LookupEnv("RSG_TRUSTED_PROXIES"); ok {
		c.TrustedProxies = nil
		for s := range strings.SplitSeq(v, ",") {
			if s = strings.TrimSpace(s); s == "" {
				continue
			}
			p, err := netip.ParsePrefix(s)
			if err != nil {
				errs = append(errs, fmt.Errorf("RSG_TRUSTED_PROXIES: %w", err))
				continue
			}
			c.TrustedProxies = append(c.TrustedProxies, p)
		}
	}
	return c, errors.Join(append(errs, c.validate())...)
}

func (c Config) validate() error {
	var errs []error
	bad := func(field, msg string) { errs = append(errs, fmt.Errorf("%s: %s", field, msg)) }
	if c.Listen == "" {
		bad("listen", "required")
	}
	if (c.TLS.Cert == "") != (c.TLS.Key == "") {
		bad("tls", "set both cert and key, or neither")
	}
	if c.Database.DSN == "" {
		bad("database.dsn", "required")
	}
	if c.DataDir == "" {
		bad("data_dir", "required")
	}
	if k, err := base64.StdEncoding.DecodeString(c.SecretKey); c.SecretKey == "" {
		bad("secret_key", "required (32 bytes, base64)")
	} else if err != nil || len(k) != 32 {
		bad("secret_key", "must be 32 bytes, base64")
	}
	if c.InitialAdmin.Username == "" {
		bad("initial_admin.username", "required")
	}
	if p := c.InitialAdmin.Password; p != "" && (len(p) < 12 || strings.HasPrefix(p, "rsg_")) {
		bad("initial_admin.password", `at least 12 characters, not starting with "rsg_" (token prefix), or empty for a random one`)
	}
	if c.Log.Format != "json" && c.Log.Format != "text" {
		bad("log.format", `must be "json" or "text"`)
	}
	switch c.Log.Level {
	case "debug", "info", "warn", "error":
	default:
		bad("log.level", "must be debug, info, warn or error")
	}
	if n := c.Maintenance.ContentCheckWorkers; n < 1 || n > 64 {
		bad("maintenance.content_check_workers", "must be 1 to 64")
	}
	if c.Cluster.Enabled {
		if c.Cluster.NodeName == "" {
			bad("cluster.node_name", "required when the hostname is unknown")
		}
		if u, err := url.Parse(c.Cluster.AdvertiseURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || (u.Path != "" && u.Path != "/") {
			bad("cluster.advertise_url", "required: http(s)://<host>:<port> other replicas reach this one at")
		}
	}
	return errors.Join(errs...)
}
