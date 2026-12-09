package harness

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Fault is what the upstream does to the requests whose path contains its
// key. Zero fields do nothing.
type Fault struct {
	Delay     time.Duration // before the response headers
	Bandwidth int           // body bytes per second
	Status    int           // answer this status with an empty body
	Truncate  int64         // close the connection after this many body bytes (Content-Length kept)
	Corrupt   bool          // flip one byte in the middle of the body
	Stall     int64         // send this many body bytes, then hang until the client gives up
	Down      bool          // close the connection without an answer
}

// Upstream is a reverse proxy in front of a real upstream that injects
// faults per path and counts requests.
type Upstream struct {
	URL    string // http://127.0.0.1:<port>
	Prefix string // added to the path Hits is given
	target *url.URL
	srv    *httptest.Server
	mu     sync.Mutex
	faults map[string]Fault
	counts map[string]int
	total  int
}

// NewUpstream starts a fault proxy to target (scheme://host[/prefix]).
func NewUpstream(t testing.TB, target string) *Upstream {
	t.Helper()
	u, err := url.Parse(target)
	if err != nil {
		t.Fatal(err)
	}
	up := &Upstream{target: u, faults: map[string]Fault{}, counts: map[string]int{}}
	rp := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(u)
			// Keep the Host the client used: links the origin writes (PyPI
			// file URLs, npm tarballs) then point back through this proxy,
			// as they would on a real registry.
			r.Out.Host = r.In.Host
		},
		Transport:     &http.Transport{Proxy: nil, MaxIdleConnsPerHost: 256},
		FlushInterval: -1,
		ErrorLog:      nil,
	}
	up.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f := up.record(r.URL.Path)
		if f.Delay > 0 {
			select {
			case <-time.After(f.Delay):
			case <-r.Context().Done():
				return
			}
		}
		switch {
		case f.Down:
			if hj, ok := w.(http.Hijacker); ok {
				c, _, _ := hj.Hijack()
				c.Close()
			}
			return
		case f.Status != 0:
			w.WriteHeader(f.Status)
			return
		}
		if f.Bandwidth > 0 || f.Truncate > 0 || f.Corrupt || f.Stall > 0 {
			w = &faultWriter{ResponseWriter: w, f: f, ctx: r.Context()}
		}
		rp.ServeHTTP(w, r)
	}))
	up.URL = up.srv.URL
	t.Cleanup(up.srv.Close)
	return up
}

func (u *Upstream) record(path string) Fault {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.counts[path]++
	u.total++
	best, f := -1, Fault{}
	for k, v := range u.faults { // the longest matching key wins
		if strings.Contains(path, k) && len(k) > best {
			best, f = len(k), v
		}
	}
	return f
}

// Set applies f to the paths containing key ("" matches every path); the
// longest matching key wins.
func (u *Upstream) Set(key string, f Fault) {
	u.mu.Lock()
	u.faults[key] = f
	u.mu.Unlock()
}

// Clear removes every fault.
func (u *Upstream) Clear() {
	u.mu.Lock()
	u.faults = map[string]Fault{}
	u.mu.Unlock()
}

// Count is the number of requests whose path contains key ("" = all).
func (u *Upstream) Count(key string) int {
	u.mu.Lock()
	defer u.mu.Unlock()
	if key == "" {
		return u.total
	}
	n := 0
	for p, c := range u.counts {
		if strings.Contains(p, key) {
			n += c
		}
	}
	return n
}

// Hits is the number of requests for exactly path.
func (u *Upstream) Hits(path string) int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.counts[u.Prefix+path]
}

// Reset zeroes the counters.
func (u *Upstream) Reset() {
	u.mu.Lock()
	u.counts, u.total = map[string]int{}, 0
	u.mu.Unlock()
}

// faultWriter applies body faults while the reverse proxy writes.
type faultWriter struct {
	http.ResponseWriter
	f       Fault
	ctx     context.Context
	written int64
}

func (w *faultWriter) Write(p []byte) (int, error) {
	if w.f.Corrupt {
		if cl := w.Header().Get("Content-Length"); cl != "" {
			n, _ := strconv.ParseInt(cl, 10, 64)
			mid := n / 2 // flip the byte at the middle of the declared length
			if mid >= w.written && mid < w.written+int64(len(p)) {
				q := append([]byte(nil), p...)
				q[mid-w.written] ^= 0xff
				p = q
			}
		}
	}
	limit := int64(-1)
	if w.f.Truncate > 0 {
		limit = w.f.Truncate
	}
	if w.f.Stall > 0 {
		limit = w.f.Stall
	}
	if limit >= 0 && w.written+int64(len(p)) > limit {
		p = p[:max(0, limit-w.written)]
		w.write(p)
		if f, ok := w.ResponseWriter.(http.Flusher); ok {
			f.Flush()
		}
		if w.f.Stall > 0 {
			select {
			case <-w.ctx.Done():
			case <-time.After(10 * time.Minute):
			}
		}
		panic(http.ErrAbortHandler) // closes the connection mid-body
	}
	return w.write(p)
}

func (w *faultWriter) write(p []byte) (int, error) {
	if w.f.Bandwidth <= 0 {
		n, err := w.ResponseWriter.Write(p)
		w.written += int64(n)
		return n, err
	}
	total := 0
	for len(p) > 0 {
		chunk := min(len(p), max(1, w.f.Bandwidth/10))
		n, err := w.ResponseWriter.Write(p[:chunk])
		w.written += int64(n)
		total += n
		if err != nil {
			return total, err
		}
		if f, ok := w.ResponseWriter.(http.Flusher); ok {
			f.Flush()
		}
		p = p[chunk:]
		select {
		case <-time.After(time.Second * time.Duration(chunk) / time.Duration(w.f.Bandwidth)):
		case <-w.ctx.Done():
			return total, w.ctx.Err()
		}
	}
	return total, nil
}

func (w *faultWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Hijack keeps the Down fault working through the wrapper.
func (w *faultWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return w.ResponseWriter.(http.Hijacker).Hijack()
}

var _ io.Writer = (*faultWriter)(nil)
