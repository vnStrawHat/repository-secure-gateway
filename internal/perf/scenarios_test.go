//go:build perf

package perf

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"strings"
	"testing"
	"time"

	"rsg/internal/e2e/harness"
)

// cached creates maven-proxy over a fault upstream of a fresh origin.
func cached(t *testing.T) (*Gate, *Origin, *harness.Upstream) {
	g := start(t)
	o := NewOrigin(t)
	up := harness.NewUpstream(t, o.URL)
	g.proxy(t, "maven-proxy", up.URL+"/")
	return g, o, up
}

// downloads counts download-log rows of a repository, polling until the
// asynchronous writes settle.
func downloads(g *Gate, repo string, want int) int {
	var n int
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(250 * time.Millisecond) {
		if n = g.QueryInt(`SELECT count(*) FROM download_log d JOIN repository r ON r.id = d.repo_id WHERE r.name = $1`, repo); n >= want {
			break
		}
	}
	return n
}

func TestP1SmallHits(t *testing.T) {
	g, o, up := cached(t)
	paths := make([]string, 100)
	for i := range paths {
		paths[i] = jar("p1", fmt.Sprintf("a%d", i))
		o.Add(paths[i], 4<<10)
		if _, _, err := g.Get(context.Background(), "/repo/maven-proxy"+paths[i], ""); err != nil {
			t.Fatal(err)
		}
	}
	before := downloads(g, "maven-proxy", len(paths))
	up.Reset()
	base := g.Metrics(t)["go_goroutines"]
	stop := g.Peak(t)
	s := Load(64, 0, time.Duration(float64(30*time.Second)**scale), func(i int) (int64, error) {
		p := paths[i%len(paths)]
		_, want := sums(p, 4<<10)
		n, _, err := g.Get(context.Background(), "/repo/maven-proxy"+p, want)
		return n, err
	})
	peak := stop()
	after := g.Settle(t, base, 10)
	rows := downloads(g, "maven-proxy", before+len(s.Lat)) - before
	report(t, "%d req, %.0f req/s, p50 %s, p95 %s, p99 %s, %d errors, peak RSS %s, goroutines %v→%v (peak %v), log rows %d",
		len(s.Lat), s.RPS(), ms(s.P(.5)), ms(s.P(.95)), ms(s.P(.99)), s.Errs, mib(peak["process_resident_memory_bytes"]), base, after, peak["go_goroutines"], rows)
	if s.Errs > 0 {
		t.Errorf("%d errors, first: %v", s.Errs, s.FirstE)
	}
	if n := up.Count("/"); n != 0 {
		t.Errorf("upstream requests during hits: %d", n)
	}
	if after > base+10 {
		t.Errorf("goroutines %v after the run, baseline %v", after, base)
	}
	if rows != len(s.Lat) {
		t.Errorf("download-log rows %d for %d requests", rows, len(s.Lat))
	}
}

func TestP2LargeHits(t *testing.T) {
	g, o, _ := cached(t)
	size := int64(float64(256*mb) * *scale)
	p := jar("p2", "big")
	o.Add(p, size)
	_, want := sums(p, size)
	if _, _, err := g.Get(context.Background(), "/repo/maven-proxy"+p, want); err != nil {
		t.Fatal(err)
	}
	rss := g.Metrics(t)["process_resident_memory_bytes"]
	stop := g.Peak(t)
	s := Load(8, 24, 0, func(int) (int64, error) {
		n, _, err := g.Get(context.Background(), "/repo/maven-proxy"+p, want)
		return n, err
	})
	peak := stop()
	growth := peak["process_resident_memory_bytes"] - rss
	report(t, "%d × %s, %.0f MB/s total, %.0f MB/s per client, RSS +%s, %d errors", len(s.Lat), mib(float64(size)), s.MBps(), s.MBps()/8, mib(growth), s.Errs)
	if s.Errs > 0 {
		t.Errorf("%d errors, first: %v", s.Errs, s.FirstE)
	}
	if growth > 128*mb {
		t.Errorf("RSS grew %s moving %s", mib(growth), mib(float64(s.Bytes)))
	}
}

