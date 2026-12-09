package policy

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"rsg/internal/repository/repo"
	"rsg/internal/storage/asset"
	"rsg/internal/supplychain/intel"
)

// Step is one check of an evaluation, in order, for the why panel.
type Step struct {
	Check  string `json:"check"`  // malicious | whitelist | rules
	Result string `json:"result"` // pass | block | warn | skipped | excepted
	Detail string `json:"detail"`
}

// Explanation is a decision with its steps and the advisories it saw.
type Explanation struct {
	Decision
	Steps      []Step        `json:"steps"`
	Advisories []intel.Match `json:"advisories"`
}

// Engine is the evaluator of spec 018. Rules, exceptions and whitelists are
// kept in memory and reloaded after every change made through the store.
type Engine struct {
	pool  *pgxpool.Pool
	intel *intel.Service
	repos *repo.Store // whitelist_enabled of each repository
	now   func() time.Time

	mu         sync.RWMutex
	rules      []Rule
	exceptions []Exception
	whitelists map[string][]WhitelistEntry // by repository name
}

var _ Evaluator = (*Engine)(nil)

func NewEngine(ctx context.Context, pool *pgxpool.Pool, in *intel.Service, repos *repo.Store) (*Engine, error) {
	e := &Engine{pool: pool, intel: in, repos: repos, now: time.Now}
	return e, e.reload(ctx)
}

// packageKey is the key patterns match: the intel key, or the image or
// chart name for formats without intel.
func packageKey(format string, c asset.Coord) string {
	if format == "docker" || format == "helm" || format == "apk" || format == "apt" || format == "yum" {
		return c.Name // OS packages: the binary package (spec 044)
	}
	return intel.PackageKey(format, c)
}

func (e *Engine) Check(ctx context.Context, t Target, c asset.Coord) (Decision, error) {
	x, err := e.Explain(ctx, t, c)
	return x.Decision, err
}

func (e *Engine) Filter(ctx context.Context, t Target, namespace, name string, versions []string) (map[string]Decision, error) {
	out := make(map[string]Decision, len(versions))
	for _, v := range versions {
		d, err := e.Check(ctx, t, asset.Coord{Namespace: namespace, Name: name, Version: v})
		if err != nil {
			return nil, err
		}
		out[v] = d
	}
	return out, nil
}

// locate is where the advisories of c are looked up for a repository.
func locate(rp *repo.Repository, format string, c asset.Coord) (ecosystem, key string) {
	release := ""
	if rp.Intel != nil {
		release = rp.Intel.Release
	}
	return intel.Locate(format, rp.IntelEcosystem(), release, c)
}

// Affected returns, by advisory id, the affected entries of the package of c
// where Explain looks them up for t: what a version is matched against, each
// range's events in the order of the match.
func (e *Engine) Affected(ctx context.Context, t Target, c asset.Coord) (map[string][]intel.Affected, error) {
	rp, err := e.repos.Get(ctx, t.RepoName)
	if err != nil {
		return nil, err
	}
	out := map[string][]intel.Affected{}
	eco, key := locate(rp, t.Format, c)
	if eco == "" || e.intel == nil {
		return out, nil
	}
	all, err := e.intel.Advisories(ctx, eco, key)
	for _, a := range all {
		af := a.Affected
		af.Ranges = slices.Clone(af.Ranges) // the entries are the lookup's own
		for i, r := range af.Ranges {
			af.Ranges[i].Events = intel.SortEvents(eco, r)
		}
		out[a.ID] = append(out[a.ID], af)
	}
	return out, err
}

