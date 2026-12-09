package pypi_test

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"rsg/internal/repository/format"
	"rsg/internal/repository/format/pypi"
	"rsg/internal/storage/asset"
)

// TestRebuild: entries removed from the stored project page, or the whole
// page, come back from the stored files; requires-python of listed entries
// stays; an entry without a file is dropped; a second run changes nothing
// (spec 050).
func TestRebuild(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	rp, err := e.Svc.Repos.Get(ctx, "pypi-hosted")
	if err != nil {
		t.Fatal(err)
	}
	file := func(v string) string { return "demo_lib-" + v + "-py3-none-any.whl" }
	for _, v := range []string{"0.9", "1.0", "1.1"} {
		if code, body := upload(e, "pypi-hosted", "demo-lib", v, file(v), "whl "+v, nil); code != 200 {
			t.Fatalf("upload %s: %d %s", v, code, body)
		}
	}
	// 0.9 leaves the index, 1.1 loses its file.
	const path = "/simple/demo-lib/"
	a, _ := e.Svc.Assets.Get(ctx, rp.ID, path)
	b, _ := e.Svc.ReadAll(ctx, a)
	pg, err := pypi.Parse(a.ContentType, b, "demo-lib")
	if err != nil {
		t.Fatal(err)
	}
	pg.Filter(func(v string) bool { return v != "0.9" })
	doc := pg.JSON(func(f pypi.File) string { return f.Filename })
	if _, err := e.Svc.Store(ctx, rp, path, "metadata", pypi.ContentTypeJSON, nil, bytes.NewReader(doc)); err != nil {
		t.Fatal(err)
	}
	if err := e.Svc.Assets.Delete(ctx, rp.ID, "/packages/demo-lib/"+file("1.1")); err != nil {
		t.Fatal(err)
	}

	rebuild := func() {
		t.Helper()
		if err := pypi.Rebuild(ctx, e.Svc, rp, format.RebuildOptions{}, t.Logf); err != nil {
			t.Fatal(err)
		}
	}
	type entry struct {
		Filename       string
		Hashes         map[string]string
		RequiresPython string `json:"requires-python"`
		Size           int64
		UploadTime     string `json:"upload-time"`
	}
	get := func() map[string]entry {
		t.Helper()
		_, body, _ := e.Do("GET", "/repo/pypi-hosted"+path, "", "Accept", pypi.ContentTypeJSON)
		var p struct{ Files []entry }
		if err := json.Unmarshal([]byte(body), &p); err != nil {
			t.Fatalf("%v: %s", err, body)
		}
		out := map[string]entry{}
		for _, f := range p.Files {
			out[f.Filename] = f
		}
		return out
	}
	sha := func() string {
		t.Helper()
		a, err := e.Svc.Assets.Get(ctx, rp.ID, path)
		if err != nil {
			t.Fatal(err)
		}
		return a.SHA256
	}

	rebuild()
	files := get()
	added := files[file("0.9")]
	if len(files) != 2 || files[file("1.0")].RequiresPython != ">=3.9" || added.Hashes["sha256"] != sum("whl 0.9") ||
		added.Size != int64(len("whl 0.9")) || added.UploadTime == "" {
		t.Fatalf("page after removing an entry: %+v", files)
	}
	before := sha()
	rebuild()
	if sha() != before {
		t.Fatal("a second rebuild rewrote the page")
	}

	// The page is gone: created from the files.
	if err := e.Svc.Assets.Delete(ctx, rp.ID, path); err != nil {
		t.Fatal(err)
	}
	rebuild()
	files = get()
	names := []string{}
	for n := range files {
		names = append(names, n)
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{file("0.9"), file("1.0")}) || files[file("1.0")].Hashes["sha256"] != sum("whl 1.0") {
		t.Fatalf("recreated page: %+v", files)
	}
	before = sha()
	rebuild()
	if sha() != before {
		t.Fatal("a second rebuild rewrote the recreated page")
	}

	// A page with no file left is deleted.
	for _, v := range []string{"0.9", "1.0"} {
		e.Svc.Assets.Delete(ctx, rp.ID, "/packages/demo-lib/"+file(v))
	}
	rebuild()
	e.Want("GET", "/repo/pypi-hosted"+path, "", 404)

	proxy, _ := e.Svc.Repos.Get(ctx, "pypi-proxy")
	e.Want("GET", "/repo/pypi-proxy/simple/", "", 200) // caches the parsed names
	if err := pypi.Rebuild(ctx, e.Svc, proxy, format.RebuildOptions{}, t.Logf); err != nil {
		t.Fatal(err)
	}
	e.Want("GET", "/repo/pypi-proxy/simple/", "", 200)
	g, _ := e.Svc.Repos.Get(ctx, "pypi-public")
	if pypi.Rebuild(ctx, e.Svc, g, format.RebuildOptions{}, t.Logf) == nil {
		t.Fatal("a group was rebuilt")
	}
}

