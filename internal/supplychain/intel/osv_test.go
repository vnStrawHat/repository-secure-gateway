package intel

import (
	"reflect"
	"testing"
	"time"
)

const osvNPMRecord = `{
  "schema_version": "1.4.0",
  "id": "ADV-2024-0001",
  "modified": "2024-03-05T10:20:30.123456Z",
  "published": "2024-03-01T00:00:00Z",
  "aliases": ["CVE-2024-00001"],
  "summary": "Prototype pollution in widget",
  "details": "Long text.",
  "severity": [
    {"type": "CVSS_V3", "score": "CVSS:3.1/AV:N/AC:L/PR:L/UI:N/S:U/C:H/I:N/A:N"},
    {"type": "CVSS_V3", "score": "CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H"},
    {"type": "CVSS_V4", "score": "CVSS:4.0/AV:N/AC:L/AT:N/PR:N/UI:N/VC:H/VI:H/VA:H/SC:N/SI:N/SA:N"}
  ],
  "affected": [
    {
      "package": {"ecosystem": "npm", "name": "@acme/widget", "purl": "pkg:npm/%40acme/widget"},
      "ranges": [{"type": "SEMVER", "events": [{"introduced": "0"}, {"fixed": "1.5.2"}]}],
      "database_specific": {"source": "x"}
    },
    {
      "package": {"ecosystem": "npm", "name": "widget-lite"},
      "ranges": [{"type": "SEMVER", "events": [{"introduced": "2.0.0"}, {"last_affected": "2.1.0"}]}]
    }
  ],
  "database_specific": {"severity": "HIGH", "cwe_ids": ["CWE-1321"]}
}`

const osvPyPIRecord = `{
  "id": "PYADV-2023-17",
  "modified": "2023-11-02T08:00:00Z",
  "aliases": ["CVE-2023-00017"],
  "details": "No summary in this database.",
  "affected": [{
    "package": {"ecosystem": "PyPI", "name": "Acme.Http_Utils"},
    "ranges": [
      {"type": "GIT", "repo": "https://example.invalid/r.git", "events": [{"introduced": "0"}, {"fixed": "abc123"}]},
      {"type": "ECOSYSTEM", "events": [{"introduced": "1.0"}, {"fixed": "2.0.1"}]}
    ],
    "versions": ["1.0", "1.1", "2.0"],
    "severity": [{"type": "CVSS_V3", "score": "CVSS:3.0/AV:N/AC:L/PR:N/UI:R/S:C/C:L/I:L/A:N"}]
  }]
}`

const osvMavenRecord = `{
  "id": "ADV-2022-0042",
  "modified": "2022-06-01T00:00:00Z",
  "published": "not a date",
  "summary": "Denial of service in core-lib",
  "affected": [
    {"package": {"ecosystem": "Maven", "name": "org.example:core-lib"},
     "ranges": [{"type": "ECOSYSTEM", "events": [{"introduced": "2.0"}]}]},
    {"package": {"ecosystem": "npm", "name": "core-lib"},
     "ranges": [{"type": "SEMVER", "events": [{"introduced": "0"}, {"fixed": "1.0.0"}]}]}
  ],
  "database_specific": {"severity": "MODERATE"}
}`

const osvMalRecord = `{
  "id": "MAL-2024-1234",
  "modified": "2024-07-01T12:00:00Z",
  "summary": "Malicious code in pkg-typo (npm)",
  "affected": [{
    "package": {"ecosystem": "npm", "name": "pkg-typo"},
    "versions": ["1.0.0", "1.0.1"],
    "database_specific": {"malicious-origins": [{"source": "x"}]}
  }],
  "database_specific": {"severity": 5}
}`

