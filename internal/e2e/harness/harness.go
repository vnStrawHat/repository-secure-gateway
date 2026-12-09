// Package harness runs the real rsg binary for the use-case (032) and
// performance (033) tests: a fresh database and data directory per gateway,
// an admin API client, a fault-injecting upstream and client environments.
package harness

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Root is the project root (the directory holding go.mod).
var Root = func() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
}()

var (
	buildOnce sync.Once
	binPath   string
	buildErr  error
)

// binary builds rsg once per test process into .tmp/e2e/bin.
func binary(t testing.TB) string {
	t.Helper()
	buildOnce.Do(func() {
		binPath = filepath.Join(Root, ".tmp", "e2e", "bin", "rsg"+exeSuffix())
		cmd := exec.Command("go", "build", "-o", binPath, "./cmd/rsg")
		cmd.Dir = Root
		var out bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &out
		if err := cmd.Run(); err != nil {
			buildErr = fmt.Errorf("go build: %v\n%s", err, out.String())
		}
	})
	if buildErr != nil {
		t.Fatal(buildErr)
	}
	return binPath
}

func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

// Gateway is one running rsg process.
type Gateway struct {
	t        testing.TB
	URL      string // http://127.0.0.1:<port>
	Host     string // 127.0.0.1:<port>
	Dir      string // run directory: data/, clients/, upstream/
	DataDir  string
	Password string // admin password
	dsn      string
	key      string
	cluster  bool
	cmd      *exec.Cmd
	logFile  *os.File
	done     chan error
	dbMu     sync.Mutex
	db       *pgx.Conn
	*API
}

// Options adjust a gateway.
type Options struct {
	// PoolMax sets pool_max_conns on the gateway's DSN (0: the driver default).
	PoolMax int
	// Cluster runs it as a replica (spec 054): add more with Peer.
	Cluster bool
}

// Start creates a database and data directory and starts the gateway; both
// are removed when the test ends (the run directory stays when the test
// failed, for its log).
func Start(t testing.TB, o Options) *Gateway {
	t.Helper()
	name := "e2e_" + strings.ToLower(rand.Text()[:12])
	g := &Gateway{t: t, Dir: filepath.Join(Root, ".tmp", "e2e", name), Password: "Adm1n-" + rand.Text()[:16], cluster: o.Cluster}
	g.DataDir = filepath.Join(g.Dir, "data")
	if err := os.MkdirAll(g.DataDir, 0o750); err != nil {
		t.Fatal(err)
	}
	g.dsn = createDB(t, name, o.PoolMax)
	k := make([]byte, 32)
	rand.Read(k)
	g.key = base64.StdEncoding.EncodeToString(k)
	g.Host = freePort(t)
	g.URL = "http://" + g.Host
	g.API = &API{base: g.URL, user: "admin", pw: g.Password, c: NewClient(64)}
	g.start()
	t.Cleanup(func() {
		g.Stop()
		if !t.Failed() && os.Getenv("E2E_KEEP") == "" {
			os.RemoveAll(g.Dir)
		}
	})
	return g
}

// Peer starts another replica on the same database, secret key and admin
// password, with its own port and data dir (spec 054). Its default file
// store is the first replica's: one machine, so a shared directory.
func (g *Gateway) Peer(t testing.TB) *Gateway {
	t.Helper()
	p := &Gateway{t: t, Dir: g.Dir + "-" + strings.ToLower(rand.Text()[:6]), Password: g.Password, dsn: g.dsn, key: g.key, cluster: g.cluster}
	p.DataDir = filepath.Join(p.Dir, "data")
	if err := os.MkdirAll(p.DataDir, 0o750); err != nil {
		t.Fatal(err)
	}
	p.Host = freePort(t)
	p.URL = "http://" + p.Host
	p.API = &API{base: p.URL, user: "admin", pw: p.Password, c: NewClient(64)}
	p.start()
	t.Cleanup(func() {
		p.Stop()
		if !t.Failed() && os.Getenv("E2E_KEEP") == "" {
			os.RemoveAll(p.Dir)
		}
	})
	return p
}

// Start starts a stopped gateway again (Stop is a crash).
func (g *Gateway) Start() {
	g.t.Helper()
	g.start()
}

