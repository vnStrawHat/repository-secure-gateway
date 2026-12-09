package npm

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"rsg/internal/supplychain/version"
)

// Packument is a package document. Raw keeps every top-level field;
// versions, dist-tags and time are decoded for editing and written back by
// Bytes. Version manifests keep their unknown fields (numbers as
// json.Number, so they round-trip exactly).
type Packument struct {
	Raw      map[string]json.RawMessage
	Versions map[string]map[string]any
	DistTags map[string]string
	Time     map[string]string
}

// timeLayout is the registry timestamp format (UTC, milliseconds).
const timeLayout = "2006-01-02T15:04:05.000Z"

// decode unmarshals JSON keeping numbers as json.Number.
func decode(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	return d.Decode(v)
}

// ParsePackument parses a packument. Null or absent versions, dist-tags and
// time read as empty; non-string time entries (e.g. an "unpublished"
// object) are dropped.
func ParsePackument(b []byte) (*Packument, error) {
	p := &Packument{}
	if err := decode(b, &p.Raw); err != nil {
		return nil, fmt.Errorf("packument: %w", err)
	}
	if p.Raw == nil {
		return nil, fmt.Errorf("packument: not a JSON object")
	}
	var times map[string]any
	for key, dst := range map[string]any{"versions": &p.Versions, "dist-tags": &p.DistTags, "time": &times} {
		if raw, ok := p.Raw[key]; ok {
			if err := decode(raw, dst); err != nil {
				return nil, fmt.Errorf("packument %s: %w", key, err)
			}
		}
	}
	p.init()
	for k, v := range times {
		if s, ok := v.(string); ok {
			p.Time[k] = s
		}
	}
	for v, m := range p.Versions {
		if m == nil {
			p.Versions[v] = map[string]any{}
		}
	}
	return p, nil
}

func (p *Packument) init() {
	if p.Raw == nil {
		p.Raw = map[string]json.RawMessage{}
	}
	if p.Versions == nil {
		p.Versions = map[string]map[string]any{}
	}
	if p.DistTags == nil {
		p.DistTags = map[string]string{}
	}
	if p.Time == nil {
		p.Time = map[string]string{}
	}
}

// NewPackument returns an empty packument for name.
func NewPackument(name string) *Packument {
	p := &Packument{}
	p.init()
	p.setName(name)
	return p
}

// Name is the package name ("" when absent).
func (p *Packument) Name() string {
	var n string
	json.Unmarshal(p.Raw["name"], &n)
	return n
}

func (p *Packument) setName(name string) {
	b, _ := json.Marshal(name)
	p.Raw["name"], p.Raw["_id"] = b, b
}

// Bytes writes versions, dist-tags and time back into Raw and encodes it.
func (p *Packument) Bytes() []byte {
	p.init()
	// Marshal cannot fail on values decoded from JSON or built from
	// strings and maps.
	p.Raw["versions"], _ = json.Marshal(p.Versions)
	p.Raw["dist-tags"], _ = json.Marshal(p.DistTags)
	p.Raw["time"], _ = json.Marshal(p.Time)
	b, _ := json.Marshal(p.Raw)
	return b
}

// AddVersion stores manifest as version v and sets time[v], time.created
// (when missing) and time.modified to now. It also fills, when missing, the
// top-level name and _id (from the manifest's name) and the manifest's name
// and _id ("name@v").
func (p *Packument) AddVersion(v string, manifest map[string]any, now time.Time) {
	p.init()
	name := p.Name()
	if name == "" {
		name, _ = manifest["name"].(string)
		p.setName(name)
	} else if _, ok := p.Raw["_id"]; !ok {
		p.Raw["_id"] = p.Raw["name"]
	}
	if _, ok := manifest["name"]; !ok {
		manifest["name"] = name
	}
	if _, ok := manifest["_id"]; !ok {
		manifest["_id"] = name + "@" + v
	}
	p.Versions[v] = manifest
	ts := now.UTC().Format(timeLayout)
	p.Time[v] = ts
	if p.Time["created"] == "" {
		p.Time["created"] = ts
	}
	p.Time["modified"] = ts
}

// Filter drops the versions keep rejects, with their time entries, then
// repairs dist-tags (see repairTags). It reports whether the document
// changed.
func (p *Packument) Filter(keep func(v string) bool) bool {
	changed := false
	for v := range p.Versions {
		if !keep(v) {
			delete(p.Versions, v)
			delete(p.Time, v)
			changed = true
		}
	}
	return p.repairTags() || changed
}

// repairTags points every dist-tag whose version is absent at the highest
// non-prerelease version (CompareSemver, ties broken lexically), or removes
// it when there is none. It reports whether a tag changed.
func (p *Packument) repairTags() bool {
	best := ""
	for v := range p.Versions {
		if version.IsPrerelease(v) {
			continue
		}
		if best == "" {
			best = v
		} else if c := version.CompareSemver(v, best); c > 0 || c == 0 && v > best {
			best = v
		}
	}
	changed := false
	for tag, v := range p.DistTags {
		if _, ok := p.Versions[v]; ok {
			continue
		}
		if best == "" {
			delete(p.DistTags, tag)
		} else {
			p.DistTags[tag] = best
		}
		changed = true
	}
	return changed
}

// RewriteTarballs sets each version's dist.tarball to url(file), where file
// is the last path segment of the current dist.tarball, or
// "<unscoped name>-<version>.tgz" when there is none.
func (p *Packument) RewriteTarballs(url func(file string) string) {
	name := p.Name()
	unscoped := name[strings.LastIndex(name, "/")+1:]
	for v, m := range p.Versions {
		dist, _ := m["dist"].(map[string]any)
		if dist == nil {
			dist = map[string]any{}
			m["dist"] = dist
		}
		file := unscoped + "-" + v + ".tgz"
		if t, _ := dist["tarball"].(string); t != "" {
			file = t[strings.LastIndex(t, "/")+1:]
		}
		dist["tarball"] = url(file)
	}
}

// Merge combines the packuments of a group's members, in member order: the
// first member's top-level fields; versions, time entries and dist-tags from
// the first member that has them; then dist-tags are repaired as in Filter.
// Nil members are skipped; with none left, Merge returns nil. Version
// manifests are shared with the members, the maps holding them are not.
func Merge(ps []*Packument) *Packument {
	var r *Packument
	for _, p := range ps {
		if p == nil {
			continue
		}
		if r == nil {
			r = &Packument{Raw: make(map[string]json.RawMessage, len(p.Raw))}
			r.init()
			for k, v := range p.Raw {
				r.Raw[k] = v
			}
		}
		for v, m := range p.Versions {
			if _, ok := r.Versions[v]; !ok {
				r.Versions[v] = m
			}
		}
		for k, t := range p.Time {
			if _, ok := r.Time[k]; !ok {
				r.Time[k] = t
			}
		}
		for tag, v := range p.DistTags {
			if _, ok := r.DistTags[tag]; !ok {
				r.DistTags[tag] = v
			}
		}
	}
	if r != nil {
		r.repairTags()
	}
	return r
}
