package upstream

import (
	"sync"
	"time"

	"rsg/internal/repository/repo"
)

const negMax = 100_000

type negKey struct {
	repoID int64
	path   string
}

// negEntry remembers a 404. It is ignored once the repo changed (the repo
// store hands out a new pointer after every write).
type negEntry struct {
	rp      *repo.Repository
	expires time.Time
}

// negCache remembers paths upstream answered 404 / 410 for.
type negCache struct {
	mu sync.Mutex
	m  map[negKey]negEntry
}

func (c *negCache) hit(rp *repo.Repository, path string, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[negKey{rp.ID, path}]
	return ok && e.rp == rp && now.Before(e.expires)
}

func (c *negCache) add(rp *repo.Repository, path string, now time.Time) {
	ttl := time.Duration(rp.Proxy.NegativeTTLMinutes) * time.Minute
	if rp.Proxy.NegativeTTLMinutes == -1 {
		ttl = 100 * 365 * 24 * time.Hour
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[negKey]negEntry{}
	}
	if len(c.m) >= negMax {
		for k, e := range c.m {
			if !now.Before(e.expires) {
				delete(c.m, k)
			}
		}
		if len(c.m) >= negMax {
			clear(c.m) // ponytail: drops everything when all entries are live; an LRU if that ever matters
		}
	}
	c.m[negKey{rp.ID, path}] = negEntry{rp, now.Add(ttl)}
}