func (g *Gateway) start() {
	g.t.Helper()
	var err error
	g.logFile, err = os.OpenFile(filepath.Join(g.Dir, "rsg.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o640)
	if err != nil {
		g.t.Fatal(err)
	}
	cmd := exec.Command(binary(g.t), "-config", "")
	cmd.Dir = g.Dir
	cmd.Env = append(baseEnv(), "RSG_LISTEN="+g.Host, "RSG_DATABASE_DSN="+g.dsn, "RSG_DATA_DIR="+g.DataDir,
		"RSG_SECRET_KEY="+g.key, "RSG_INITIAL_ADMIN_PASSWORD="+g.Password, "RSG_LOG_FORMAT=text", "RSG_TRIVY="+os.Getenv("E2E_TRIVY"))
	if g.cluster {
		cmd.Env = append(cmd.Env, "RSG_CLUSTER_ENABLED=true", "RSG_NODE_NAME="+g.Host, "RSG_ADVERTISE_URL="+g.URL, "RSG_TRUSTED_PROXIES=127.0.0.0/8")
	}
	cmd.Stdout, cmd.Stderr = g.logFile, g.logFile
	if err := cmd.Start(); err != nil {
		g.t.Fatal(err)
	}
	g.cmd, g.done = cmd, make(chan error, 1)
	go func() { g.done <- cmd.Wait() }()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-g.done:
			g.t.Fatalf("rsg exited at start: %v\n%s", err, g.Log())
		default:
		}
		if res, err := http.Get(g.URL + "/readyz"); err == nil {
			res.Body.Close()
			if res.StatusCode == 200 {
				return
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	g.t.Fatalf("rsg not ready after 60 s\n%s", g.Log())
}

// Stop kills the gateway (abruptly, like a crash or a pod kill).
func (g *Gateway) Stop() {
	if g.cmd == nil {
		return
	}
	g.cmd.Process.Kill()
	<-g.done
	g.cmd = nil
	g.logFile.Close()
}

// Restart stops and starts the gateway on the same database and data dir.
func (g *Gateway) Restart() {
	g.t.Helper()
	g.Stop()
	g.start()
}

// Log returns the gateway's log so far.
func (g *Gateway) Log() string {
	b, _ := os.ReadFile(filepath.Join(g.Dir, "rsg.log"))
	return string(b)
}

// OrphanBlobs lists blob files (named by their sha256) under the data dir
// that no blob row references.
func (g *Gateway) OrphanBlobs() []string {
	var out []string
	filepath.WalkDir(g.DataDir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && len(d.Name()) == 64 && strings.Trim(d.Name(), "0123456789abcdef") == "" &&
			g.QueryInt(`SELECT count(*) FROM blob WHERE sha256 = $1`, d.Name()) == 0 {
			out = append(out, p)
		}
		return nil
	})
	return out
}

// TmpFiles lists the files left in the gateway's temp dirs: data_dir/tmp and
// the default file store's.
func (g *Gateway) TmpFiles() []string {
	var out []string
	for _, dir := range []string{filepath.Join(g.DataDir, "tmp"), filepath.Join(g.DataDir, "blobs", ".tmp")} {
		filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				out = append(out, p)
			}
			return nil
		})
	}
	return out
}

// QueryInt runs a query that returns one integer on the gateway's
// database, over one connection kept for the test.
func (g *Gateway) QueryInt(sql string, args ...any) int {
	g.t.Helper()
	g.dbMu.Lock()
	defer g.dbMu.Unlock()
	var n int
	var err error
	for range 2 { // a second try on a new connection (the database may have restarted)
		if g.db == nil || g.db.IsClosed() {
			cfg, err := pgxpool.ParseConfig(g.dsn) // accepts pool_max_conns, which a plain connection refuses
			if err != nil {
				g.t.Fatal(err)
			}
			if g.db, err = pgx.ConnectConfig(context.Background(), cfg.ConnConfig); err != nil {
				g.t.Fatal(err)
			}
			c := g.db
			g.t.Cleanup(func() { c.Close(context.Background()) })
		}
		if err = g.db.QueryRow(context.Background(), sql, args...).Scan(&n); err == nil {
			return n
		}
		g.db.Close(context.Background())
	}
	g.t.Fatalf("%s: %v", sql, err)
	return 0
}

// createDB makes an empty database on the dev Postgres and returns its DSN.
func createDB(t testing.TB, name string, poolMax int) string {
	t.Helper()
	base := os.Getenv("RSG_TEST_PG_DSN")
	if base == "" {
		t.Fatal("RSG_TEST_PG_DSN is not set: run scripts/dev-services.sh up and the tests through scripts/e2e.sh")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c, err := pgx.Connect(context.Background(), base)
		if err == nil {
			c.Exec(context.Background(), "DROP DATABASE "+name+" WITH (FORCE)")
			c.Close(context.Background())
		}
	})
	i := strings.LastIndex(base, "/")
	dsn, opts, _ := strings.Cut(base[i+1:], "?")
	_ = dsn
	q := []string{}
	for _, kv := range strings.Split(opts, "&") {
		if kv != "" && !strings.HasPrefix(kv, "pool_max_conns=") {
			q = append(q, kv)
		}
	}
	if poolMax > 0 {
		q = append(q, fmt.Sprintf("pool_max_conns=%d", poolMax))
	}
	out := base[:i+1] + name
	if len(q) > 0 {
		out += "?" + strings.Join(q, "&")
	}
	return out
}

func freePort(t testing.TB) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

// baseEnv is the environment every child process starts from: what the OS
// and the tools need, nothing that points a client somewhere else.
func baseEnv() []string {
	keep := map[string]bool{"PATH": true, "SYSTEMROOT": true, "SYSTEMDRIVE": true, "WINDIR": true, "COMSPEC": true,
		"PATHEXT": true, "JAVA_HOME": true, "MAVEN_HOME": true, "NUMBER_OF_PROCESSORS": true, "PROCESSOR_ARCHITECTURE": true,
		"GOROOT": true, "LANG": true}
	var out []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if keep[strings.ToUpper(k)] {
			out = append(out, kv)
		}
	}
	return out
}
