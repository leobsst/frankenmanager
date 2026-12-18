package node

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/leobsst/frankenmanager/internal/core/semver"
)

// Requirement is what a project asks of Node.js.
type Requirement struct {
	// File is the name of the file it comes from
	File string
	// constraint is an npm range, or an alias of nvm (lts/*, node)
	constraint string
}

// pinFiles set the version of a project, by priority.
var pinFiles = []string{".nvmrc", ".node-version"}

const packageFile = "package.json"

// FindPin returns the version set by the nearest .nvmrc or .node-version, in
// dir then its parents below limit.
func FindPin(dir, limit string) (Requirement, bool) {
	return find(dir, limit, func(d string) (Requirement, bool) {
		for _, name := range pinFiles {
			data, err := os.ReadFile(filepath.Join(d, name))
			if err != nil {
				continue
			}
			for line := range strings.Lines(string(data)) {
				line, _, _ = strings.Cut(line, "#")
				if line = strings.TrimSpace(line); line != "" {
					return Requirement{File: name, constraint: line}, true
				}
			}
		}
		return Requirement{}, false
	})
}

// FindPackage returns what the nearest package.json that tells asks, in dir
// then its parents below limit: the version of volta, otherwise engines.node.
func FindPackage(dir, limit string) (Requirement, bool) {
	return find(dir, limit, func(d string) (Requirement, bool) {
		p, _ := readPackage(d)
		for _, c := range []string{p.Volta.Node, p.Engines.Node} {
			if c != "" {
				return Requirement{File: packageFile, constraint: c}, true
			}
		}
		return Requirement{}, false
	})
}

// Find returns what the project of dir asks: its FindPin, otherwise its
// FindPackage.
func Find(dir, limit string) (Requirement, bool) {
	if r, ok := FindPin(dir, limit); ok {
		return r, true
	}
	return FindPackage(dir, limit)
}

// find returns the first requirement read finds, from dir up to limit, left
// out unless it is dir.
func find(dir, limit string, read func(dir string) (Requirement, bool)) (Requirement, bool) {
	for d := dir; ; {
		if r, ok := read(d); ok {
			return r, true
		}
		parent := filepath.Dir(d)
		if d == limit || parent == d || parent == limit {
			return Requirement{}, false
		}
		d = parent
	}
}

// Version returns the supported version r asks: def when it fits, the newest
// one that does otherwise. ok is false when none does.
func (r Requirement) Version(def string) (version string, ok bool) {
	c := strings.ToLower(r.constraint)
	switch c {
	case "lts", "lts/*":
		return def, true
	case "node", "stable", "latest", "current":
		return Supported[len(Supported)-1], true
	}
	if name, isLTS := strings.CutPrefix(c, "lts/"); isLTS {
		v, ok := codenames[name]
		return v, ok
	}
	if allows(c, def) {
		return def, true
	}
	for _, v := range slices.Backward(Supported) {
		if allows(c, v) {
			return v, true
		}
	}
	return "", false
}

// allows reports whether a release of the major version satisfies c: the
// images follow the releases, their exact version is not known here. Only the
// numbers of c and their neighbours can make a difference.
func allows(c, major string) bool {
	m, err := strconv.Atoi(major)
	if err != nil {
		return false
	}
	numbers := []int{0, 999}
	for _, field := range strings.FieldsFunc(c, func(r rune) bool { return r < '0' || r > '9' }) {
		if n, err := strconv.Atoi(field); err == nil {
			numbers = append(numbers, max(n-1, 0), n, n+1)
		}
	}
	slices.Sort(numbers)
	numbers = slices.Compact(numbers)
	for _, minor := range numbers {
		for _, patch := range numbers {
			if semver.Satisfies([]int{m, minor, patch}, c) {
				return true
			}
		}
	}
	return false
}

// packageJSON is what is read of a package.json.
type packageJSON struct {
	Scripts map[string]string `json:"scripts"`
	Engines struct {
		Node string `json:"node"`
	} `json:"engines"`
	Volta struct {
		Node string `json:"node"`
	} `json:"volta"`
}

// readPackage reads the package.json of dir, false when there is none or it
// cannot be read.
func readPackage(dir string) (packageJSON, bool) {
	var p packageJSON
	data, err := os.ReadFile(filepath.Join(dir, packageFile))
	if err != nil || json.Unmarshal(data, &p) != nil {
		return packageJSON{}, false
	}
	return p, true
}
