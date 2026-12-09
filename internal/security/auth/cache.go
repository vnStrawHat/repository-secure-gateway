package auth

import "time"

type entry struct {
	userID   int64
	username string
	gen      uint64
	until    time.Time // min(cache TTL, credential expiry)
}

func (s *Service) cacheGet(key string, gen uint64) (entry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.cache[key]
	if !ok || e.gen != gen || time.Now().After(e.until) {
		return entry{}, false
	}
	return e, true
}

func (s *Service) cachePut(key string, e entry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.cache) >= cacheMax {
		// ponytail: clears everything when full; holds only successful
		// lookups, so it fills only with >10k live credentials. LRU if so.
		clear(s.cache)
	}
	s.cache[key] = e
}

func (s *Service) cacheDel(key string) {
	s.mu.Lock()
	delete(s.cache, key)
	s.mu.Unlock()
}

func until(ttl time.Duration, expires *time.Time) time.Time {
	u := time.Now().Add(ttl)
	if expires != nil && expires.Before(u) {
		return *expires
	}
	return u
}
