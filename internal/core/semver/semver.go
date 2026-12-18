// Package semver reads the version constraints of package managers, as
// Composer and npm write them: "^8.2", ">=20 <23", "18.x || 20.x", "~8.3.0",
// "8.2 - 8.4". They only differ on "~8.3", read as Composer does (8.x from
// 8.3).
package semver

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	orRe     = regexp.MustCompile(`\s*\|\|?\s*`)
	hyphenRe = regexp.MustCompile(`^\s*v?([0-9.]+)\s+-\s+v?([0-9.]+)\s*$`)
	// spacedOpRe is an operator apart from its version (">= 8.2")
	spacedOpRe = regexp.MustCompile(`([<>=!~^]+)\s+`)
	andRe      = regexp.MustCompile(`[\s,]+`)
	atomRe     = regexp.MustCompile(`^([<>=!~^]*)v?([0-9]+(?:\.[0-9]+)*)?`)
)

// Satisfies reports whether the version v (major, minor, patch) satisfies a
// constraint: "||" is OR, a space or a comma AND.
func Satisfies(v []int, constraint string) bool {
	for _, alternative := range orRe.Split(constraint, -1) {
		if m := hyphenRe.FindStringSubmatch(alternative); m != nil {
			if compare(v, m[1]) >= 0 && (compare(v, m[2]) <= 0 || hasPrefix(v, Numbers(m[2]))) {
				return true
			}
			continue
		}
		alternative = spacedOpRe.ReplaceAllString(alternative, "$1")
		atoms := strings.FieldsFunc(andRe.ReplaceAllString(alternative, " "), func(r rune) bool { return r == ' ' })
		if !slices.ContainsFunc(atoms, func(a string) bool { return !satisfiesAtom(v, a) }) {
			return true
		}
	}
	return false
}

// satisfiesAtom checks a single constraint: ^8.2, >=8.1, ~8.3.0, 8.4.*, *.
func satisfiesAtom(v []int, atom string) bool {
	m := atomRe.FindStringSubmatch(atom)
	op, version := m[1], m[2]
	p := Numbers(version)
	if len(p) == 0 {
		return true // *
	}
	switch op {
	case "^":
		return compare(v, version) >= 0 && v[0] == p[0]
	case "~":
		if len(p) > 2 {
			return compare(v, version) >= 0 && hasPrefix(v, p[:2])
		}
		return compare(v, version) >= 0 && v[0] == p[0]
	case ">=":
		return compare(v, version) >= 0
	case ">":
		return compare(v, version) > 0
	case "<=":
		return compare(v, version) <= 0
	case "<":
		return compare(v, version) < 0
	case "!=", "<>":
		return compare(v, version) != 0
	}
	return hasPrefix(v, p)
}

// Numbers splits a version into at most major, minor and patch.
func Numbers(version string) []int {
	var out []int
	for _, part := range strings.Split(version, ".") {
		n, err := strconv.Atoi(part)
		if err != nil || len(out) == 3 {
			break
		}
		out = append(out, n)
	}
	return out
}

// compare compares v with version, its missing numbers being 0.
func compare(v []int, version string) int {
	p := Numbers(version)
	for len(p) < 3 {
		p = append(p, 0)
	}
	return slices.Compare(v, p)
}

func hasPrefix(v, prefix []int) bool {
	return len(v) >= len(prefix) && slices.Equal(v[:len(prefix)], prefix)
}
