package intel

import (
	"fmt"
	"math"
	"strings"
)

// cvssWeights holds the CVSS v3 base metric weights. PR has its own table
// because its weights depend on the scope.
var cvssWeights = map[string]map[string]float64{
	"AV": {"N": 0.85, "A": 0.62, "L": 0.55, "P": 0.2},
	"AC": {"L": 0.77, "H": 0.44},
	"UI": {"N": 0.85, "R": 0.62},
	"C":  {"H": 0.56, "L": 0.22, "N": 0},
	"I":  {"H": 0.56, "L": 0.22, "N": 0},
	"A":  {"H": 0.56, "L": 0.22, "N": 0},
}

var cvssPR = map[bool]map[string]float64{ // keyed by "scope changed"
	false: {"N": 0.85, "L": 0.62, "H": 0.27},
	true:  {"N": 0.85, "L": 0.68, "H": 0.5},
}

// CVSS3BaseScore computes the base score of a CVSS v3.0 or v3.1 vector
// ("CVSS:3.1/AV:N/AC:L/..."). Temporal and environmental metrics are
// accepted and ignored. Both versions use the v3.1 rounding.
func CVSS3BaseScore(vector string) (float64, error) {
	rest, ok := strings.CutPrefix(vector, "CVSS:3.1/")
	if !ok {
		if rest, ok = strings.CutPrefix(vector, "CVSS:3.0/"); !ok {
			return 0, fmt.Errorf("cvss: %q is not a CVSS v3 vector", vector)
		}
	}
	m := map[string]string{}
	for _, part := range strings.Split(rest, "/") {
		k, v, ok := strings.Cut(part, ":")
		if !ok || k == "" || v == "" {
			return 0, fmt.Errorf("cvss: malformed metric %q", part)
		}
		if _, dup := m[k]; dup {
			return 0, fmt.Errorf("cvss: metric %s repeated", k)
		}
		m[k] = v
	}
	w := map[string]float64{}
	for _, k := range []string{"AV", "AC", "UI", "C", "I", "A"} {
		x, ok := cvssWeights[k][m[k]]
		if !ok {
			return 0, fmt.Errorf("cvss: missing or invalid %s in %q", k, vector)
		}
		w[k] = x
	}
	var changed bool
	switch m["S"] {
	case "U":
	case "C":
		changed = true
	default:
		return 0, fmt.Errorf("cvss: missing or invalid S in %q", vector)
	}
	pr, ok := cvssPR[changed][m["PR"]]
	if !ok {
		return 0, fmt.Errorf("cvss: missing or invalid PR in %q", vector)
	}

	iss := 1 - (1-w["C"])*(1-w["I"])*(1-w["A"])
	impact := 6.42 * iss
	if changed {
		impact = 7.52*(iss-0.029) - 3.25*math.Pow(iss-0.02, 15)
	}
	if impact <= 0 {
		return 0, nil
	}
	exploitability := 8.22 * w["AV"] * w["AC"] * pr * w["UI"]
	if changed {
		return cvssRoundUp(math.Min(1.08*(impact+exploitability), 10)), nil
	}
	return cvssRoundUp(math.Min(impact+exploitability, 10)), nil
}

// cvssRoundUp is "Roundup" of CVSS v3.1 (appendix A): the smallest number
// with one decimal that is equal to or higher than x, robust to floating
// point error.
func cvssRoundUp(x float64) float64 {
	i := int64(math.Round(x * 100000))
	if i%10000 == 0 {
		return float64(i) / 100000
	}
	return float64(i/10000+1) / 10
}

// SeverityFromScore maps a CVSS base score to a severity band.
func SeverityFromScore(s float64) string {
	switch {
	case s >= 9:
		return "CRITICAL"
	case s >= 7:
		return "HIGH"
	case s >= 4:
		return "MEDIUM"
	}
	return "LOW"
}
