package cluster

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// Forwarder is a standby's handler: it passes every request to the leader.
// Mount it behind the trusted-proxy middleware, so forwarded headers from
// untrusted peers are already gone; the leader must trust the replicas.
type Forwarder struct {
	log    *slog.Logger
	target atomic.Pointer[url.URL]
	rp     *httputil.ReverseProxy
}

type targetKey struct{}

func NewForwarder(log *slog.Logger) *Forwarder {
	f := &Forwarder{log: log}
	f.rp = &httputil.ReverseProxy{
		Rewrite: rewrite,
		Transport: &http.Transport{
			Proxy:                 nil, // replica to replica, never through an outbound proxy
			DialContext:           (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			MaxIdleConnsPerHost:   64,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
			ExpectContinueTimeout: time.Second,
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			f.log.WarnContext(r.Context(), "cluster: forwarding to the leader", "err", err)
			unavailable(w, "the leader is unreachable")
		},
	}
	return f
}

// SetTarget sets the leader's address; "" means none.
func (f *Forwarder) SetTarget(addr string) {
	u, err := url.Parse(addr)
	if addr == "" || err != nil {
		f.target.Store(nil)
		return
	}
	if old := f.target.Load(); old == nil || old.String() != u.String() {
		f.log.Info("cluster: following the leader", "address", addr)
	}
	f.target.Store(u)
}

// Known reports whether a leader is known (standby readiness).
func (f *Forwarder) Known() bool { return f.target.Load() != nil }

func (f *Forwarder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	u := f.target.Load()
	if u == nil {
		unavailable(w, "no leader yet")
		return
	}
	f.rp.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), targetKey{}, u)))
}

// rewrite keeps the client's Host and scheme and appends the peer to
// X-Forwarded-For, so the leader resolves the client IP and absolute URLs
// as for a direct request.
func rewrite(pr *httputil.ProxyRequest) {
	pr.SetURL(pr.In.Context().Value(targetKey{}).(*url.URL))
	pr.Out.Host = pr.In.Host
	peer, _, err := net.SplitHostPort(pr.In.RemoteAddr)
	if err != nil {
		peer = pr.In.RemoteAddr
	}
	xff := peer
	if prior := pr.In.Header.Values("X-Forwarded-For"); len(prior) > 0 {
		xff = strings.Join(prior, ", ") + ", " + peer
	}
	pr.Out.Header.Set("X-Forwarded-For", xff)
	pr.Out.Header.Set("X-Forwarded-Host", pr.In.Host)
	proto := pr.In.Header.Get("X-Forwarded-Proto")
	if pr.In.TLS != nil {
		proto = "https"
	}
	if proto != "" {
		pr.Out.Header.Set("X-Forwarded-Proto", proto)
	}
}

func unavailable(w http.ResponseWriter, msg string) {
	w.Header().Set("Retry-After", "5")
	http.Error(w, msg+"; retry shortly", http.StatusServiceUnavailable)
}

// Mount adds /leaderz: 200 on the leader, 503 on a standby, for load
// balancers that can send traffic to the leader only.
func Mount(mux *http.ServeMux, leader bool) {
	mux.HandleFunc("GET /leaderz", func(w http.ResponseWriter, r *http.Request) {
		if !leader {
			http.Error(w, "standby", http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte("leader\n"))
	})
}

// Gauge is rsg_leader: 1 on the leader, 0 on a standby.
func Gauge(leader bool) prometheus.Collector {
	v := 0.0
	if leader {
		v = 1
	}
	return prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "rsg_leader", Help: "1 when this replica leads, 0 on a standby (spec 054)."},
		func() float64 { return v })
}
