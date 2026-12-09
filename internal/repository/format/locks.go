package format

import "sync"

// Locks serializes work per key (single node: an in-process lock).
type Locks struct {
	mu sync.Mutex
	m  map[string]*sync.Mutex
}

// Lock locks key and returns its unlock function. Entries are never
// removed: one small mutex per package ever written.
func (l *Locks) Lock(key string) func() {
	l.mu.Lock()
	if l.m == nil {
		l.m = map[string]*sync.Mutex{}
	}
	k := l.m[key]
	if k == nil {
		k = &sync.Mutex{}
		l.m[key] = k
	}
	l.mu.Unlock()
	k.Lock()
	return k.Unlock
}
