//go:build perf

// Package perf measures the gateway under load (spec 033). Gates are
// invariants; the numbers go to .tmp/perf/<date>.md as a baseline.
package perf

import (
	"bufio"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"rsg/internal/e2e/harness"
)

var (
	scale = flag.Float64("perf.scale", 1, "multiplies request counts and sizes")
	soak  = flag.Duration("perf.soak", 2*time.Minute, "P10 duration")
)

const mb = 1 << 20

// n scales a count, at least 1.
func n(v int) int { return max(1, int(float64(v)**scale)) }

// content is the deterministic body of path: size bytes of ChaCha8 seeded
// by the path, so origin, uploader and checker agree without storing it.
func content(path string, size int64) io.Reader {
	return io.LimitReader(rand.NewChaCha8(sha256.Sum256([]byte(path))), size)
}

var digests sync.Map // path|size → [sha1, sha256]

// sums returns the sha1 and sha256 hex of content(path, size).
func sums(path string, size int64) (string, string) {
	k := path + "|" + strconv.FormatInt(size, 10)
	if v, ok := digests.Load(k); ok {
		d := v.([2]string)
		return d[0], d[1]
	}
	h1, h256 := sha1.New(), sha256.New()
	io.Copy(io.MultiWriter(h1, h256), content(path, size))
	d := [2]string{hex.EncodeToString(h1.Sum(nil)), hex.EncodeToString(h256.Sum(nil))}
	digests.Store(k, d)
	return d[0], d[1]
}

// Origin is a synthetic upstream: a path registered with a size serves its
// deterministic content and a .sha1 sidecar; anything else is 404. It runs
// outside the gateway, so its cost does not show in the gateway's metrics.
type Origin struct {
	URL   string
	mu    sync.RWMutex
	sizes map[string]int64
	docs  map[string][]byte // fixed documents (npm packuments)
}

func NewOrigin(t testing.TB) *Origin {
	o := &Origin{sizes: map[string]int64{}, docs: map[string][]byte{}}
	srv := httptest.NewServer(http.HandlerFunc(o.serve))
	t.Cleanup(srv.Close)
	o.URL = srv.URL
	return o
}

func (o *Origin) Add(path string, size int64) {
	o.mu.Lock()
	o.sizes[path] = size
	o.mu.Unlock()
}

func (o *Origin) Doc(path string, b []byte) {
	o.mu.Lock()
	o.docs[path] = b
	o.mu.Unlock()
}

func (o *Origin) serve(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	o.mu.RLock()
	size, ok := o.sizes[p]
	doc, isDoc := o.docs[p]
	side, sideOK := o.sizes[strings.TrimSuffix(p, ".sha1")]
	o.mu.RUnlock()
	switch {
	case isDoc:
		w.Header().Set("Content-Type", "application/json")
		w.Write(doc)
	case ok:
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
		io.Copy(w, content(p, size))
	case strings.HasSuffix(p, ".sha1") && sideOK:
		s1, _ := sums(strings.TrimSuffix(p, ".sha1"), side)
		io.WriteString(w, s1)
	default:
		http.NotFound(w, r)
	}
}

// jar is a Maven path for artifact name.
func jar(group, name string) string {
	return "/com/example/perf/" + group + "/" + name + "/1.0/" + name + "-1.0.jar"
}

// Gate is one perf gateway with a token client.
type Gate struct {
	*harness.Gateway
	C     *http.Client
	token string
}

func start(t *testing.T) *Gate {
	g := harness.Start(t, harness.Options{})
	_, tok := g.Token(t, "perf")
	// One OSV record per ecosystem opens the proxies' intel gate.
	for _, eco := range []string{"Maven", "npm"} {
		g.ImportOSV(t, eco, map[string]string{"PERF-" + eco: fmt.Sprintf(`{"id":"PERF-%s","modified":"2026-01-01T00:00:00Z","affected":[{"package":{"ecosystem":%q,"name":"perf-none"},"versions":["0"]}]}`, eco, eco)})
	}
	return &Gate{Gateway: g, C: harness.NewClient(512), token: tok}
}

// proxy creates a Maven proxy of url.
func (g *Gate) proxy(t *testing.T, name, url string) {
	g.Repo(t, map[string]any{"name": name, "format": "maven", "type": "proxy", "proxy": map[string]any{"url": url}})
}

// Get downloads path, checks its sha256 when want is set, and returns the
// byte count and time to first byte.
func (g *Gate) Get(ctx context.Context, path, want string) (int64, time.Duration, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", g.URL+path, nil)
	req.SetBasicAuth("admin", g.token)
	start := time.Now()
	res, err := g.C.Do(req)
	if err != nil {
		return 0, 0, err
	}
	defer res.Body.Close()
	ttfb := time.Since(start)
	if res.StatusCode != 200 {
		io.Copy(io.Discard, res.Body)
		return 0, ttfb, fmt.Errorf("GET %s: %d", path, res.StatusCode)
	}
	h := sha256.New()
	n, err := io.Copy(h, res.Body)
	if err != nil {
		return n, ttfb, err
	}
	if want != "" && hex.EncodeToString(h.Sum(nil)) != want {
		return n, ttfb, fmt.Errorf("GET %s: wrong sha256", path)
	}
	return n, ttfb, nil
}

// Put uploads content(path, size) to the gateway path at.
func (g *Gate) Put(at, path string, size int64) error {
	req, _ := http.NewRequest("PUT", g.URL+at, content(path, size))
	req.ContentLength = size
	req.SetBasicAuth("admin", g.token)
	res, err := g.C.Do(req)
	if err != nil {
		return err
	}
	io.Copy(io.Discard, res.Body)
	res.Body.Close()
	if res.StatusCode != 201 {
		return fmt.Errorf("PUT %s: %d", at, res.StatusCode)
	}
	return nil
}

