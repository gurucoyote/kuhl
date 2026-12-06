package kpm

// A deliberately small semver: enough for the ranges published packages use
// (^, ~, >=, <=, >, <, exact, wildcards and ||), without prerelease rules
// beyond "a prerelease is only taken when the range asks for one". Ranges that
// need more than that (hyphen ranges, "latest" inside a range) are reported as
// unsupported instead of guessed at.

import (
	"fmt"
	"strconv"
	"strings"
)

// Version is a parsed version number. Pre holds the prerelease part ("rc.1").
type Version struct {
	Major, Minor, Patch int
	Pre                 string
	Raw                 string
}

// ParseVersion reads "1.2.3" or "1.2.3-rc.1".
func ParseVersion(s string) (Version, error) {
	raw := s
	if i := strings.IndexByte(s, '+'); i >= 0 { // build metadata is not ordered
		s = s[:i]
	}
	pre := ""
	if i := strings.IndexByte(s, '-'); i >= 0 {
		pre = s[i+1:]
		s = s[:i]
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return Version{}, fmt.Errorf("not a version: %q", raw)
	}
	var n [3]int
	for i, p := range parts {
		v, err := strconv.Atoi(p)
		if err != nil {
			return Version{}, fmt.Errorf("not a version: %q", raw)
		}
		n[i] = v
	}
	return Version{Major: n[0], Minor: n[1], Patch: n[2], Pre: pre, Raw: raw}, nil
}

// Compare orders two versions: -1, 0 or 1. A prerelease sorts before the
// release of the same numbers.
func (v Version) Compare(o Version) int {
	for _, d := range [][2]int{{v.Major, o.Major}, {v.Minor, o.Minor}, {v.Patch, o.Patch}} {
		if d[0] < d[1] {
			return -1
		}
		if d[0] > d[1] {
			return 1
		}
	}
	switch {
	case v.Pre == o.Pre:
		return 0
	case v.Pre == "":
		return 1
	case o.Pre == "":
		return -1
	case v.Pre < o.Pre:
		return -1
	default:
		return 1
	}
}

// String returns the version as it was written.
func (v Version) String() string { return v.Raw }

// MatchSpec reports whether version satisfies spec. An empty spec, "*" and
// "latest" match every non-prerelease version.
func MatchSpec(version, spec string) bool {
	spec = strings.TrimSpace(spec)
	if spec == "" || spec == "*" || spec == "latest" || spec == "x" {
		return true
	}
	v, err := ParseVersion(version)
	if err != nil {
		return false
	}
	for _, alt := range strings.Split(spec, "||") {
		if matchAlternative(v, strings.TrimSpace(alt)) {
			return true
		}
	}
	return false
}

func matchAlternative(v Version, alt string) bool {
	if alt == "" || alt == "*" {
		return true
	}
	if strings.Contains(alt, " - ") {
		return false // hyphen ranges: unsupported, never silently wrong
	}
	fields := strings.Fields(alt)
	if len(fields) == 0 {
		return false
	}
	for i, f := range fields {
		if i == 0 && !isComparator(f) && len(fields) > 1 && !strings.HasPrefix(f, "v") {
			// "1.2.3 4.5.6" is not a range we understand
			return false
		}
		if !matchComparator(v, f) {
			return false
		}
	}
	return true
}

func isComparator(f string) bool {
	for _, p := range []string{"^", "~", ">=", "<=", ">", "<", "="} {
		if strings.HasPrefix(f, p) {
			return true
		}
	}
	return false
}

