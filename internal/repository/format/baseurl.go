package format

import "net/http"

// BaseURL is the scheme and host clients used to reach the gateway, for
// absolute URLs in served documents. X-Forwarded-Proto only survives from
// trusted proxies (002 §5).
func BaseURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}
