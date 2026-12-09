package intel

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
)

// Advisory kinds.
const (
	osvKindMalicious     = "malicious"
	osvKindVulnerability = "vulnerability"
)

// Affected is one affected package of an advisory.
type Affected struct {
	Package  string // key (NormalizeKey)
	Versions []string
	Ranges   []Range
	HasFix   bool // any "fixed" event
}

// Range is an OSV version range; GIT ranges are dropped at parse time.
type Range struct {
	Type   string // "SEMVER" | "ECOSYSTEM"
	Events []Event
}

// Event is one OSV range event; exactly one field is set.
type Event struct{ Introduced, Fixed, LastAffected, Limit string }

// Advisory is a normalized OSV record.
type Advisory struct {
	ID, Kind, Summary, Severity string // Severity LOW|MEDIUM|HIGH|CRITICAL|UNKNOWN
	Aliases                     []string
	CVSS                        *float64
	Published, Modified         time.Time
	Affected                    []Affected // only entries of the file's ecosystem
}

// osvRecord is the subset of the OSV schema (1.x) that is read. Fields whose
// type varies between databases are decoded leniently.
type osvRecord struct {
	ID               string          `json:"id"`
	Withdrawn        string          `json:"withdrawn"`
	Aliases          []string        `json:"aliases"`
	Summary          string          `json:"summary"`
	Published        string          `json:"published"`
	Modified         string          `json:"modified"`
	Severity         []osvSeverity   `json:"severity"`
	Affected         []osvAffected   `json:"affected"`
	Upstream         []string        `json:"upstream"`
	DatabaseSpecific json.RawMessage `json:"database_specific"`
}

type osvSeverity struct {
	Type  string `json:"type"`
	Score string `json:"score"`
}

type osvAffected struct {
	Package struct {
		Ecosystem string `json:"ecosystem"`
		Name      string `json:"name"`
	} `json:"package"`
	Severity []osvSeverity `json:"severity"`
	Ranges   []struct {
		Type   string `json:"type"`
		Events []struct {
			Introduced   string `json:"introduced"`
			Fixed        string `json:"fixed"`
			LastAffected string `json:"last_affected"`
			Limit        string `json:"limit"`
		} `json:"events"`
	} `json:"ranges"`
	Versions          []string        `json:"versions"`
	EcosystemSpecific json.RawMessage `json:"ecosystem_specific"`
}

// ParseOSV parses one OSV record of the file for ecosystem. It returns
// nil, nil for a withdrawn record. Affected entries of other ecosystems are
// dropped, so the result may have no Affected entries.
func ParseOSV(ecosystem string, b []byte) (*Advisory, error) {
	var r osvRecord
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	if r.ID == "" {
		return nil, errors.New("osv: record without id")
	}
	distro := IsDistro(ecosystem)
	if r.Withdrawn != "" || distro && !securityRecord(ecosystem, r.ID) {
		return nil, nil
	}
	a := &Advisory{
		ID:        r.ID,
		Kind:      osvKindVulnerability,
		Summary:   r.Summary,
		Aliases:   append(r.Aliases, r.Upstream...),
		Published: osvTime(r.Published),
		Modified:  osvTime(r.Modified),
	}
	if strings.HasPrefix(r.ID, "MAL-") {
		a.Kind = osvKindMalicious
	}
	severities := r.Severity
	urgency := "UNKNOWN"
	seen := map[string]bool{} // Red Hat repeats an entry per channel
	for _, ra := range r.Affected {
		key := NormalizeKey(ecosystem, ra.Package.Name)
		if distro { // "<ecosystem>:<release>", stored as "<release>/<name>"
			release, ok := strings.CutPrefix(ra.Package.Ecosystem, ecosystem+":")
			if ecosystem == "Red Hat" { // "enterprise_linux:9::baseos": channels share the release
				release, _, _ = strings.Cut(release, "::")
			}
			if !ok || release == "" {
				continue
			}
			key = release + "/" + ra.Package.Name
		} else if ra.Package.Ecosystem != ecosystem {
			continue
		}
		if ra.Package.Name == "" {
			continue
		}
		af := Affected{Package: key, Versions: ra.Versions}
		for _, rr := range ra.Ranges {
			if rr.Type != "SEMVER" && rr.Type != "ECOSYSTEM" {
				continue
			}
			rg := Range{Type: rr.Type}
			module := false
			for _, e := range rr.Events {
				rg.Events = append(rg.Events, Event{e.Introduced, e.Fixed, e.LastAffected, e.Limit})
				module = module || strings.Contains(e.Fixed, ".module")
			}
			if distro && module { // a module stream's build orders wrongly against the base packages
				continue
			}
			for _, e := range rg.Events {
				af.HasFix = af.HasFix || e.Fixed != ""
			}
			af.Ranges = append(af.Ranges, rg)
		}
		if distro && len(af.Ranges) > 0 { // the version list only repeats the range
			af.Versions = nil
		}
		if distro && len(af.Ranges) == 0 && len(af.Versions) == 0 {
			continue
		}
		if distro {
			sig, _ := json.Marshal(af)
			if seen[string(sig)] {
				continue
			}
			seen[string(sig)] = true
		}
		a.Affected = append(a.Affected, af)
		if u := debianUrgency(ra.EcosystemSpecific); severityRank[u] > severityRank[urgency] {
			urgency = u
		}
		if len(r.Severity) == 0 {
			severities = append(severities, ra.Severity...)
		}
	}
	a.CVSS = osvMaxCVSS3(severities)
	switch {
	case a.CVSS != nil:
		a.Severity = SeverityFromScore(*a.CVSS)
	default:
		a.Severity = osvDatabaseSeverity(r.DatabaseSpecific)
	}
	if a.Severity == "UNKNOWN" && distro {
		a.Severity = urgency
		for _, sv := range severities { // Ubuntu's priority
			if p := ubuntuPriority[strings.ToLower(sv.Score)]; sv.Type == "Ubuntu" && severityRank[p] > severityRank[a.Severity] {
				a.Severity = p
			}
		}
		if m := errataSeverity.FindStringSubmatch(r.Summary); m != nil {
			a.Severity = map[string]string{"Critical": "CRITICAL", "Important": "HIGH", "Moderate": "MEDIUM", "Low": "LOW"}[m[1]]
		}
	}
	return a, nil
}