func TestP3Stampede(t *testing.T) {
	g, o, up := cached(t)
	size := int64(float64(50*mb) * *scale)
	p := jar("p3", "hot")
	o.Add(p, size)
	_, want := sums(p, size)
	up.Set(p, harness.Fault{Delay: 50 * time.Millisecond, Bandwidth: 20 * mb})
	// The upstream time is measured on a twin path, not computed: the
	// bandwidth limiter overshoots at this rate (3.5 s for a nominal 2.5 s).
	twin := jar("p3", "twin")
	o.Add(twin, size)
	up.Set(twin, harness.Fault{Delay: 50 * time.Millisecond, Bandwidth: 20 * mb})
	t0 := time.Now()
	if res, err := http.Get(up.URL + twin); err == nil {
		io.Copy(io.Discard, res.Body)
		res.Body.Close()
	}
	fetch := time.Since(t0)
	ttfb := &Stats{}
	s := Load(200, 200, 0, func(int) (int64, error) {
		n, first, err := g.Get(context.Background(), "/repo/maven-proxy"+p, want)
		ttfb.add(first, 0, nil)
		return n, err
	})
	report(t, "200 clients, %s at 20 MB/s (upstream alone, measured: %s): first byte p50 %s p99 %s, total %s, %d upstream requests, %d errors",
		mib(float64(size)), ms(fetch), ms(ttfb.P(.5)), ms(ttfb.P(.99)), ms(s.Took), up.Hits(p), s.Errs)
	if s.Errs > 0 {
		t.Errorf("%d errors, first: %v", s.Errs, s.FirstE)
	}
	if n := up.Hits(p); n != 1 {
		t.Errorf("upstream requests: %d, want 1", n)
	}
	// Waiters get the body once the fetch is verified and stored (verify
	// before store, 032), so the whole run takes about one fetch plus the
	// local copy, not one fetch per client.
	if s.Took > 2*fetch+5*time.Second {
		t.Errorf("the stampede took %v; one fetch takes %v", s.Took, fetch)
	}
}

func TestP4ColdDistinct(t *testing.T) {
	g, o, up := cached(t)
	count := n(2000)
	for i := range count {
		o.Add(jar("p4", fmt.Sprintf("c%d", i)), mb)
	}
	up.Set("/", harness.Fault{Delay: 50 * time.Millisecond})
	s := Load(32, count, 0, func(i int) (int64, error) {
		p := jar("p4", fmt.Sprintf("c%d", i))
		_, want := sums(p, mb)
		n, _, err := g.Get(context.Background(), "/repo/maven-proxy"+p, want)
		return n, err
	})
	// Each miss is two upstream round trips (artifact, .sha1) of >= 50 ms.
	ideal := 32 / (2 * 0.05)
	report(t, "%d × 1 MB misses, 32 clients: %.0f req/s (ideal ≈ %.0f), p50 %s, p99 %s, %d errors", count, s.RPS(), ideal, ms(s.P(.5)), ms(s.P(.99)), s.Errs)
	if s.Errs > 0 {
		t.Errorf("%d errors, first: %v", s.Errs, s.FirstE)
	}
	// The gate catches serialization (a global lock gives about 10 req/s),
	// not tuning: disk and virus-scanner noise on a dev machine moves the
	// number between runs (127 to 200 req/s measured).
	if s.RPS() < ideal/3 {
		t.Errorf("throughput %.0f req/s, below a third of %.0f", s.RPS(), ideal)
	}
	if n := up.Count("/"); n != 2*count {
		t.Errorf("upstream requests: %d, want %d (artifact and .sha1 once each, no retries)", n, 2*count)
	}
	if strings.Contains(g.Log(), "pool") && strings.Contains(g.Log(), "timeout") {
		t.Error("the log shows database pool timeouts")
	}
}

