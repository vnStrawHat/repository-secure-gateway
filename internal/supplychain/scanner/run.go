package scanner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

var (
	// ErrNoDB: a database is not downloaded yet (the scan is "no-data").
	ErrNoDB = errors.New("scanner database not downloaded yet")
	// ErrUnsupported: nothing Trivy can match was found in the image.
	ErrUnsupported = errors.New("unsupported")
)

const scanTimeout = 30 * time.Minute

// Finding is one vulnerability of one package.
type Finding struct {
	ID       string   `json:"id"`
	Package  string   `json:"package"`
	Version  string   `json:"version"`
	Fixed    string   `json:"fixed,omitempty"`
	Status   string   `json:"status,omitempty"` // fixed | affected | will_not_fix | fix_deferred …
	Severity string   `json:"severity"`         // CRITICAL | HIGH | MEDIUM | LOW | UNKNOWN
	CVSS     *float64 `json:"cvss"`             // v3 score: the severity's source, else NVD, else the highest
	Title    string   `json:"title,omitempty"`
	Target   string   `json:"target"` // the OS, or the language file
}

// Result is what a scan found.
type Result struct {
	OS       string    `json:"os"` // "debian 12.15", "" when none
	EOSL     bool      `json:"eosl,omitempty"`
	Packages int       `json:"packages"`
	Findings []Finding `json:"findings"`
}

// Target is the image to scan through the gateway's own registry.
type Target struct {
	Host     string // host:port of the gateway
	Insecure bool   // TLS without verification, or plain http to a non-loopback host
	Token    string // registry token with pull access to Ref
	Ref      string // <repository>/<image>@sha256:<hex>
}

// env is Trivy's whole environment: nothing is inherited.
func (s *Scanner) env(extra ...string) []string {
	home := filepath.Join(s.dir, "home")
	e := []string{"HOME=" + home, "XDG_CACHE_HOME=" + filepath.Join(home, ".cache"), "TMPDIR=" + s.tmp, "TMP=" + s.tmp, "TEMP=" + s.tmp}
	if runtime.GOOS == "windows" {
		e = append(e, "SYSTEMROOT="+os.Getenv("SYSTEMROOT"), "USERPROFILE="+home)
	}
	return append(e, extra...)
}

func (s *Scanner) command(ctx context.Context, args []string, extraEnv ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, s.bin, args...)
	cmd.Dir = filepath.Join(s.dir, "work")
	cmd.Env = s.env(extraEnv...)
	return cmd
}

// Version returns the version of the Trivy binary.
func (s *Scanner) Version(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := s.command(ctx, []string{"--version", "--format", "json"}).Output()
	if err != nil {
		return "", fmt.Errorf("trivy %s: %w", s.bin, err)
	}
	var v struct{ Version string }
	if err := json.Unmarshal(out, &v); err != nil {
		return "", fmt.Errorf("trivy --version: %w", err)
	}
	return v.Version, nil
}

// trivyReport is the subset of Trivy's JSON report that is read.
type trivyReport struct {
	Metadata struct {
		OS *struct {
			Family string `json:"Family"`
			Name   string `json:"Name"`
			EOSL   bool   `json:"EOSL"`
		} `json:"OS"`
	} `json:"Metadata"`
	Results []struct {
		Target   string            `json:"Target"`
		Class    string            `json:"Class"`
		Packages []json.RawMessage `json:"Packages"`
		Vulns    []struct {
			VulnerabilityID  string `json:"VulnerabilityID"`
			PkgName          string `json:"PkgName"`
			InstalledVersion string `json:"InstalledVersion"`
			FixedVersion     string `json:"FixedVersion"`
			Status           string `json:"Status"`
			Severity         string `json:"Severity"`
			SeveritySource   string `json:"SeveritySource"`
			Title            string `json:"Title"`
			CVSS             map[string]struct {
				V3Score float64 `json:"V3Score"`
			} `json:"CVSS"`
		} `json:"Vulnerabilities"`
	} `json:"Results"`
}

// Scan runs Trivy offline on t.
func (s *Scanner) Scan(ctx context.Context, t Target) (*Result, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.Ready() {
		return nil, ErrNoDB
	}
	ctx, cancel := context.WithTimeout(ctx, scanTimeout)
	defer cancel()
	args := []string{"image", "--cache-dir", s.dir, "--skip-db-update", "--skip-java-db-update", "--offline-scan",
		"--scanners", "vuln", "--list-all-pkgs", "--format", "json", "--quiet", "--timeout", scanTimeout.String()}
	if t.Insecure {
		args = append(args, "--insecure")
	}
	args = append(args, t.Host+"/"+t.Ref)
	var stdout, stderr bytes.Buffer
	cmd := s.command(ctx, args, "TRIVY_REGISTRY_TOKEN="+t.Token)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("trivy: %v: %s", err, lastLine(stderr.String()))
	}
	return parse(stdout.Bytes())
}

func parse(b []byte) (*Result, error) {
	var rep trivyReport
	if err := json.Unmarshal(b, &rep); err != nil {
		return nil, fmt.Errorf("trivy output: %w", err)
	}
	res := &Result{Findings: []Finding{}}
	if o := rep.Metadata.OS; o != nil {
		res.OS, res.EOSL = strings.TrimSpace(o.Family+" "+o.Name), o.EOSL
	}
	for _, r := range rep.Results {
		res.Packages += len(r.Packages)
		for _, v := range r.Vulns {
			f := Finding{ID: v.VulnerabilityID, Package: v.PkgName, Version: v.InstalledVersion, Fixed: v.FixedVersion,
				Status: v.Status, Severity: strings.ToUpper(v.Severity), Title: v.Title, Target: r.Target}
			f.CVSS = score(v.CVSS, v.SeveritySource)
			if f.Severity == "" {
				f.Severity = "UNKNOWN"
			}
			res.Findings = append(res.Findings, f)
		}
	}
	if res.OS == "" && res.Packages == 0 {
		return nil, fmt.Errorf("%w: no OS or packages detected", ErrUnsupported)
	}
	return res, nil
}

// score is the CVSS v3 score of the severity's source, else NVD's, else the
// highest other one: distribution sources often carry no score, and a rule
// on a score that is never set would let everything through.
func score(c map[string]struct {
	V3Score float64 `json:"V3Score"`
}, source string) *float64 {
	best := c[source].V3Score
	if best == 0 {
		best = c["nvd"].V3Score
	}
	if best == 0 {
		for _, v := range c {
			best = max(best, v.V3Score)
		}
	}
	if best == 0 {
		return nil
	}
	return &best
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return lines[len(lines)-1]
}
