package docker

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

// session is one blob upload in progress; its data is a local file.
type session struct {
	mu      sync.Mutex
	id      string
	repoID  int64
	image   string
	uid     int64
	file    string
	size    int64
	updated atomic.Int64 // unix nanoseconds of the last activity
}

func (s *session) touch() { s.updated.Store(time.Now().UnixNano()) }

// uploads keeps sessions in memory (single node, 002 §5.4); a restart drops
// them and clients start the upload again.
type uploads struct {
	dir string
	mu  sync.Mutex
	m   map[string]*session
}

func newUploads(dir string) (*uploads, error) {
	if err := os.RemoveAll(dir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	return &uploads{dir: dir, m: map[string]*session{}}, nil
}

func (u *uploads) start(repoID int64, image string, uid int64) (*session, error) {
	b := make([]byte, 16)
	rand.Read(b)
	s := &session{id: hex.EncodeToString(b), repoID: repoID, image: image, uid: uid}
	s.touch()
	s.file = filepath.Join(u.dir, s.id)
	f, err := os.OpenFile(s.file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	f.Close()
	u.mu.Lock()
	u.m[s.id] = s
	u.mu.Unlock()
	return s, nil
}

// get returns the session only to the repository, image and user that
// started it.
func (u *uploads) get(id string, repoID int64, image string, uid int64) *session {
	u.mu.Lock()
	defer u.mu.Unlock()
	s := u.m[id]
	if s == nil || s.repoID != repoID || s.image != image || s.uid != uid {
		return nil
	}
	return s
}

func (u *uploads) remove(s *session) {
	u.mu.Lock()
	delete(u.m, s.id)
	u.mu.Unlock()
	os.Remove(s.file)
}

// expire removes sessions idle for longer than idle; it returns how many.
func (u *uploads) expire(idle time.Duration) int {
	cutoff := time.Now().Add(-idle).UnixNano()
	var old []*session
	u.mu.Lock()
	for _, s := range u.m {
		if s.updated.Load() < cutoff {
			old = append(old, s)
		}
	}
	u.mu.Unlock()
	for _, s := range old {
		u.remove(s)
	}
	return len(old)
}
