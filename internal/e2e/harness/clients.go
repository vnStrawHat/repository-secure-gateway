package harness

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Clients runs package-manager clients with an environment built from
// scratch: their state lives under dir and nothing points them anywhere but
// the gateway.
type Clients struct {
	t    testing.TB
	g    *Gateway
	Dir  string
	User string
	Pass string // password or token
	// Stdin, when set, is the input of the next Run (prompts), then cleared.
	Stdin string
}

// Clients returns a client environment for user/pass in a new directory.
func (g *Gateway) Clients(t testing.TB, name, user, pass string) *Clients {
	t.Helper()
	dir := filepath.Join(g.Dir, "clients", name)
	for _, d := range []string{"home", "tmp", "work"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	return &Clients{t: t, g: g, Dir: dir, User: user, Pass: pass}
}

// Need skips the test when a tool is missing, saying which.
func Need(t testing.TB, tools ...string) {
	t.Helper()
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("SKIP: %s is not installed", tool)
		}
	}
}

// Env is the environment of every client command.
func (c *Clients) Env(extra ...string) []string {
	home, tmp := filepath.Join(c.Dir, "home"), filepath.Join(c.Dir, "tmp")
	e := append(baseEnv(), "HOME="+home, "USERPROFILE="+home, "APPDATA="+filepath.Join(home, "AppData"),
		"LOCALAPPDATA="+filepath.Join(home, "AppData", "Local"), "TMP="+tmp, "TEMP="+tmp, "TMPDIR="+tmp,
		"NO_PROXY=*", "no_proxy=*")
	return append(e, extra...)
}

// Result is a finished client command.
type Result struct {
	Code   int
	Output string
}

// OK reports whether the command exited 0.
func (r Result) OK() bool { return r.Code == 0 }

// Run runs a client command in dir (relative to the client's work dir when
// not absolute) with extra environment, for at most 10 minutes.
func (c *Clients) Run(dir string, env []string, name string, args ...string) Result {
	c.t.Helper()
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(c.Dir, "work", dir)
	}
	os.MkdirAll(dir, 0o750)
	path, err := exec.LookPath(name)
	if err != nil {
		c.t.Fatalf("%s: %v", name, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...) // .cmd tools: CreateProcess runs them through cmd.exe
	cmd.Dir, cmd.Env = dir, c.Env(env...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if c.Stdin != "" {
		cmd.Stdin, c.Stdin = strings.NewReader(c.Stdin), ""
	}
	err = cmd.Run()
	r := Result{Output: out.String()}
	if err != nil {
		r.Code = -1
		if ee, ok := err.(*exec.ExitError); ok {
			r.Code = ee.ExitCode()
		}
	}
	os.WriteFile(filepath.Join(c.Dir, fmt.Sprintf("last-%s.log", filepath.Base(name))), out.Bytes(), 0o640)
	return r
}

// WriteFile writes a file under the client's directory and returns its path.
func (c *Clients) WriteFile(rel, content string) string {
	c.t.Helper()
	p := filepath.Join(c.Dir, rel)
	os.MkdirAll(filepath.Dir(p), 0o750)
	if err := os.WriteFile(p, []byte(content), 0o640); err != nil {
		c.t.Fatal(err)
	}
	return p
}

// RepoURL is the content URL of a repository, ending in "/".
func (c *Clients) RepoURL(repo string) string { return c.g.URL + "/repo/" + repo + "/" }

// AuthURL is RepoURL with the client's credentials in it.
func (c *Clients) AuthURL(repo string) string {
	return "http://" + c.User + ":" + c.Pass + "@" + c.g.Host + "/repo/" + repo + "/"
}
