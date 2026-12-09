package upstream

import (
	"context"
	"sync"
	"time"

	"rsg/internal/repository/repo"
)

const (
	breakerFailures = 5
	breakerCooldown = 30 * time.Second
	breakerMaxCool  = 10 * time.Minute
)

type breaker struct {
	fails     int
	open      bool
	cooldown  time.Duration
	openUntil time.Time
}

// breakers holds one circuit breaker per repository id.
type breakers struct {
	mu sync.Mutex
	m  map[int64]*breaker
}

// allow reports whether a request may go upstream. When the cooldown of an
// open breaker has ended it lets one trial through and pushes the next one
// a cooldown away, so a trial that never reports cannot block the repo.
func (b *breakers) allow(id int64, now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.m[id]
	if s == nil || !s.open {
		return true
	}
	if now.Before(s.openUntil) {
		return false
	}
	s.openUntil = now.Add(s.cooldown)
	return true
}

// result records an upstream outcome and returns the new repo status on a
// transition ("circuit_open" or "active"), else "".
func (b *breakers) result(id int64, ok bool, now time.Time) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.m == nil {
		b.m = map[int64]*breaker{}
	}
	s := b.m[id]
	if s == nil {
		s = &breaker{}
		b.m[id] = s
	}
	switch {
	case ok:
		wasOpen := s.open
		*s = breaker{}
		if wasOpen {
			return "active"
		}
	case s.open: // the trial failed
		s.cooldown = min(2*s.cooldown, breakerMaxCool)
		s.openUntil = now.Add(s.cooldown)
	default:
		if s.fails++; s.fails >= breakerFailures {
			s.open, s.cooldown, s.openUntil = true, breakerCooldown, now.Add(breakerCooldown)
			return "circuit_open"
		}
	}
	return ""
}

// record feeds the breaker and applies a transition to the repo status.
func (f *Fetcher) record(ctx context.Context, rp *repo.Repository, ok bool) {
	status := f.brk.result(rp.ID, ok, f.now())
	if status == "" {
		return
	}
	f.log.Warn("upstream circuit "+status, "repository", rp.Name, "url", rp.Proxy.URL)
	if err := f.repos.SetStatus(ctx, rp.Name, status); err != nil {
		f.log.Error("set repository status", "repository", rp.Name, "status", status, "err", err)
	}
}