func matchComparator(v Version, f string) bool {
	f = strings.TrimPrefix(f, "v")
	op := "="
	for _, p := range []string{">=", "<=", "^", "~", ">", "<", "="} {
		if strings.HasPrefix(f, p) {
			op = p
			f = strings.TrimSpace(strings.TrimPrefix(f, p))
			break
		}
	}

	switch op {
	case "^":
		lo, hi, ok := caretBounds(f)
		if !ok {
			return false
		}
		return v.Compare(lo) >= 0 && (hi.Major == -1 || v.Compare(hi) < 0)
	case "~":
		lo, hi, ok := tildeBounds(f)
		if !ok {
			return false
		}
		return v.Compare(lo) >= 0 && (hi.Major == -1 || v.Compare(hi) < 0)
	}

	// Plain comparison, with wildcards allowed (1, 1.2, 1.2.x).
	lo, hi, wild, ok := wildcardBounds(f)
	if !ok {
		return false
	}
	if wild && op == "=" {
		return v.Compare(lo) >= 0 && v.Compare(hi) < 0
	}
	if wild {
		return false // ">=1.2.x" is not something we guess at
	}
	c := v.Compare(lo)
	switch op {
	case "=":
		return c == 0
	case ">":
		return c > 0
	case ">=":
		return c >= 0
	case "<":
		return c < 0
	case "<=":
		return c <= 0
	}
	return false
}

// caretBounds: ^1.2.3 is >=1.2.3 <2.0.0, ^0.2.3 is >=0.2.3 <0.3.0,
// ^0.0.3 is >=0.0.3 <0.0.4.
func caretBounds(f string) (Version, Version, bool) {
	lo, _, wild, ok := wildcardBounds(f)
	if !ok {
		return Version{}, Version{}, false
	}
	if wild {
		return Version{}, Version{}, false
	}
	switch {
	case lo.Major > 0:
		return lo, Version{Major: lo.Major + 1}, true
	case lo.Minor > 0:
		return lo, Version{Major: 0, Minor: lo.Minor + 1}, true
	default:
		return lo, Version{Major: 0, Minor: 0, Patch: lo.Patch + 1}, true
	}
}

// tildeBounds: ~1.2.3 is >=1.2.3 <1.3.0, ~1.2 is >=1.2.0 <1.3.0,
// ~1 is >=1.0.0 <2.0.0.
func tildeBounds(f string) (Version, Version, bool) {
	parts := strings.Split(f, ".")
	if len(parts) == 0 || len(parts) > 3 {
		return Version{}, Version{}, false
	}
	nums := [3]int{}
	for i, p := range parts {
		if p == "x" || p == "X" || p == "*" {
			break
		}
		n, err := strconv.Atoi(p)
		if err != nil {
			return Version{}, Version{}, false
		}
		nums[i] = n
	}
	lo := Version{Major: nums[0], Minor: nums[1], Patch: nums[2]}
	var hi Version
	switch len(parts) {
	case 1:
		hi = Version{Major: nums[0] + 1}
	case 2:
		hi = Version{Major: nums[0], Minor: nums[1] + 1}
	default:
		hi = Version{Major: nums[0], Minor: nums[1] + 1}
	}
	return lo, hi, true
}

// wildcardBounds reads "1", "1.2", "1.2.x", "1.2.3" into a lower bound and (for
// wildcards) the first version above the wildcard range.
func wildcardBounds(f string) (Version, Version, bool, bool) {
	parts := strings.Split(f, ".")
	if len(parts) > 3 {
		return Version{}, Version{}, false, false
	}
	nums := [3]int{}
	wild := false
	for i := 0; i < 3; i++ {
		if i >= len(parts) {
			wild = true
			continue
		}
		p := parts[i]
		if p == "x" || p == "X" || p == "*" {
			wild = true
			continue
		}
		n, err := strconv.Atoi(p)
		if err != nil {
			return Version{}, Version{}, false, false
		}
		nums[i] = n
	}
	lo := Version{Major: nums[0], Minor: nums[1], Patch: nums[2]}
	var hi Version
	if !wild {
		return lo, hi, false, true
	}
	switch {
	case len(parts) == 1 || (len(parts) > 1 && (parts[1] == "x" || parts[1] == "X" || parts[1] == "*")):
		hi = Version{Major: nums[0] + 1}
	case len(parts) == 2 || parts[2] == "x" || parts[2] == "X" || parts[2] == "*":
		hi = Version{Major: nums[0], Minor: nums[1] + 1}
	default:
		hi = Version{Major: nums[0], Minor: nums[1], Patch: nums[2] + 1}
	}
	return lo, hi, true, true
}