func TestP5Metadata(t *testing.T) {
	g := start(t)
	o := NewOrigin(t)
	up := harness.NewUpstream(t, o.URL)
	const versions, blocked = 2000, 20
	vs := map[string]any{}
	recs := map[string]string{}
	for i := range versions {
		v := fmt.Sprintf("1.0.%d", i)
		vs[v] = map[string]any{"name": "perf-meta", "version": v, "dist": map[string]any{"tarball": o.URL + "/perf-meta/-/perf-meta-" + v + ".tgz", "shasum": strings.Repeat("0", 40)}}
		if i%(versions/blocked) == 7 {
			id := fmt.Sprintf("MAL-PERF-%d", i)
			recs[id] = fmt.Sprintf(`{"id":%q,"modified":"2026-01-01T00:00:00Z","affected":[{"package":{"ecosystem":"npm","name":"perf-meta"},"versions":[%q]}]}`, id, v)
		}
	}
	doc, _ := json.Marshal(map[string]any{"name": "perf-meta", "versions": vs, "dist-tags": map[string]string{"latest": "1.0.1999"}})
	o.Doc("/perf-meta", doc)
	g.ImportOSV(t, "npm", recs)
	g.Repo(t, map[string]any{"name": "npm-proxy", "format": "npm", "type": "proxy", "proxy": map[string]any{"url": up.URL + "/"}})
	for _, h := range []string{"npm-a", "npm-b"} {
		g.Repo(t, map[string]any{"name": h, "format": "npm", "type": "hosted", "hosted": map[string]any{"write_policy": "allow_once"}})
	}
	g.Repo(t, map[string]any{"name": "npm-group", "format": "npm", "type": "group", "members": []string{"npm-a", "npm-b", "npm-proxy"}})
	var leaked string
	get := func(int) (int64, error) {
		req, _ := http.NewRequest("GET", g.URL+"/repo/npm-group/perf-meta", nil)
		req.SetBasicAuth("admin", g.token)
		res, err := g.C.Do(req)
		if err != nil {
			return 0, err
		}
		defer res.Body.Close()
		var buf bytes.Buffer
		buf.ReadFrom(res.Body)
		if res.StatusCode != 200 {
			return 0, fmt.Errorf("packument: %d", res.StatusCode)
		}
		for id := range recs {
			v := "1.0." + strings.TrimPrefix(id, "MAL-PERF-")
			if bytes.Contains(buf.Bytes(), []byte(`"`+v+`"`)) {
				leaked = v
			}
		}
		return int64(buf.Len()), nil
	}
	first := Load(32, 0, time.Duration(float64(20*time.Second)**scale), get)
	hits := up.Hits("/perf-meta")
	second := Load(32, 0, time.Duration(float64(20*time.Second)**scale), get)
	report(t, "2000-version packument (%s) through a 3-member group, 32 clients: p50 %s, p99 %s, %.0f req/s; upstream packument requests %d then %d",
		mib(float64(first.Bytes)/float64(max(1, len(first.Lat)))), ms(second.P(.5)), ms(second.P(.99)), second.RPS(), hits, up.Hits("/perf-meta")-hits)
	if first.Errs+second.Errs > 0 {
		t.Errorf("errors: %v %v", first.FirstE, second.FirstE)
	}
	if leaked != "" {
		t.Errorf("blocked version %s is in the packument", leaked)
	}
	if n := up.Hits("/perf-meta") - hits; n != 0 {
		t.Errorf("upstream packument requests within the TTL: %d", n)
	}
}

