package server

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// trustedProxyMW resolves the client IP. X-Forwarded-For/-Proto/-Host are
// honoured only when the direct peer is inside one of the trusted prefixes;
// otherwise they are removed so no later code can trust them by mistake.
func trustedProxyMW(trusted []netip.Prefix) Middleware {
	isTrusted := func(a netip.Addr) bool {
		for _, p := range trusted {
			if p.Contains(a) {
				return true
			}
		}
		return false
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			peer := remoteAddr(r)
			ip := peer
			if peer.IsValid() && isTrusted(peer) {
				// Walk X-Forwarded-For from the right, skipping our own proxies.
				hops := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
				for i := len(hops) - 1; i >= 0; i-- {
					a, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
					if err != nil {
						break
					}
					ip = a.Unmap()
					if !isTrusted(ip) {
						break
					}
				}
				if h := r.Header.Get("X-Forwarded-Host"); h != "" {
					r.Host = h
				}
			} else {
				r.Header.Del("X-Forwarded-For")
				r.Header.Del("X-Forwarded-Proto")
				r.Header.Del("X-Forwarded-Host")
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), keyClientIP, ip)))
		})
	}
}

func remoteAddr(r *http.Request) netip.Addr {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	a, _ := netip.ParseAddr(host)
	return a.Unmap()
}