// Metrics reads the gateway's /metrics gauges without labels.
func (g *Gate) Metrics(t testing.TB) map[string]float64 {
	res, err := g.C.Get(g.URL + "/metrics")
	if err != nil {
		t.Fatalf("metrics: %v", err)
	}
	defer res.Body.Close()
	out := map[string]float64{}
	sc := bufio.NewScanner(res.Body)
	for sc.Scan() {
		name, val, ok := strings.Cut(sc.Text(), " ")
		if ok && !strings.HasPrefix(name, "#") && !strings.Contains(name, "{") {
			out[name], _ = strconv.ParseFloat(val, 64)
		}
	}
	return out
}

// Peak samples RSS, goroutines and handles every 250 ms until stop is
// called, which returns the maxima.
func (g *Gate) Peak(t testing.TB) func() map[string]float64 {
	peak := map[string]float64{}
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			for k, v := range g.Metrics(t) {
				if k == "process_resident_memory_bytes" || k == "go_goroutines" || k == "process_open_fds" {
					peak[k] = max(peak[k], v)
				}
			}
			select {
			case <-done:
				return
			case <-time.After(250 * time.Millisecond):
			}
		}
	}()
	return func() map[string]float64 { close(done); wg.Wait(); return peak }
}

// Settle waits for goroutines to come back within slack of base, closing
// idle client connections first; it returns the last count.
func (g *Gate) Settle(t testing.TB, base float64, slack float64) float64 {
	g.C.CloseIdleConnections()
	var cur float64
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(250 * time.Millisecond) {
		if cur = g.Metrics(t)["go_goroutines"]; cur <= base+slack {
			break
		}
	}
	return cur
}

// Stats is the result of a load run.
type Stats struct {
	mu     sync.Mutex
	Lat    []time.Duration
	Errs   int
	FirstE error
	Bytes  int64
	Took   time.Duration
}

func (s *Stats) add(d time.Duration, n int64, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Lat = append(s.Lat, d)
	s.Bytes += n
	if err != nil {
		s.Errs++
		if s.FirstE == nil {
			s.FirstE = err
		}
	}
}

func (s *Stats) P(q float64) time.Duration {
	if len(s.Lat) == 0 {
		return 0
	}
	l := slices.Clone(s.Lat)
	slices.Sort(l)
	return l[min(len(l)-1, int(q*float64(len(l))))]
}

func (s *Stats) RPS() float64 { return float64(len(s.Lat)) / s.Took.Seconds() }
func (s *Stats) MBps() float64 {
	return float64(s.Bytes) / mb / s.Took.Seconds()
}

// Load runs do with conc workers, for count calls (count > 0) or for dur.
func Load(conc, count int, dur time.Duration, do func(i int) (int64, error)) *Stats {
	s := &Stats{}
	var next int64
	var mu sync.Mutex
	end := time.Now().Add(dur)
	take := func() (int, bool) {
		mu.Lock()
		defer mu.Unlock()
		if (count > 0 && int(next) >= count) || (count == 0 && time.Now().After(end)) {
			return 0, false
		}
		next++
		return int(next - 1), true
	}
	start := time.Now()
	var wg sync.WaitGroup
	for range conc {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				i, ok := take()
				if !ok {
					return
				}
				t0 := time.Now()
				n, err := do(i)
				s.add(time.Since(t0), n, err)
			}
		}()
	}
	wg.Wait()
	s.Took = time.Since(start)
	return s
}

// report appends a scenario's line to .tmp/perf/<date>.md.
var reportMu sync.Mutex

func report(t *testing.T, format string, args ...any) {
	line := fmt.Sprintf("| %s | %s |", t.Name(), fmt.Sprintf(format, args...))
	t.Log(line)
	reportMu.Lock()
	defer reportMu.Unlock()
	dir := filepath.Join(harness.Root, ".tmp", "perf")
	os.MkdirAll(dir, 0o750)
	p := filepath.Join(dir, time.Now().Format("2006-01-02")+".md")
	_, err := os.Stat(p)
	f, _ := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
	defer f.Close()
	if err != nil {
		fmt.Fprintf(f, "# Perf run %s\n\n%s/%s, %d CPU, scale %g\n\n| Scenario | Numbers |\n|---|---|\n", time.Now().Format(time.RFC3339), runtime.GOOS, runtime.GOARCH, runtime.NumCPU(), *scale)
	}
	fmt.Fprintln(f, line)
}

func ms(d time.Duration) string { return fmt.Sprintf("%.1f ms", float64(d)/float64(time.Millisecond)) }
func mib(v float64) string      { return fmt.Sprintf("%.0f MB", v/mb) }

// TestInstrument checks the fault proxy shapes traffic as configured, so
// the scenarios that rely on it measure something.
func TestInstrument(t *testing.T) {
	o := NewOrigin(t)
	o.Add("/x", 4*mb)
	up := harness.NewUpstream(t, o.URL)
	up.Set("/x", harness.Fault{Delay: 300 * time.Millisecond, Bandwidth: 4 * mb})
	t0 := time.Now()
	res, err := http.Get(up.URL + "/x")
	if err != nil {
		t.Fatal(err)
	}
	ttfb := time.Since(t0)
	n, _ := io.Copy(io.Discard, res.Body)
	res.Body.Close()
	took := time.Since(t0)
	if n != 4*mb || ttfb < 300*time.Millisecond || took < 1100*time.Millisecond || took > 3*time.Second {
		t.Fatalf("4 MB at 4 MB/s after 300 ms: %d bytes, first byte %v, total %v", n, ttfb, took)
	}
}
