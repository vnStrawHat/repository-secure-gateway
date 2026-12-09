package upstream

import "github.com/prometheus/client_golang/prometheus"

// metrics are the proxy cache counters of 002 §12 (spec 033 finding: they
// were listed but not exposed).
type metrics struct {
	cache *prometheus.CounterVec // repository, result: hit, miss, stale, not_found, negative, error
	bytes *prometheus.CounterVec // repository: body bytes read from upstreams
}

func newMetrics() metrics {
	return metrics{
		cache: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "rsg_proxy_cache_requests_total",
			Help: "Proxy content requests by result: hit (fresh copy), miss (asked upstream: downloaded, or confirmed unchanged with a 304), stale (cached copy after an upstream error), not_found (upstream 404), negative (cached 404), error (upstream failed, nothing cached)."}, []string{"repository", "result"}),
		bytes: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "rsg_upstream_bytes_total",
			Help: "Body bytes read from proxy upstreams."}, []string{"repository"}),
	}
}

// Collectors returns the fetcher's metrics for registration.
func (f *Fetcher) Collectors() []prometheus.Collector {
	return []prometheus.Collector{f.m.cache, f.m.bytes}
}

func (f *Fetcher) count(rp, result string) { f.m.cache.WithLabelValues(rp, result).Inc() }