// wheel is a wheel holding <distInfo>/METADATA with the given Requires-Python.
func wheel(t *testing.T, distInfo, requires string) string {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	w, _ := zw.Create("demo_lib/__init__.py")
	io.WriteString(w, "")
	w, _ = zw.Create(distInfo + "/METADATA")
	io.WriteString(w, "Metadata-Version: 2.1\r\nName: demo-lib\r\nRequires-Python: "+requires+"\r\n\r\nRequires-Python: wrong\r\n")
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// sdist is a .tar.gz source archive holding <top>/PKG-INFO, after a nested
// PKG-INFO that must not be read.
func sdist(t *testing.T, top, requires string) string {
	t.Helper()
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	tw := tar.NewWriter(zw)
	for _, f := range [][2]string{
		{top + "/demo_lib.egg-info/PKG-INFO", "Requires-Python: wrong\n"},
		{top + "/PKG-INFO", "Metadata-Version: 2.1\nName: demo-lib\nDescription: x\n  continued\nrequires-python: " + requires + "\n"},
	} {
		tw.WriteHeader(&tar.Header{Name: f[0], Mode: 0o644, Size: int64(len(f[1]))})
		io.WriteString(tw, f[1])
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	zw.Close()
	return b.String()
}

// TestRebuildRecover: an added entry takes requires-python from the file's
// core metadata; a page that does not parse, or whose blob is missing, is
// recreated and logged; a second run writes nothing (spec 051).
func TestRebuildRecover(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	rp, err := e.Svc.Repos.Get(ctx, "pypi-hosted")
	if err != nil {
		t.Fatal(err)
	}
	const path = "/simple/demo-lib/"
	whl, tgz := "demo_lib-3.0-py3-none-any.whl", "demo_lib-3.0.tar.gz"
	for name, body := range map[string]string{whl: wheel(t, "demo_lib-3.0.dist-info", ">=3.11"), tgz: sdist(t, "demo_lib-3.0", ">=3.10")} {
		if code, body := upload(e, "pypi-hosted", "demo-lib", "3.0", name, body, nil); code != 200 {
			t.Fatalf("upload %s: %d %s", name, code, body)
		}
	}
	var logs []string
	rebuild := func() {
		t.Helper()
		logs = nil
		logf := func(f string, a ...any) { logs = append(logs, fmt.Sprintf(f, a...)) }
		if err := pypi.Rebuild(ctx, e.Svc, rp, format.RebuildOptions{}, logf); err != nil {
			t.Fatal(err)
		}
	}
	logged := func(s string) bool {
		return slices.ContainsFunc(logs, func(l string) bool { return strings.Contains(l, s) })
	}
	page := func() *asset.Asset {
		t.Helper()
		a, err := e.Svc.Assets.Get(ctx, rp.ID, path)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	check := func(what string) {
		t.Helper()
		code, body, _ := e.Do("GET", "/repo/pypi-hosted"+path, "", "Accept", pypi.ContentTypeJSON)
		var p struct {
			Files []struct {
				Filename       string
				RequiresPython string `json:"requires-python"`
			}
		}
		if code != 200 || json.Unmarshal([]byte(body), &p) != nil {
			t.Fatalf("%s: %d %s", what, code, body)
		}
		got := map[string]string{}
		for _, f := range p.Files {
			got[f.Filename] = f.RequiresPython
		}
		if len(got) != 2 || got[whl] != ">=3.11" || got[tgz] != ">=3.10" {
			t.Fatalf("%s: %+v %s", what, got, body)
		}
		before := page().SHA256
		rebuild()
		if page().SHA256 != before || len(logs) != 1 || !strings.HasSuffix(logs[0], "0 entries added, 0 entries dropped, 0 indexes created") {
			t.Fatalf("%s: a second rebuild rewrote the page or logged more: %q", what, logs)
		}
	}

	if err := e.Svc.Assets.Delete(ctx, rp.ID, path); err != nil {
		t.Fatal(err)
	}
	rebuild()
	check("page deleted")

	if _, err := e.Svc.Store(ctx, rp, path, "metadata", pypi.ContentTypeJSON, nil, strings.NewReader("{not json")); err != nil {
		t.Fatal(err)
	}
	rebuild()
	if !logged("demo-lib: unreadable project page") {
		t.Fatalf("corrupt page not logged: %q", logs)
	}
	check("corrupt page")

	// The recreated page has the same content as the lost one: the blob
	// must still be written again.
	a := page()
	in, _ := e.Svc.Blobs.ByID(a.StoreID)
	if err := in.Store.Delete(ctx, a.SHA256); err != nil {
		t.Fatal(err)
	}
	rebuild()
	if !logged("demo-lib: unreadable project page") {
		t.Fatalf("missing blob not logged: %q", logs)
	}
	check("blob missing")
}

// TestRebuildContentCheck: with a content check, a file whose content is
// missing leaves the project page and is logged; without one it stays
// (spec 052).
func TestRebuildContentCheck(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	rp, _ := e.Svc.Repos.Get(ctx, "pypi-hosted")
	file := func(v string) string { return "gone_lib-" + v + "-py3-none-any.whl" }
	for _, v := range []string{"1.0", "1.1"} {
		if code, body := upload(e, "pypi-hosted", "gone-lib", v, file(v), "whl "+v, nil); code != 200 {
			t.Fatalf("upload %s: %d %s", v, code, body)
		}
	}
	lost := "/packages/gone-lib/" + file("1.1")
	a, err := e.Svc.Assets.Get(ctx, rp.ID, lost)
	if err != nil {
		t.Fatal(err)
	}
	in, _ := e.Svc.Blobs.ByID(a.StoreID)
	if err := in.Store.Delete(ctx, a.SHA256); err != nil {
		t.Fatal(err)
	}
	var log strings.Builder
	rebuild := func(opt format.RebuildOptions) []string {
		t.Helper()
		log.Reset()
		if err := pypi.Rebuild(ctx, e.Svc, rp, opt, func(f string, a ...any) { fmt.Fprintf(&log, f+"\n", a...) }); err != nil {
			t.Fatal(err)
		}
		_, body, _ := e.Do("GET", "/repo/pypi-hosted/simple/gone-lib/", "", "Accept", pypi.ContentTypeJSON)
		var p struct{ Files []struct{ Filename string } }
		if err := json.Unmarshal([]byte(body), &p); err != nil {
			t.Fatalf("%v: %s", err, body)
		}
		var names []string
		for _, f := range p.Files {
			names = append(names, f.Filename)
		}
		slices.Sort(names)
		return names
	}

	if got := rebuild(format.RebuildOptions{}); !slices.Equal(got, []string{file("1.0"), file("1.1")}) || strings.Contains(log.String(), "content missing") {
		t.Fatalf("without a content check: %q\n%s", got, log.String())
	}
	got := rebuild(format.RebuildOptions{Missing: func(_ context.Context, p string) bool { return p == lost }})
	if !slices.Equal(got, []string{file("1.0")}) || !strings.Contains(log.String(), "gone-lib/"+file("1.1")+": content missing") {
		t.Fatalf("with a content check: %q\n%s", got, log.String())
	}
}
