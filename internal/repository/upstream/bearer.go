package upstream

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	neturl "net/url"
	"strings"
	"time"
)

// Upstream registries answer 401 with `WWW-Authenticate: Bearer realm=...,
// service=...,scope=...`: the client fetches a token from the realm (with
// the repository's upstream credentials when set) and retries (spec 016).

type bearerToken struct {
	value string
	exp   time.Time
}

// parseChallenge reads the parameters of a Bearer challenge.
func parseChallenge(h string) (map[string]string, bool) {
	rest, ok := strings.CutPrefix(h, "Bearer ")
	if !ok {
		return nil, false
	}
	params := map[string]string{}
	for rest = strings.TrimSpace(rest); rest != ""; {
		key, after, ok := strings.Cut(rest, "=")
		if !ok {
			break
		}
		key = strings.ToLower(strings.TrimSpace(key))
		var val string
		if strings.HasPrefix(after, `"`) {
			end := strings.Index(after[1:], `"`)
			if end < 0 {
				return nil, false
			}
			val, rest = after[1:1+end], after[2+end:]
		} else {
			val, rest, _ = strings.Cut(after, ",")
		}
		params[key] = val
		rest = strings.TrimLeft(rest, ", ")
	}
	return params, params["realm"] != ""
}

// token returns a bearer token for the challenge, cached until it expires.
func (f *Fetcher) token(ctx context.Context, c *repoClient, challenge map[string]string) (string, error) {
	key := challenge["realm"] + "|" + challenge["service"] + "|" + challenge["scope"]
	c.mu.Lock()
	t, ok := c.tokens[key]
	c.mu.Unlock()
	if ok && f.now().Before(t.exp) {
		return t.value, nil
	}
	u, err := neturl.Parse(challenge["realm"])
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return "", fmt.Errorf("bad token realm %q", challenge["realm"])
	}
	q := u.Query()
	for _, k := range []string{"service", "scope"} {
		if challenge[k] != "" {
			q.Set(k, challenge[k])
		}
	}
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "rsg")
	if c.user != "" { // the realm is the upstream's own token service
		req.SetBasicAuth(c.user, c.pass)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return "", err
	}
	defer drain(resp)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("token service: status %d", resp.StatusCode)
	}
	var body struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return "", fmt.Errorf("token service: %w", err)
	}
	t.value = body.Token
	if t.value == "" {
		t.value = body.AccessToken
	}
	if t.value == "" {
		return "", fmt.Errorf("token service: no token")
	}
	life := time.Duration(body.ExpiresIn) * time.Second
	if life < time.Minute {
		life = time.Minute // the protocol default
	}
	t.exp = f.now().Add(life - 10*time.Second)
	c.mu.Lock()
	c.tokens[key] = t
	c.mu.Unlock()
	return t.value, nil
}