func TestParseOSV(t *testing.T) {
	f := func(x float64) *float64 { return &x }
	day := func(s string) time.Time { tm, _ := time.Parse(time.RFC3339, s); return tm }
	for _, c := range []struct {
		name, eco, rec string
		want           *Advisory
	}{
		{"npm with CVSS v3 and SEMVER", "npm", osvNPMRecord, &Advisory{
			ID: "ADV-2024-0001", Kind: "vulnerability", Summary: "Prototype pollution in widget",
			Severity: "CRITICAL", CVSS: f(9.8), Aliases: []string{"CVE-2024-00001"},
			Published: day("2024-03-01T00:00:00Z"), Modified: day("2024-03-05T10:20:30.123456Z"),
			Affected: []Affected{
				{Package: "@acme/widget", HasFix: true, Ranges: []Range{{Type: "SEMVER", Events: []Event{{Introduced: "0"}, {Fixed: "1.5.2"}}}}},
				{Package: "widget-lite", Ranges: []Range{{Type: "SEMVER", Events: []Event{{Introduced: "2.0.0"}, {LastAffected: "2.1.0"}}}}},
			},
		}},
		{"PyPI ECOSYSTEM, GIT dropped, affected severity", "PyPI", osvPyPIRecord, &Advisory{
			ID: "PYADV-2023-17", Kind: "vulnerability", Severity: "MEDIUM", CVSS: f(6.1),
			Aliases: []string{"CVE-2023-00017"}, Modified: day("2023-11-02T08:00:00Z"),
			Affected: []Affected{{
				Package: "acme-http-utils", Versions: []string{"1.0", "1.1", "2.0"}, HasFix: true,
				Ranges: []Range{{Type: "ECOSYSTEM", Events: []Event{{Introduced: "1.0"}, {Fixed: "2.0.1"}}}},
			}},
		}},
		{"Maven database severity, other ecosystem dropped", "Maven", osvMavenRecord, &Advisory{
			ID: "ADV-2022-0042", Kind: "vulnerability", Summary: "Denial of service in core-lib",
			Severity: "MEDIUM", Modified: day("2022-06-01T00:00:00Z"),
			Affected: []Affected{{Package: "org.example:core-lib", Ranges: []Range{{Type: "ECOSYSTEM", Events: []Event{{Introduced: "2.0"}}}}}},
		}},
		{"malicious with versions", "npm", osvMalRecord, &Advisory{
			ID: "MAL-2024-1234", Kind: "malicious", Summary: "Malicious code in pkg-typo (npm)",
			Severity: "UNKNOWN", Modified: day("2024-07-01T12:00:00Z"),
			Affected: []Affected{{Package: "pkg-typo", Versions: []string{"1.0.0", "1.0.1"}}},
		}},
		{"no entry of the ecosystem", "PyPI", osvMavenRecord, &Advisory{
			ID: "ADV-2022-0042", Kind: "vulnerability", Summary: "Denial of service in core-lib",
			Severity: "MEDIUM", Modified: day("2022-06-01T00:00:00Z"),
		}},
		{"GIT-only range", "Go", `{"id": "ADV-1", "affected": [{"package": {"ecosystem": "Go", "name": "example.com/m"},
			"ranges": [{"type": "GIT", "events": [{"introduced": "0"}, {"fixed": "deadbeef"}]}]}]}`, &Advisory{
			ID: "ADV-1", Kind: "vulnerability", Severity: "UNKNOWN", Affected: []Affected{{Package: "example.com/m"}},
		}},
		{"malformed CVSS falls back", "npm", `{"id": "ADV-2", "severity": [{"type": "CVSS_V3", "score": "CVSS:3.1/AV:N"}],
			"database_specific": {"severity": "low"}}`, &Advisory{ID: "ADV-2", Kind: "vulnerability", Severity: "LOW"}},
		{"v4 only", "npm", `{"id": "ADV-3", "severity": [{"type": "CVSS_V4", "score": "CVSS:4.0/AV:N"}]}`,
			&Advisory{ID: "ADV-3", Kind: "vulnerability", Severity: "UNKNOWN"}},
		{"withdrawn", "npm", `{"id": "ADV-4", "withdrawn": "2024-01-01T00:00:00Z", "affected": []}`, nil},
	} {
		got, err := ParseOSV(c.eco, []byte(c.rec))
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestParseOSVErrors(t *testing.T) {
	for _, rec := range []string{``, `{`, `[]`, `{"modified": "2024-01-01T00:00:00Z"}`, `{"id": 7}`} {
		if a, err := ParseOSV("npm", []byte(rec)); err == nil {
			t.Errorf("ParseOSV(%q) = %+v, want error", rec, a)
		}
	}
}
