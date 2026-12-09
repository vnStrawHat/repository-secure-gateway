package helm

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"

	"rsg/internal/supplychain/version"
)

const (
	maxUpload    = 32 << 20  // compressed chart archive
	maxUnpacked  = 256 << 20 // read while looking for Chart.yaml
	maxChartYAML = 1 << 20
)

var nameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)

// ReadChart returns the Chart.yaml fields of a packaged chart: the file in
// the archive's top directory. It checks apiVersion, name and version.
func ReadChart(archive []byte) (map[string]any, error) {
	zr, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, errors.New("not a gzip archive")
	}
	tr := tar.NewReader(io.LimitReader(zr, maxUnpacked))
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil, errors.New("no Chart.yaml in the archive's top directory")
		}
		if err != nil {
			return nil, errors.New("not a tar archive: " + err.Error())
		}
		parts := strings.Split(strings.TrimPrefix(h.Name, "./"), "/")
		if len(parts) != 2 || parts[1] != "Chart.yaml" || h.Typeflag != tar.TypeReg {
			continue
		}
		if h.Size > maxChartYAML {
			return nil, errors.New("Chart.yaml is over 1 MiB")
		}
		b, err := io.ReadAll(io.LimitReader(tr, maxChartYAML+1))
		if err != nil {
			return nil, err
		}
		return parseChartYAML(b)
	}
}

func parseChartYAML(b []byte) (map[string]any, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return nil, errors.New("Chart.yaml: " + err.Error())
	}
	budget := 100_000
	v, err := value(&doc, &budget, 0)
	if err != nil {
		return nil, err
	}
	f, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("Chart.yaml is not a mapping")
	}
	name, _ := f["name"].(string)
	ver, _ := f["version"].(string)
	api, _ := f["apiVersion"].(string)
	switch {
	case api == "":
		return nil, errors.New("Chart.yaml: apiVersion is required")
	case !nameRE.MatchString(name):
		return nil, errors.New("Chart.yaml: name must be letters, digits, . _ -, at most 100")
	case !version.IsSemver(ver):
		return nil, errors.New("Chart.yaml: version must be SemVer 2")
	}
	return f, nil
}
