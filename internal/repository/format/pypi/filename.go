package pypi

import (
	"fmt"
	"strings"
)

// Distribution kinds.
const (
	KindWheel = "wheel"
	KindSdist = "sdist"
)

// Dist is what a distribution file name says about its contents.
type Dist struct {
	Project string // normalized
	Version string
	Kind    string // wheel | sdist
}

// sdistExts are the accepted source archive suffixes (.tar.bz2 and .tgz are
// legacy).
var sdistExts = []string{".tar.gz", ".zip", ".tar.bz2", ".tgz"}

// ParseFilename parses a distribution file name.
//
// Wheels are "name-version(-build)?-python-abi-platform.whl" (the build tag
// starts with a digit). Source archives are "name-version.<ext>"; the name
// may contain "-", so the version is the part after the last "-" that is
// followed by a digit. Other files (eggs, installers) are rejected.
func ParseFilename(filename string) (Dist, error) {
	if base, ok := strings.CutSuffix(filename, ".whl"); ok {
		parts := strings.Split(base, "-")
		if len(parts) != 5 && len(parts) != 6 || len(parts) == 6 && !startsWithDigit(parts[2]) {
			return Dist{}, fmt.Errorf("wheel file name %q: want name-version(-build)?-python-abi-platform.whl", filename)
		}
		for _, p := range parts {
			if p == "" {
				return Dist{}, fmt.Errorf("wheel file name %q: empty component", filename)
			}
		}
		return Dist{Project: Normalize(parts[0]), Version: parts[1], Kind: KindWheel}, nil
	}
	for _, ext := range sdistExts {
		base, ok := strings.CutSuffix(filename, ext)
		if !ok {
			continue
		}
		for i := len(base) - 1; i > 0; i-- {
			if base[i] == '-' && startsWithDigit(base[i+1:]) {
				return Dist{Project: Normalize(base[:i]), Version: base[i+1:], Kind: KindSdist}, nil
			}
		}
		return Dist{}, fmt.Errorf("source archive %q: no version", filename)
	}
	return Dist{}, fmt.Errorf("file name %q: not a wheel or source archive", filename)
}

func startsWithDigit(s string) bool {
	return s != "" && s[0] >= '0' && s[0] <= '9'
}