func TestP6GroupFanOut(t *testing.T) {
	g := start(t)
	o := NewOrigin(t)
	ups := map[string]*harness.Upstream{}
	for _, m := range []string{"a", "b", "c"} {
		ups[m] = harness.NewUpstream(t, o.URL)
		g.proxy(t, "proxy-"+m, ups[m].URL+"/"+m+"/")
	}
	g.Repo(t, map[string]any{"name": "group", "format": "maven", "type": "group", "members": []string{"proxy-a", "proxy-b", "proxy-c"}})
	count := n(50)
	for i := range count {
		o.Add("/c"+jar("p6", fmt.Sprintf("f%d", i)), 4<<10)
	}
	round := func() *Stats {
		return Load(16, count, 0, func(i int) (int64, error) {
			n, _, err := g.Get(context.Background(), "/repo/group"+jar("p6", fmt.Sprintf("f%d", i)), "")
			return n, err
		})
	}
	r1 := round()
	a1, b1 := ups["a"].Count("/"), ups["b"].Count("/")
	r2 := round()
	a2, b2 := ups["a"].Count("/")-a1, ups["b"].Count("/")-b1
	report(t, "%d artifacts in the 3rd member: round 1 p50 %s (members 1, 2: %d, %d requests), round 2 p50 %s (%d, %d)", count, ms(r1.P(.5)), a1, b1, ms(r2.P(.5)), a2, b2)
	if r1.Errs+r2.Errs > 0 {
		t.Errorf("errors: %v %v", r1.FirstE, r2.FirstE)
	}
	if a2+b2 != 0 {
		t.Errorf("round 2 asked members 1 and 2 again: %d, %d", a2, b2)
	}
}

func TestP7Uploads(t *testing.T) {
	g := start(t)
	g.Repo(t, map[string]any{"name": "maven-hosted", "format": "maven", "type": "hosted", "hosted": map[string]any{"write_policy": "allow_once", "version_policy": "mixed"}})
	g.Repo(t, map[string]any{"name": "docker-hosted", "format": "docker", "type": "hosted", "hosted": map[string]any{"write_policy": "allow_once"}})
	size := int64(float64(100*mb) * *scale)
	rss := g.Metrics(t)["process_resident_memory_bytes"]
	stop := g.Peak(t)
	s := Load(4, 4, 0, func(i int) (int64, error) {
		p := jar("p7", fmt.Sprintf("u%d", i))
		return size, g.Put("/repo/maven-hosted"+p, p, size)
	})
	layer := int64(float64(1024*mb) * *scale)
	lt0 := time.Now()
	err := g.pushLayer(t, "docker-hosted/perf/big", "layer", layer, 64*mb)
	took := time.Since(lt0)
	peak := stop()
	growth := peak["process_resident_memory_bytes"] - rss
	report(t, "4 × %s deploys: %.0f MB/s; %s layer in 64 MB chunks: %.0f MB/s; RSS +%s", mib(float64(size)), s.MBps(), mib(float64(layer)), float64(layer)/mb/took.Seconds(), mib(growth))
	if s.Errs > 0 || err != nil {
		t.Errorf("errors: %v %v", s.FirstE, err)
	}
	if growth > 128*mb {
		t.Errorf("RSS grew %s", mib(growth))
	}
	for i := range 4 {
		p := jar("p7", fmt.Sprintf("u%d", i))
		if _, want := sums(p, size); func() error { _, _, err := g.Get(context.Background(), "/repo/maven-hosted"+p, want); return err }() != nil {
			t.Errorf("%s: wrong content after the upload", p)
		}
	}
	if f := g.TmpFiles(); len(f) > 0 {
		t.Errorf("temp files: %v", f)
	}
}

