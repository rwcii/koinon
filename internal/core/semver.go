package core

import (
	"regexp"
	"strings"
)

type semver struct {
	core       [3]string
	prerelease []string
}

var releaseSemver = regexp.MustCompile(
	`^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)` +
		`(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$`,
)

func parseSemver(raw string) (semver, bool) {
	parts := releaseSemver.FindStringSubmatch(strings.TrimSpace(raw))
	if parts == nil {
		return semver{}, false
	}
	v := semver{core: [3]string{parts[1], parts[2], parts[3]}}
	if parts[4] != "" {
		v.prerelease = strings.Split(parts[4], ".")
		for _, id := range v.prerelease {
			if len(id) > 1 && id[0] == '0' && numericVersionIdentifier(id) {
				return semver{}, false
			}
		}
	}
	return v, true
}

func numericVersionIdentifier(id string) bool {
	return strings.Trim(id, "0123456789") == ""
}

// Equal-length decimal strings with no leading zeroes sort numerically as text.
func compareVersionNumbers(a, b string) int {
	if len(a) != len(b) {
		return len(a) - len(b)
	}
	return strings.Compare(a, b)
}

// CompareSemver compares two SemVer 2.0.0 version strings (with optional leading "v").
// It returns ok=false when either string is not a valid SemVer release version.
func CompareSemver(a, b string) (int, bool) {
	va, okA := parseSemver(a)
	vb, okB := parseSemver(b)
	if !okA || !okB {
		return 0, false
	}
	for i, part := range va.core {
		if cmp := compareVersionNumbers(part, vb.core[i]); cmp != 0 {
			return cmp, true
		}
	}

	if len(va.prerelease) == 0 || len(vb.prerelease) == 0 {
		return len(vb.prerelease) - len(va.prerelease), true
	}
	for i := 0; i < min(len(va.prerelease), len(vb.prerelease)); i++ {
		left, right := va.prerelease[i], vb.prerelease[i]
		if left == right {
			continue
		}
		leftNumeric, rightNumeric := numericVersionIdentifier(left), numericVersionIdentifier(right)
		switch {
		case leftNumeric && rightNumeric:
			return compareVersionNumbers(left, right), true
		case leftNumeric:
			return -1, true
		case rightNumeric:
			return 1, true
		default:
			return strings.Compare(left, right), true
		}
	}
	return len(va.prerelease) - len(vb.prerelease), true
}
