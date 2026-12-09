package upstream

import (
	"context"
	"io"
	"net/http"
	neturl "net/url"
	"strings"
	"sync"
	"time"

	"rsg/internal/repository/repo"
	"rsg/internal/storage/asset"
)

// repoClient is the HTTP client of one proxy repository, valid while the repo
// pointer (the repo store's cached copy) and the outbound version match.
type repoClient struct {
	rp         *repo.Repository
	ver        int
	hc         *http.Client
	user, pass string

	mu     sync.Mutex
	tokens map[string]bearerToken // per Bearer challenge
}

// SetOutbound checks o by building a transport, then makes every repository
// client rebuild on its next use.
func (f *Fetcher) SetOutbound(o Outbound) error {
	if _, err := o.Transport(); err != nil {
		return err
	}
	f.mu.Lock()
	f.out, f.outVer = o, f.outVer+1
	f.mu.Unlock()
	return nil
}

// HTTPClient returns a client using the current outbound settings, for
// downloads that belong to no repository (intel data).
func (f *Fetcher) HTTPClient() (*http.Client, error) {
	f.mu.Lock()
	o := f.out
	f.mu.Unlock()
	tr, err := o.Transport()
	if err != nil {
		return nil, err
	}
	return &http.Client{Transport: tr}, nil
}

func (f *Fetcher) client(rp *repo.Repository) (*repoClient, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.clients[rp.ID]
	if c != nil && c.rp == rp && c.ver == f.outVer {
		return c, nil
	}
	tr, err := f.out.Transport()
	if err != nil {
		return nil, err
	}
	pass, err := f.repos.UpstreamPassword(rp)
	if err != nil {
		return nil, err
	}
	if c != nil {
		c.hc.CloseIdleConnections()
	}
	c = &repoClient{rp: rp, ver: f.outVer, hc: &http.Client{Transport: tr}, user: rp.Proxy.Username, pass: pass, tokens: map[string]bearerToken{}}
	f.clients[rp.ID] = c
	return c, nil
}

// get sends GET url, retrying network errors and 5xx after f.retryDelays,
// and once with a bearer token when the upstream asks for one. With a
// cached copy that has validators, the GET is conditional (spec 051). The
// caller closes the body of the returned response.
// ponytail: every fetch pays the 401 round trip before its cached token is
// used; remember the challenge per image if upstream latency matters.
func (f *Fetcher) get(ctx context.Context, c *repoClient, url, accept string, cached *asset.Asset) (*http.Response, error) {
	bearer := ""
	for i := 0; ; i++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "rsg")
		if accept != "" {
			req.Header.Set("Accept", accept)
		}
		if cached != nil && cached.UpstreamETag != "" {
			req.Header.Set("If-None-Match", cached.UpstreamETag)
		}
		if cached != nil && cached.UpstreamModified != "" {
			req.Header.Set("If-Modified-Since", cached.UpstreamModified)
		}
		switch {
		case bearer != "":
			req.Header.Set("Authorization", "Bearer "+bearer)
		case c.user != "" && sameHost(url, c.rp.Proxy.URL):
			req.SetBasicAuth(c.user, c.pass)
		}
		resp, err := c.hc.Do(req)
		if err == nil && resp.StatusCode == http.StatusUnauthorized && bearer == "" {
			if ch, ok := parseChallenge(resp.Header.Get("WWW-Authenticate")); ok {
				drain(resp)
				if bearer, err = f.token(ctx, c, ch); err != nil {
					return nil, err
				}
				i--
				continue
			}
		}
		if (err == nil && resp.StatusCode < 500) || i == len(f.retryDelays) {
			return resp, err
		}
		if resp != nil {
			drain(resp)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(f.retryDelays[i]):
		}
	}
}

// sameHost reports whether a and b name the same scheme and host.
func sameHost(a, b string) bool {
	ua, err1 := neturl.Parse(a)
	ub, err2 := neturl.Parse(b)
	return err1 == nil && err2 == nil && ua.Scheme == ub.Scheme && strings.EqualFold(ua.Host, ub.Host)
}

// drain reads a little of the body so the connection can be reused, then closes it.
func drain(resp *http.Response) {
	io.CopyN(io.Discard, resp.Body, 64<<10)
	resp.Body.Close()
}