// pushLayer uploads content(seed, size) as one blob in chunks.
func (g *Gate) pushLayer(t *testing.T, image, seed string, size, chunk int64) error {
	_, b := g.API.Get(t, "/auth/token?service=rsg&scope=repository:"+image+":pull,push")
	var tok struct{ Token string }
	json.Unmarshal(b, &tok)
	do := func(method, url string, body []byte, hdr ...string) (*http.Response, error) {
		if !strings.HasPrefix(url, "http") {
			url = g.URL + url
		}
		req, _ := http.NewRequest(method, url, bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+tok.Token)
		req.Header.Set("Content-Type", "application/octet-stream")
		for i := 0; i+1 < len(hdr); i += 2 {
			req.Header.Set(hdr[i], hdr[i+1])
		}
		res, err := g.C.Do(req)
		if err == nil {
			res.Body.Close()
		}
		return res, err
	}
	res, err := do("POST", "/v2/"+image+"/blobs/uploads/", nil)
	if err != nil || res.StatusCode != 202 {
		return fmt.Errorf("start: %v %v", err, res)
	}
	loc := res.Header.Get("Location")
	r := content(seed, size)
	buf := make([]byte, chunk)
	for off := int64(0); off < size; {
		m, _ := r.Read(buf[:min(chunk, size-off)])
		for m < int(min(chunk, size-off)) {
			k, err := r.Read(buf[m:min(chunk, size-off)])
			if err != nil {
				break
			}
			m += k
		}
		res, err := do("PATCH", loc, buf[:m], "Content-Range", fmt.Sprintf("%d-%d", off, off+int64(m)-1))
		if err != nil || res.StatusCode != 202 {
			return fmt.Errorf("chunk at %d: %v %v", off, err, res)
		}
		loc = res.Header.Get("Location")
		off += int64(m)
	}
	_, sha := sums(seed, size)
	sep := "?"
	if strings.Contains(loc, "?") {
		sep = "&"
	}
	res, err = do("PUT", loc+sep+"digest=sha256:"+sha, nil)
	if err != nil || res.StatusCode != 201 {
		return fmt.Errorf("finish: %v %v", err, res)
	}
	return nil
}

func TestP8ClientAborts(t *testing.T) {
	g, o, up := cached(t)
	size := int64(float64(256*mb) * *scale)
	up.Set("/", harness.Fault{Bandwidth: 200 * mb})
	// One round: 100 clients cancel a miss at random points; the fetch goes
	// on without them and the artifact ends up complete or absent.
	round := func(name string) (string, map[string]float64, map[string]float64) {
		p := jar("p8", name)
		o.Add(p, size)
		_, want := sums(p, size)
		before := g.Metrics(t)
		Load(100, 100, 0, func(int) (int64, error) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Duration(rand.Int64N(int64(3*time.Second))))
			defer cancel()
			g.Get(ctx, "/repo/maven-proxy"+p, "")
			return 0, nil
		})
		time.Sleep(3 * time.Second)
		if n, _, err := g.Get(context.Background(), "/repo/maven-proxy"+p, want); err != nil || n != size {
			t.Errorf("%s after the aborts: %d bytes, %v", name, n, err)
		}
		g.Settle(t, before["go_goroutines"], 10)
		time.Sleep(2 * time.Second)
		return p, before, g.Metrics(t)
	}
	// Handles follow the runtime's OS threads and the database pool: the
	// first round raises them to a ceiling set by concurrency. A leak also
	// grows in the second round, so that round is the gate.
	p1, b1, a1 := round("first")
	p2, b2, a2 := round("second")
	report(t, "2 × 100 clients abort a %s miss within 3 s: upstream requests %d, %d; handles %v→%v, then %v→%v; goroutines %v→%v",
		mib(float64(size)), up.Hits(p1), up.Hits(p2), b1["process_open_fds"], a1["process_open_fds"], b2["process_open_fds"], a2["process_open_fds"], b2["go_goroutines"], a2["go_goroutines"])
	if a2["go_goroutines"] > b2["go_goroutines"]+10 {
		t.Errorf("goroutines %v, before %v", a2["go_goroutines"], b2["go_goroutines"])
	}
	if a2["process_open_fds"] > b2["process_open_fds"]+20 {
		t.Errorf("handles grew again in the second round: %v → %v", b2["process_open_fds"], a2["process_open_fds"])
	}
	if f := g.TmpFiles(); len(f) > 0 {
		t.Errorf("temp files: %v", f)
	}
}