// Explain evaluates c for t in the order of 001 §6.4.
func (e *Engine) Explain(ctx context.Context, t Target, c asset.Coord) (Explanation, error) {
	x := Explanation{Decision: Decision{Action: Allow}, Advisories: []intel.Match{}}
	key := packageKey(t.Format, c)
	rp, err := e.repos.Get(ctx, t.RepoName)
	if err != nil {
		return x, err
	}
	if eco, ikey := locate(rp, t.Format, c); eco != "" && e.intel != nil {
		m, err := e.intel.Lookup(ctx, eco, ikey, c.Version)
		if err != nil {
			return x, err
		}
		x.Advisories = m
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	now := e.now()
	excepted := func(advisory string) *Exception {
		for i := range e.exceptions {
			if ex := &e.exceptions[i]; ex.covers(t, key, c.Version, advisory, now) {
				return ex
			}
		}
		return nil
	}
	block := func(reason string) {
		x.Action = Block
		x.Reasons = append(x.Reasons, reason)
	}

	// 1. Malicious: always blocked, only an exception lets it through.
	mal := Step{Check: "malicious", Result: "pass", Detail: "no malicious advisory"}
	for _, m := range x.Advisories {
		if m.Kind != "malicious" {
			continue
		}
		if ex := excepted(m.ID); ex != nil {
			mal.Result, mal.Detail = "excepted", fmt.Sprintf("%s: exception #%d (%s)", m.ID, ex.ID, ex.Reason)
			continue
		}
		mal.Result, mal.Detail = "block", m.ID+": malicious package"
		block(mal.Detail)
	}
	x.Steps = append(x.Steps, mal)

	// 2. Whitelist, when enabled on the repository.
	wl := Step{Check: "whitelist", Result: "skipped", Detail: "whitelist not enabled"}
	if rp.WhitelistEnabled {
		wl.Result, wl.Detail = "block", "not in the whitelist of "+t.RepoName
		for _, en := range e.whitelists[t.RepoName] {
			if PackageMatches(t.Format, en.Package, key) && VersionMatches(t.Format, en.Versions, c.Version) {
				wl.Result, wl.Detail = "pass", "listed as "+en.Package+" "+en.Versions
				break
			}
		}
		if wl.Result == "block" {
			block(wl.Detail)
		}
	}
	x.Steps = append(x.Steps, wl)

	// 3. Rules: block wins over warn.
	x.Steps = append(x.Steps, e.applyRules(&x, t, "images", x.Advisories, func(i int) string { return "" }, excepted))
	return x, nil
}

// applyRules runs the enabled rules of t's repository, except those of
// scope skip, over ms; label(i) prefixes the reason of ms[i]. Block wins
// over warn. The caller holds e.mu.
func (e *Engine) applyRules(x *Explanation, t Target, skip string, ms []intel.Match, label func(int) string, excepted func(string) *Exception) Step {
	rs := Step{Check: "rules", Result: "pass", Detail: "no rule matched"}
	for _, r := range e.rules {
		if rp := repoName(r.Repository); !r.Enabled || r.Scope == skip || (rp != "" && rp != t.RepoName) {
			continue
		}
		for i, m := range ms {
			if !r.matches(m) {
				continue
			}
			if ex := excepted(m.ID); ex != nil {
				if rs.Result == "pass" {
					rs.Result, rs.Detail = "excepted", fmt.Sprintf("%s: exception #%d (%s)", m.ID, ex.ID, ex.Reason)
				}
				continue
			}
			reason := fmt.Sprintf("%s%s (%s): rule %s", label(i), m.ID, m.Severity, r.Name)
			if r.Action == Block {
				rs.Result, rs.Detail = "block", reason
				x.Action = Block
				x.Reasons = append(x.Reasons, reason)
			} else {
				if rs.Result != "block" {
					rs.Result, rs.Detail = "warn", reason
				}
				if x.Action == Allow {
					x.Action = Warn
				}
				x.Reasons = append(x.Reasons, reason)
			}
		}
	}
	return rs
}

// ImageMatch is an advisory of an OS package found in an image (spec 030).
type ImageMatch struct {
	Package string `json:"package"` // "name version"
	Fixed   string `json:"fixed,omitempty"`
	Status  string `json:"status,omitempty"` // the vendor's: fixed, affected, will_not_fix, fix_deferred …
	Target  string `json:"target,omitempty"` // the OS, or the language file
	intel.Match
}

// CheckImage decides a pull of an image of t from its package matches:
// rules of scope images or all, and docker exceptions of the image (their
// versions field is not used, since a pull by digest has no tag).
func (e *Engine) CheckImage(_ context.Context, t Target, image string, ms []ImageMatch) (Decision, error) {
	x := Explanation{Decision: Decision{Action: Allow}}
	e.mu.RLock()
	defer e.mu.RUnlock()
	now := e.now()
	excepted := func(advisory string) *Exception {
		for i := range e.exceptions {
			ex := &e.exceptions[i]
			if (ex.Repository == nil || *ex.Repository == t.RepoName) && ex.Format == t.Format &&
				(ex.ExpiresAt == nil || now.Before(*ex.ExpiresAt)) && (ex.AdvisoryID == "" || ex.AdvisoryID == advisory) &&
				PackageMatches(t.Format, ex.Package, image) {
				return ex
			}
		}
		return nil
	}
	plain := make([]intel.Match, len(ms))
	for i, m := range ms {
		plain[i] = m.Match
	}
	e.applyRules(&x, t, "packages", plain, func(i int) string { return ms[i].Package + ": " }, excepted)
	return x.Decision, nil
}

// matches reports whether a non-malicious advisory meets the rule.
func (r *Rule) matches(m intel.Match) bool {
	if m.Kind == "malicious" {
		return false
	}
	switch r.Fix {
	case "available":
		if !m.HasFix {
			return false
		}
	case "none":
		if m.HasFix {
			return false
		}
	}
	if r.MinSeverity != nil {
		if m.Severity == "UNKNOWN" {
			if r.IncludeUnknown {
				return true
			}
		} else if severityRank[m.Severity] >= severityRank[*r.MinSeverity] {
			return true
		}
	}
	return r.MinCVSS != nil && m.CVSS != nil && *m.CVSS >= *r.MinCVSS
}

// covers reports whether the exception applies to an advisory of a version.
func (ex *Exception) covers(t Target, key, version, advisory string, now time.Time) bool {
	return (ex.Repository == nil || *ex.Repository == t.RepoName) && ex.Format == t.Format &&
		(ex.ExpiresAt == nil || now.Before(*ex.ExpiresAt)) &&
		(ex.AdvisoryID == "" || ex.AdvisoryID == advisory) &&
		PackageMatches(t.Format, ex.Package, key) && VersionMatches(t.Format, ex.Versions, version)
}
