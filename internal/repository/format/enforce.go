package format

import (
	"context"
	"net/http"

	"github.com/prometheus/client_golang/prometheus"

	"rsg/internal/repository/repo"
	"rsg/internal/security/audit"
	"rsg/internal/security/auth"
	"rsg/internal/storage/asset"
	"rsg/internal/supplychain/policy"
)

// Enforce checks a payload download against the policy and audits block and
// warn decisions (spec 018). The caller writes the 403 on block.
func (s *Services) Enforce(r *http.Request, rc *RequestContext, holder *repo.Repository, c asset.Coord) (policy.Decision, error) {
	d, err := s.Policy.Check(r.Context(), Target(holder), c)
	if err != nil || d.Action == policy.Allow {
		return d, err
	}
	decisions.WithLabelValues(holder.Format, d.Action).Inc()
	ev := auth.AuditEntry(r, "policy."+d.Action, "component", holder.Format+":"+coordString(c), map[string]any{
		"repository": holder.Name, "requested": rc.Repo.Name, "namespace": c.Namespace, "name": c.Name, "version": c.Version, "reasons": d.Reasons,
	})
	if err := audit.Write(context.WithoutCancel(r.Context()), s.Pool, ev); err != nil {
		s.Log.ErrorContext(r.Context(), "policy audit failed", "err", err)
	}
	return d, nil
}

// decisions counts block and warn decisions on downloads (002 §12).
var decisions = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "rsg_policy_decisions_total",
	Help: "Download policy decisions other than allow, by format and action."}, []string{"format", "action"})

// Collectors returns the content layer's metrics for registration.
func Collectors() []prometheus.Collector { return []prometheus.Collector{decisions} }

func coordString(c asset.Coord) string {
	s := c.Name + "@" + c.Version
	if c.Namespace != "" {
		s = c.Namespace + "/" + s
	}
	return s
}