func TestP9CacheBenefit(t *testing.T) {
	g, o, up := cached(t)
	count := n(200)
	for i := range count {
		o.Add(jar("p9", fmt.Sprintf("b%d", i)), 64<<10)
	}
	up.Set("/", harness.Fault{Delay: 100 * time.Millisecond})
	run := func() *Stats {
		return Load(8, count, 0, func(i int) (int64, error) {
			n, _, err := g.Get(context.Background(), "/repo/maven-proxy"+jar("p9", fmt.Sprintf("b%d", i)), "")
			return n, err
		})
	}
	cold, warm := run(), run()
	report(t, "%d × 64 KB, upstream delay 100 ms: cold p50 %s, warm p50 %s (%.0f×)", count, ms(cold.P(.5)), ms(warm.P(.5)), float64(cold.P(.5))/float64(max(1, warm.P(.5))))
	if cold.Errs+warm.Errs > 0 {
		t.Errorf("errors: %v %v", cold.FirstE, warm.FirstE)
	}
	if warm.P(.5) > cold.P(.5)/5 {
		t.Errorf("warm p50 %v is not 5× below cold %v", warm.P(.5), cold.P(.5))
	}
}

func TestP10Soak(t *testing.T) {
	g, o, _ := cached(t)
	g.Repo(t, map[string]any{"name": "maven-hosted", "format": "maven", "type": "hosted", "hosted": map[string]any{"write_policy": "allow", "version_policy": "mixed"}})
	hot := make([]string, 100)
	for i := range hot {
		hot[i] = jar("p10", fmt.Sprintf("h%d", i))
		o.Add(hot[i], 16<<10)
		g.Get(context.Background(), "/repo/maven-proxy"+hot[i], "")
	}
	type sample struct{ rss, gor, fds, thr float64 }
	var samples []sample
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-done:
				return
			case <-time.After(30 * time.Second):
				m := g.Metrics(t)
				samples = append(samples, sample{m["process_resident_memory_bytes"], m["go_goroutines"], m["process_open_fds"], m["go_threads"]})
			}
		}
	}()
	var miss, fivexx int
	s := Load(32, 0, *soak, func(i int) (int64, error) {
		switch r := rand.IntN(100); {
		case r < 90:
			p := hot[rand.IntN(len(hot))]
			n, _, err := g.Get(context.Background(), "/repo/maven-proxy"+p, "")
			return n, err
		case r < 98:
			miss++
			p := jar("p10", fmt.Sprintf("m%d", i))
			o.Add(p, 256<<10)
			n, _, err := g.Get(context.Background(), "/repo/maven-proxy"+p, "")
			return n, err
		default:
			p := jar("p10", fmt.Sprintf("u%d", i))
			return 1 * mb, g.Put("/repo/maven-hosted"+p, p, 1*mb)
		}
	})
	close(done)
	for _, l := range strings.Split(g.Log(), "\n") {
		if strings.Contains(l, "status=5") {
			fivexx++
		}
	}
	report(t, "%s, 32 clients: %d requests (%.0f req/s), %d errors, %d 5xx; per 30 s (RSS MB, goroutines, handles, threads): %v", *soak, len(s.Lat), s.RPS(), s.Errs, fivexx, func() string {
		var b strings.Builder
		for _, x := range samples {
			fmt.Fprintf(&b, "(%.0f, %.0f, %.0f, %.0f) ", x.rss/mb, x.gor, x.fds, x.thr)
		}
		return b.String()
	}())
	if s.Errs > 0 || fivexx > 0 {
		t.Errorf("%d errors (%v), %d 5xx", s.Errs, s.FirstE, fivexx)
	}
	if len(samples) >= 3 {
		second, last := samples[1], samples[len(samples)-1]
		if last.rss > second.rss*1.1 || last.gor > second.gor+50 {
			t.Errorf("growth: RSS %.0f → %.0f MB, goroutines %.0f → %.0f", second.rss/mb, last.rss/mb, second.gor, last.gor)
		}
		// Each OS thread the runtime adds holds about 9 handles and is never
		// released (a ceiling, measured); handles beyond that are a leak.
		if extra := (last.fds - 9*last.thr) - (second.fds - 9*second.thr); extra > 30 {
			t.Errorf("handles grew by %.0f beyond the new threads: %.0f → %.0f (threads %.0f → %.0f)", extra, second.fds, last.fds, second.thr, last.thr)
		}
	}
	if f := g.TmpFiles(); len(f) > 0 {
		t.Errorf("temp files: %v", f)
	}
}
