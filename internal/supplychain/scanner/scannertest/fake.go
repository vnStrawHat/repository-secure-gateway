// Package scannertest turns a test binary into a fake Trivy CLI: tests point
// the scanner at os.Args[0], and TestMain calls Fake first.
package scannertest

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Report is the file in the cache directory whose content the fake prints;
// when it is missing the fake fails like Trivy without an image.
const Report = "fake-report.json"

// Fake acts as Trivy and exits when the binary was started as Trivy
// ("--version" or "image"); otherwise it returns.
func Fake() {
	if len(os.Args) < 2 || (os.Args[1] != "--version" && os.Args[1] != "image") {
		return
	}
	if os.Args[1] == "--version" {
		fmt.Println(`{"Version":"0.0.0-fake"}`)
		os.Exit(0)
	}
	fail := func(f string, a ...any) {
		fmt.Fprintf(os.Stderr, "fake trivy: "+f+"\n", a...)
		os.Exit(1)
	}
	args := os.Args[2:]
	for _, want := range []string{"--offline-scan", "--skip-db-update", "--skip-java-db-update", "--cache-dir"} {
		if !slices.Contains(args, want) {
			fail("missing %s", want)
		}
	}
	token := os.Getenv("TRIVY_REGISTRY_TOKEN")
	if token == "" || slices.Contains(args, token) {
		fail("the registry token must come by environment only")
	}
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "RSG_") || strings.Contains(strings.ToUpper(k), "PROXY") || k == "PATH" {
			fail("inherited environment variable %s", k)
		}
	}
	// The image, pulled from the gateway with the scanner's token: it must
	// be served even when the rules block it.
	ref := args[len(args)-1]
	host, rest, _ := strings.Cut(ref, "/")
	name, digest, _ := strings.Cut(rest, "@")
	req, _ := http.NewRequest("GET", "http://"+host+"/v2/"+name+"/manifests/"+digest, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.docker.distribution.manifest.v2+json, application/vnd.oci.image.manifest.v1+json")
	res, err := (&http.Client{Transport: &http.Transport{Proxy: nil}}).Do(req)
	if err != nil {
		fail("pull: %v", err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		fail("pull %s: %s", ref, res.Status)
	}
	dir := args[slices.Index(args, "--cache-dir")+1]
	b, err := os.ReadFile(filepath.Join(dir, Report))
	if err != nil {
		fail("%s: unable to inspect the image", ref)
	}
	os.Stdout.Write(b)
	os.Exit(0)
}
