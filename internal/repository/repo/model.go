// Package repo owns repositories: the model, validation, CRUD with audit and
// an in-process cache (spec 009).
package repo

import (
	"errors"
	"sort"
	"strings"
	"time"
)

var Formats = []string{"maven", "npm", "pypi", "go", "docker", "raw", "helm", "apk", "apt", "yum"}

var (
	ErrNotFound = errors.New("repository not found")
	ErrExists   = errors.New("repository already exists")
	ErrInUse    = errors.New("repository is a member of a group")
)

type Repository struct {
	ID               int64    `json:"-"`
	Name             string   `json:"name"`
	Format           string   `json:"format"`
	Type             string   `json:"type"`                 // hosted | proxy | group
	BlobStore        string   `json:"blob_store,omitempty"` // name; empty for groups
	BlobStoreID      int64    `json:"-"`
	Status           string   `json:"status"`
	Members          []string `json:"members,omitempty"` // group only, ordered
	Proxy            *Proxy   `json:"proxy,omitempty"`   // proxy only
	Hosted           *Hosted  `json:"hosted,omitempty"`  // hosted only
	Signing          *Signing `json:"signing,omitempty"` // signed formats only (spec 041)
	Apt              *Apt     `json:"apt,omitempty"`     // apt hosted and group (spec 042)
	Intel            *Intel   `json:"intel,omitempty"`   // apk, apt, yum hosted and proxy (spec 044)
	WhitelistEnabled bool     `json:"whitelist_enabled"`
	Anonymous        bool     `json:"anonymous"` // callers without credentials may browse and read (spec 049)
	// CacheInvalidatedAt: proxy metadata verified before it is stale (spec 050); output only.
	CacheInvalidatedAt *time.Time `json:"cache_invalidated_at,omitempty"`
}

type Proxy struct {
	URL                string      `json:"url"`                  // http(s), required
	ContentTTLMinutes  int         `json:"content_ttl_minutes"`  // default 1440; -1 = never recheck
	MetadataTTLMinutes int         `json:"metadata_ttl_minutes"` // default 30
	NegativeTTLMinutes int         `json:"negative_ttl_minutes"` // default 60
	Username           string      `json:"username,omitempty"`
	Password           string      `json:"password,omitempty"` // write-only: sealed in DB, never returned
	PasswordSet        bool        `json:"password_set"`       // output only
	PathFilter         *PathFilter `json:"path_filter,omitempty"`

	sealed string // the stored sealed password, for UpstreamPassword
}

type Hosted struct {
	WritePolicy   string `json:"write_policy"`             // allow | allow_once (default) | deny
	VersionPolicy string `json:"version_policy,omitempty"` // maven only: release (default) | snapshot | mixed
}

// SignedFormats are the formats whose indexes the gateway signs, with the
// key kind each needs (specs 041-043).
var SignedFormats = []string{"apk", "apt", "yum"}

var keyKinds = map[string]string{"apk": "rsa", "apt": "openpgp", "yum": "openpgp"}

// KeyKind is the signing key kind a format needs ("" when unsigned).
func KeyKind(format string) string { return keyKinds[format] }

// Intel names the distribution release whose advisories apply to an OS
// package repository (spec 044), as OSV names them.
type Intel struct {
	Ecosystem string `json:"ecosystem"` // Alpine | Debian | AlmaLinux | Rocky Linux
	Release   string `json:"release"`   // v3.20 | 12 | 9
}

// IntelEcosystem is the distribution ecosystem the repository names, or "".
func (r *Repository) IntelEcosystem() string {
	if r.Intel == nil {
		return ""
	}
	return r.Intel.Ecosystem
}

// Apt is what a hosted or group apt repository generates indexes for.
type Apt struct {
	Distribution  string   `json:"distribution,omitempty"` // hosted only
	Architectures []string `json:"architectures"`
}

// Signing names the key a repository signs its indexes with and, for a
// proxy, the public keys the upstream index must verify with.
type Signing struct {
	Key          string   `json:"key"`
	UpstreamKeys []string `json:"upstream_keys,omitempty"` // proxy only: PEM (apk), armored OpenPGP (apt, yum)
	// UpstreamCheck is what a yum proxy verifies (spec 043): repodata
	// (the signed repomd.xml, default) or packages (each package's signature).
	UpstreamCheck string `json:"upstream_check,omitempty"`
}

// ValidationError maps field paths (name, proxy.url, members[1]) to messages.
type ValidationError struct{ Fields map[string]string }

func (e *ValidationError) Error() string {
	var parts []string
	for f, m := range e.Fields {
		parts = append(parts, f+": "+m)
	}
	sort.Strings(parts)
	return "invalid repository: " + strings.Join(parts, "; ")
}
