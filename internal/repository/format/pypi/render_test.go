package pypi

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func fileURL(f File) string { return "/repo/r/packages/demo-pkg/" + f.Filename }

func renderPage() *Page {
	return &Page{Name: "demo-pkg", Files: []File{
		{Filename: "demo_pkg-1.0-py3-none-any.whl", Hashes: map[string]string{"sha256": "aa11"},
			RequiresPython: ">=3.8,<4", Size: 1234, UploadTime: "2026-01-02T03:04:05Z"},
		{Filename: "demo-pkg-0.9.tar.gz", Hashes: map[string]string{"sha256": "bb22"}, Yanked: "true"},
		{Filename: "demo-pkg-0.8.tar.gz", Hashes: map[string]string{"sha256": "cc33"}, Yanked: `bad "build" & <more>`},
	}}
}

// sortedWithURLs is renderPage's files as a parser reads them back.
func sortedWithURLs(json bool) []File {
	fs := renderPage().sorted()
	for i := range fs {
		fs[i].URL = fileURL(fs[i])
		if !json {
			fs[i].Size, fs[i].UploadTime = 0, ""
		}
	}
	return fs
}

func TestHTMLRoundTrip(t *testing.T) {
	b := renderPage().HTML(fileURL)
	if b2 := renderPage().HTML(func(f File) string { return fileURL(f) + "#sha256=old" }); string(b2) != string(b) {
		t.Errorf("fragment from fileURL not replaced:\n%s", b2)
	}
	s := string(b)
	for _, want := range []string{
		`<meta name="pypi:repository-version" content="1.1">`,
		`<title>Links for demo-pkg</title>`,
		`<a href="/repo/r/packages/demo-pkg/demo-pkg-0.9.tar.gz#sha256=bb22" data-yanked="">demo-pkg-0.9.tar.gz</a><br/>`,
		`data-requires-python="&gt;=3.8,&lt;4"`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("HTML lacks %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "metadata") {
		t.Errorf("HTML carries a metadata hint:\n%s", s)
	}
	if i, j := strings.Index(s, "demo-pkg-0.8"), strings.Index(s, "demo_pkg-1.0"); i < 0 || j < i {
		t.Errorf("files not sorted by name:\n%s", s)
	}
	p, err := ParseHTML(b, "demo-pkg")
	if err != nil {
		t.Fatal(err)
	}
	if want := (&Page{Name: "demo-pkg", Files: sortedWithURLs(false)}); !reflect.DeepEqual(p, want) {
		t.Errorf("round trip =\n%+v\nwant\n%+v", p, want)
	}
}

func TestJSONRoundTrip(t *testing.T) {
	b := renderPage().JSON(func(f File) string { return fileURL(f) + "#sha256=ignored" })
	var raw struct {
		Meta     map[string]string `json:"meta"`
		Versions []string          `json:"versions"`
		Files    []map[string]any  `json:"files"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	if raw.Meta["api-version"] != "1.1" || !reflect.DeepEqual(raw.Versions, []string{"0.8", "0.9", "1.0"}) {
		t.Errorf("meta/versions = %v %v", raw.Meta, raw.Versions)
	}
	if y := raw.Files[1]["yanked"]; y != true {
		t.Errorf("yanked without reason = %#v, want true", y)
	}
	if y := raw.Files[2]["yanked"]; y != false {
		t.Errorf("not yanked = %#v, want false", y)
	}
	for _, k := range []string{"size", "upload-time", "requires-python"} {
		if _, ok := raw.Files[0][k]; ok {
			t.Errorf("unset %s rendered", k)
		}
	}
	p, err := ParseJSON(b)
	if err != nil {
		t.Fatal(err)
	}
	if want := (&Page{Name: "demo-pkg", Files: sortedWithURLs(true)}); !reflect.DeepEqual(p, want) {
		t.Errorf("round trip =\n%+v\nwant\n%+v", p, want)
	}
	empty := string((&Page{Name: "x"}).JSON(fileURL))
	if !strings.Contains(empty, `"files":[]`) || !strings.Contains(empty, `"versions":[]`) {
		t.Errorf("empty page = %s", empty)
	}
}

func TestRenderEscapes(t *testing.T) {
	evil := `x-1.0"><script>alert(1)</script>.tar.gz`
	p := &Page{Name: `"><script>`, Files: []File{{Filename: evil,
		RequiresPython: `"><script>`, Yanked: `"><script>`, Hashes: map[string]string{"sha256": `"><script>`}}}}
	b := p.HTML(func(f File) string { return `/x?"><script>` })
	if strings.Contains(string(b), "<script>") {
		t.Fatalf("unescaped markup:\n%s", b)
	}
	q, err := ParseHTML(b, "x")
	if err != nil || len(q.Files) != 1 {
		t.Fatalf("ParseHTML: %v %+v", err, q)
	}
	f := q.Files[0]
	if f.Filename != evil || f.RequiresPython != `"><script>` || f.Yanked != `"><script>` || f.Hashes["sha256"] != `"><script>` {
		t.Errorf("escaped values not restored: %+v", f)
	}
	if strings.Contains(string(p.JSON(fileURL)), "<script>") {
		t.Errorf("JSON carries raw markup")
	}
}
