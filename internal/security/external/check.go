package external

import (
	"net/url"
	"strings"
)

// field describes one config key of a provider type.
type field struct {
	key      string
	required bool
	def      any // default when absent; nil = no default
	kind     string
}

var configFields = map[string][]field{
	"ldap": {
		{"url", true, nil, "url-ldap"},
		{"start_tls", false, false, "bool"},
		{"bind_dn", false, "", "string"},
		{"bind_password", false, "", "secret"},
		{"user_base_dn", true, nil, "string"},
		{"user_filter", false, "(uid={username})", "filter"},
		{"email_attr", false, "mail", "string"},
		{"group_base_dn", false, "", "string"},
		{"group_filter", false, "(member={dn})", "filter"},
		{"group_name_attr", false, "cn", "string"},
		{"timeout_seconds", false, 10.0, "seconds"},
	},
	"oidc": {
		{"issuer", true, nil, "url-https"},
		{"client_id", true, nil, "string"},
		{"client_secret", false, "", "secret"},
		{"scopes", false, "openid profile email", "string"},
		{"username_claim", false, "preferred_username", "string"},
		{"email_claim", false, "email", "string"},
		{"groups_claim", false, "groups", "string"},
		{"display_name", false, "", "string"},
	},
	"saml": {
		{"idp_metadata", true, nil, "saml-metadata"},
		{"sp_entity_id", false, "", "string"},
		{"username_attr", false, "", "string"},
		{"email_attr", false, "email", "string"},
		{"groups_attr", false, "groups", "string"},
		{"display_name", false, "", "string"},
	},
}

// check validates p and returns the config to store: defaults filled,
// secrets sealed, an empty secret keeping the stored one (old).
func (s *Service) check(p *Provider, create bool, old map[string]any) (map[string]any, error) {
	bad := map[string]string{}
	if create && !nameRE.MatchString(p.Name) {
		bad["name"] = "lowercase letters, digits, '.', '_' or '-', at most 64"
	}
	fields, ok := configFields[p.Type]
	if !ok {
		bad["type"] = "must be one of: " + strings.Join(types(), ", ")
		return nil, &ValidationError{bad}
	}
	if p.Position < 0 || p.Position > 1000 {
		bad["position"] = "must be between 0 and 1000"
	}
	if p.DefaultRoles == nil {
		p.DefaultRoles = []string{}
	}
	out := map[string]any{}
	known := map[string]bool{}
	for _, f := range fields {
		known[f.key] = true
		v, present := p.Config[f.key]
		if !present || v == nil || v == "" {
			if f.kind == "secret" {
				out[f.key] = old[f.key] // keep (may be nil on create)
				if out[f.key] == nil {
					out[f.key] = ""
				}
				continue
			}
			if f.required {
				bad["config."+f.key] = "required"
				continue
			}
			out[f.key] = f.def
			continue
		}
		if msg := checkValue(f.kind, v); msg != "" {
			bad["config."+f.key] = msg
			continue
		}
		if f.kind == "secret" {
			v = s.box.Seal(v.(string))
		}
		out[f.key] = v
	}
	for k := range p.Config {
		if !known[k] && !strings.HasSuffix(k, "_set") {
			bad["config."+k] = "unknown setting"
		}
	}
	if len(bad) > 0 {
		return nil, &ValidationError{bad}
	}
	return out, nil
}

func checkValue(kind string, v any) string {
	switch kind {
	case "bool":
		if _, ok := v.(bool); !ok {
			return "must be true or false"
		}
		return ""
	case "seconds":
		n, ok := v.(float64)
		if !ok || n < 1 || n > 120 || n != float64(int(n)) {
			return "must be a whole number of seconds between 1 and 120"
		}
		return ""
	}
	str, ok := v.(string)
	if kind == "saml-metadata" {
		if !ok || len(str) > 100<<10 {
			return "must be the IdP metadata XML, at most 100 KB"
		}
		if _, err := parseIdPMetadata(str); err != nil {
			return err.Error()
		}
		return ""
	}
	if !ok || len(str) > 2000 {
		return "must be text of at most 2000 characters"
	}
	switch kind {
	case "url-ldap":
		u, err := url.Parse(str)
		if err != nil || (u.Scheme != "ldap" && u.Scheme != "ldaps") || u.Host == "" {
			return "must be ldap://host[:port] or ldaps://host[:port]"
		}
	case "url-https": // http only for a loopback issuer (development)
		u, err := url.Parse(str)
		loop := u != nil && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost" || u.Hostname() == "::1")
		if err != nil || u.Host == "" || u.RawQuery != "" || u.Fragment != "" || !(u.Scheme == "https" || u.Scheme == "http" && loop) {
			return "must be an https:// URL without query (http:// only for localhost)"
		}
	case "filter":
		if !strings.HasPrefix(str, "(") || !strings.HasSuffix(str, ")") {
			return "must be an LDAP filter in parentheses"
		}
	}
	return ""
}

func types() []string {
	var t []string
	for k := range configFields {
		t = append(t, k)
	}
	return t
}

// str reads a string setting of a loaded provider.
func str(cfg map[string]any, k string) string { v, _ := cfg[k].(string); return v }

// num reads a number setting.
func num(cfg map[string]any, k string) int {
	v, _ := cfg[k].(float64)
	return int(v)
}

func boolean(cfg map[string]any, k string) bool { v, _ := cfg[k].(bool); return v }
