// Package version names the build (spec 072).
package version

import "runtime/debug"

// Version is the release the binary was built as. scripts/release.sh and
// scripts/image.sh set it with -ldflags "-X rsg/internal/platform/version.Version=0.1.0";
// any other build is "dev".
var Version = "dev"

// String is the version, then the commit the build was made from where the
// toolchain recorded one: "0.1.0 (1a2b3c4d5e6f)", "dev (1a2b3c4d5e6f+dirty)".
func String() string {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return Version
	}
	rev, dirty := "", ""
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			if s.Value == "true" {
				dirty = "+dirty"
			}
		}
	}
	if rev == "" {
		return Version
	}
	return Version + " (" + rev[:min(len(rev), 12)] + dirty + ")"
}
