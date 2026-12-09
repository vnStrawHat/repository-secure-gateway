package pypi

import (
	"reflect"
	"testing"
)

const htmlPage = `<!DOCTYPE html>
<html>
  <head><meta name="pypi:repository-version" content="1.1"><title>Links for Demo.Pkg</title></head>
  <body>
    <h1>Links for Demo.Pkg</h1>
    <a href="../../packages/ab/cd/demo_pkg-1.0-py3-none-any.whl#sha256=aa11" data-requires-python="&gt;=3.8" data-dist-info-metadata="sha256=ff" data-core-metadata="sha256=ff">
      demo_pkg-1.0-py3-none-any.whl
    </a><br/>
    <a href="https://files.example/demo-pkg-1.0.tar.gz#SHA512=bb22" data-yanked>demo-pkg-1.0.tar.gz</a><br/>
    <a href="/files/demo-pkg-0.9.tar.gz?x=1#md5=cc33" data-yanked="broken &amp; unsafe" data-requires-python="&lt;4,&gt;=3.6"></a><br/>
    <a name="no-href">nothing</a>
    <a href="demo-pkg-0.8.zip">demo-pkg-0.8.zip</a>
  </body>
</html>`

func TestParseHTML(t *testing.T) {
	p, err := ParseHTML([]byte(htmlPage), "Demo.Pkg")
	if err != nil {
		t.Fatal(err)
	}
	want := &Page{Name: "demo-pkg", Files: []File{
		{Filename: "demo_pkg-1.0-py3-none-any.whl", URL: "../../packages/ab/cd/demo_pkg-1.0-py3-none-any.whl",
			Hashes: map[string]string{"sha256": "aa11"}, RequiresPython: ">=3.8"},
		{Filename: "demo-pkg-1.0.tar.gz", URL: "https://files.example/demo-pkg-1.0.tar.gz",
			Hashes: map[string]string{"sha512": "bb22"}, Yanked: "true"},
		{Filename: "demo-pkg-0.9.tar.gz", URL: "/files/demo-pkg-0.9.tar.gz?x=1",
			Hashes: map[string]string{"md5": "cc33"}, RequiresPython: "<4,>=3.6", Yanked: "broken & unsafe"},
		{Filename: "demo-pkg-0.8.zip", URL: "demo-pkg-0.8.zip"},
	}}
	if !reflect.DeepEqual(p, want) {
		t.Errorf("ParseHTML =\n%+v\nwant\n%+v", p, want)
	}
}

const jsonPageDoc = `{
  "meta": {"api-version": "1.1", "_last-serial": 123456},
  "name": "Demo_Pkg",
  "files": [
    {"filename": "demo_pkg-1.0-py3-none-any.whl", "url": "https://files.example/a.whl",
     "hashes": {"sha256": "aa11"}, "requires-python": ">=3.8", "yanked": false,
     "size": 1234, "upload-time": "2026-01-02T03:04:05.000000Z",
     "core-metadata": {"sha256": "ff"}, "dist-info-metadata": true},
    {"filename": "demo-pkg-1.0.tar.gz", "url": "b.tar.gz", "hashes": {}, "yanked": true},
    {"filename": "demo-pkg-0.9.tar.gz", "url": "c.tar.gz", "hashes": {}, "yanked": "bad build", "requires-python": null},
    {"filename": "demo-pkg-0.8.tar.gz", "url": "d.tar.gz", "hashes": {}, "yanked": ""}
  ],
  "versions": ["0.8", "0.9", "1.0"]
}`

func TestParseJSON(t *testing.T) {
	p, err := ParseJSON([]byte(jsonPageDoc))
	if err != nil {
		t.Fatal(err)
	}
	want := &Page{Name: "demo-pkg", Files: []File{
		{Filename: "demo_pkg-1.0-py3-none-any.whl", URL: "https://files.example/a.whl",
			Hashes: map[string]string{"sha256": "aa11"}, RequiresPython: ">=3.8",
			Size: 1234, UploadTime: "2026-01-02T03:04:05.000000Z"},
		{Filename: "demo-pkg-1.0.tar.gz", URL: "b.tar.gz", Hashes: map[string]string{}, Yanked: "true"},
		{Filename: "demo-pkg-0.9.tar.gz", URL: "c.tar.gz", Hashes: map[string]string{}, Yanked: "bad build"},
		{Filename: "demo-pkg-0.8.tar.gz", URL: "d.tar.gz", Hashes: map[string]string{}, Yanked: "true"},
	}}
	if !reflect.DeepEqual(p, want) {
		t.Errorf("ParseJSON =\n%+v\nwant\n%+v", p, want)
	}
	if _, err := ParseJSON([]byte(`<html>`)); err == nil {
		t.Errorf("ParseJSON of HTML: no error")
	}
}

func TestParse(t *testing.T) {
	for _, tc := range []struct {
		ct, body string
		json     bool
	}{
		{"application/vnd.pypi.simple.v1+json", jsonPageDoc, true},
		{"application/json; charset=utf-8", jsonPageDoc, true},
		{"", "  " + jsonPageDoc, true},
		{"", htmlPage, false},
		{"text/html", htmlPage, false},
		{"application/vnd.pypi.simple.v1+html", htmlPage, false},
	} {
		p, err := Parse(tc.ct, []byte(tc.body), "demo-pkg")
		if err != nil {
			t.Errorf("Parse(%q): %v", tc.ct, err)
			continue
		}
		// Only the JSON page carries upload times.
		if got := p.Files[0].UploadTime != ""; got != tc.json {
			t.Errorf("Parse(%q): read as JSON = %v, want %v", tc.ct, got, tc.json)
		}
	}
}
