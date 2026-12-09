package version

import (
	"strings"
	"testing"
)

func TestString(t *testing.T) {
	old := Version
	defer func() { Version = old }()
	Version = "1.2.3"
	// A test binary has no commit recorded; a built one adds " (<commit>)".
	if got := String(); got != "1.2.3" && !strings.HasPrefix(got, "1.2.3 (") {
		t.Fatalf("String() = %q", got)
	}
}
