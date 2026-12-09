package pypi

import (
	"reflect"
	"testing"
)

func names(p *Page) []string {
	var r []string
	for _, f := range p.Files {
		r = append(r, f.Filename)
	}
	return r
}

func samplePage() *Page {
	return &Page{Name: "demo", Files: []File{
		{Filename: "demo-1.0.tar.gz"},
		{Filename: "demo-1.0-py3-none-any.whl"},
		{Filename: "demo-2.0.tar.gz"},
		{Filename: "demo-1.0-py2.7.egg"},
	}}
}

func TestVersions(t *testing.T) {
	if got := samplePage().Versions(); !reflect.DeepEqual(got, []string{"1.0", "2.0"}) {
		t.Errorf("Versions = %v", got)
	}
	if got := (&Page{}).Versions(); got == nil || len(got) != 0 {
		t.Errorf("empty Versions = %#v, want empty non-nil", got)
	}
}

func TestFilter(t *testing.T) {
	for _, tc := range []struct {
		name    string
		keep    func(string) bool
		want    []string
		changed bool
	}{
		{"drop 2.0 and unparseable", func(v string) bool { return v != "2.0" },
			[]string{"demo-1.0.tar.gz", "demo-1.0-py3-none-any.whl"}, true},
		{"drop all", func(string) bool { return false }, nil, true},
	} {
		p := samplePage()
		if got := p.Filter(tc.keep); got != tc.changed {
			t.Errorf("%s: changed = %v", tc.name, got)
		}
		if got := names(p); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: files = %v, want %v", tc.name, got, tc.want)
		}
	}
	p := &Page{Files: []File{{Filename: "demo-1.0.tar.gz"}}}
	if p.Filter(func(string) bool { return true }) || len(p.Files) != 1 {
		t.Errorf("keep all: changed or dropped")
	}
}

func TestAdd(t *testing.T) {
	p := &Page{Name: "demo"}
	p.Add(File{Filename: "demo-1.0.tar.gz", URL: "a"})
	p.Add(File{Filename: "demo-2.0.tar.gz", URL: "b"})
	p.Add(File{Filename: "demo-1.0.tar.gz", URL: "c"})
	want := []File{{Filename: "demo-1.0.tar.gz", URL: "c"}, {Filename: "demo-2.0.tar.gz", URL: "b"}}
	if !reflect.DeepEqual(p.Files, want) {
		t.Errorf("Files = %+v", p.Files)
	}
}

func TestMerge(t *testing.T) {
	if Merge(nil) != nil || Merge([]*Page{nil, nil}) != nil {
		t.Errorf("Merge of no pages not nil")
	}
	a := &Page{Name: "demo", Files: []File{{Filename: "demo-1.0.tar.gz", URL: "a1"}}}
	b := &Page{Name: "other", Files: []File{
		{Filename: "demo-1.0.tar.gz", URL: "b1"},
		{Filename: "demo-2.0.tar.gz", URL: "b2"},
	}}
	got := Merge([]*Page{nil, a, b})
	want := &Page{Name: "demo", Files: []File{
		{Filename: "demo-1.0.tar.gz", URL: "a1"},
		{Filename: "demo-2.0.tar.gz", URL: "b2"},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Merge = %+v", got)
	}
	got.Files[0].URL = "x"
	if a.Files[0].URL != "a1" {
		t.Errorf("Merge shares the file slice with a member")
	}
}