// osvMaxCVSS3 returns the highest valid CVSS v3 base score, or nil.
func osvMaxCVSS3(ss []osvSeverity) *float64 {
	var best *float64
	for _, s := range ss {
		if s.Type != "CVSS_V3" {
			continue
		}
		if score, err := CVSS3BaseScore(s.Score); err == nil && (best == nil || score > *best) {
			best = &score
		}
	}
	return best
}

// osvDatabaseSeverity reads database_specific.severity, or "UNKNOWN".
func osvDatabaseSeverity(raw json.RawMessage) string {
	var ds struct {
		Severity any `json:"severity"`
	}
	_ = json.Unmarshal(raw, &ds) // absent or not an object: UNKNOWN
	s, _ := ds.Severity.(string)
	switch s = strings.ToUpper(strings.TrimSpace(s)); s {
	case "LOW", "HIGH", "CRITICAL", "MEDIUM":
		return s
	case "MODERATE":
		return "MEDIUM"
	}
	return "UNKNOWN"
}

// osvTime parses an RFC 3339 timestamp; absent or malformed gives zero.
func osvTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return t
}

// Distribution ecosystems (spec 044): advisories per release, keyed
// "<release>/<package>".
var distros = map[string][]string{ // the record id prefixes that are security advisories
	"Alpine":      {"ALPINE-"},
	"Debian":      {"DEBIAN-"}, // DSA, DLA and DTSA repeat the DEBIAN- records
	"AlmaLinux":   {"ALSA-"},   // ALBA, ALEA: bug fix and enhancement errata
	"Rocky Linux": {"RLSA-", "RXSA-"},
	"Ubuntu":      {"UBUNTU-"}, // USN and LSN notices repeat the UBUNTU- records (spec 046)
	"Red Hat":     {"RHSA-"},   // RHBA, RHEA: bug fix and enhancement errata
}

// ubuntuPriority maps the Ubuntu CVE tracker's priority to a severity.
var ubuntuPriority = map[string]string{"critical": "CRITICAL", "high": "HIGH", "medium": "MEDIUM", "low": "LOW", "negligible": "LOW"}

// IsDistro reports whether an ecosystem is a distribution's, whose data a
// repository opts into (spec 044).
func IsDistro(ecosystem string) bool { _, ok := distros[ecosystem]; return ok }

func securityRecord(ecosystem, id string) bool {
	for _, p := range distros[ecosystem] {
		if strings.HasPrefix(id, p) {
			return true
		}
	}
	return false
}

// errataSeverity reads the severity errata state in their summary ("Important: openssl security update").
var errataSeverity = regexp.MustCompile(`^(Critical|Important|Moderate|Low):`)

var severityRank = map[string]int{"UNKNOWN": 0, "LOW": 1, "MEDIUM": 2, "HIGH": 3, "CRITICAL": 4}

// debianUrgency maps the Debian security tracker's urgency to a severity.
func debianUrgency(raw json.RawMessage) string {
	var es struct {
		Urgency any `json:"urgency"`
	}
	_ = json.Unmarshal(raw, &es)
	u, _ := es.Urgency.(string)
	switch u {
	case "high":
		return "HIGH"
	case "medium":
		return "MEDIUM"
	case "low", "unimportant":
		return "LOW"
	}
	return "UNKNOWN"
}
