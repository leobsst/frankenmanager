// Package phpproject finds the PHP versions a project accepts, from its own
// files: .php-version, composer.lock or composer.json.
package phpproject

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/leobsst/frankenmanager/internal/core/semver"
)

// The files read, by priority.
const (
	PinFile  = ".php-version"
	LockFile = "composer.lock"
	JSONFile = "composer.json"
)

// Requirement is what a project asks of PHP.
type Requirement struct {
	// File is the name of the file it comes from
	File string
	// constraints are Composer constraints, all to satisfy
	constraints []string
}

// pinRe finds the major.minor version of a .php-version file (8.3, 8.3.12,
// php-8.3...).
var pinRe = regexp.MustCompile(`[0-9]+\.[0-9]+`)

// FindPin returns the version set by the nearest .php-version, from dir up
// to the directory limit (see parents).
func FindPin(dir, limit string) (Requirement, bool) {
	for _, d := range parents(dir, limit) {
		data, err := os.ReadFile(filepath.Join(d, PinFile))
		if err != nil {
			continue
		}
		if v := pinRe.FindString(string(data)); v != "" {
			return Requirement{File: PinFile, constraints: []string{v}}, true
		}
	}
	return Requirement{}, false
}

// FindComposer returns what the nearest Composer project asks, from dir up
// to limit: its composer.lock, which also tells what its dependencies ask,
// composer.json otherwise. A project asking nothing is skipped: a package
// of a monorepo may leave it to the root.
func FindComposer(dir, limit string) (Requirement, bool) {
	for _, d := range parents(dir, limit) {
		for _, name := range []string{LockFile, JSONFile} {
			data, err := os.ReadFile(filepath.Join(d, name))
			if err != nil {
				continue
			}
			if c := composerConstraints(data); len(c) > 0 {
				return Requirement{File: name, constraints: c}, true
			}
		}
	}
	return Requirement{}, false
}

// parents lists dir, then its parents below limit: limit itself only when it
// is dir. A dir outside limit stops at the root of the file system.
func parents(dir, limit string) []string {
	dirs := []string{dir}
	for d := dir; d != limit; {
		parent := filepath.Dir(d)
		if parent == d || parent == limit {
			break
		}
		dirs = append(dirs, parent)
		d = parent
	}
	return dirs
}

// requires is the php entry of a JSON object of requirements. Composer
// writes an empty object as [] and may disable a package with false: both
// ask nothing.
type requires string

func (r *requires) UnmarshalJSON(data []byte) error {
	var reqs map[string]any
	if json.Unmarshal(data, &reqs) == nil {
		php, _ := reqs["php"].(string)
		*r = requires(php)
	}
	return nil
}

type composerPackage struct {
	Require requires `json:"require"`
}

// composerConstraints returns the PHP constraints of a composer.lock or
// composer.json: the version its platform is set to, which is the one
// Composer resolved for, otherwise those of the project and its packages.
func composerConstraints(data []byte) []string {
	var c struct {
		// composer.lock
		Overrides   requires          `json:"platform-overrides"`
		Platform    requires          `json:"platform"`
		Packages    []composerPackage `json:"packages"`
		PackagesDev []composerPackage `json:"packages-dev"`
		// composer.json
		Require requires `json:"require"`
		Config  struct {
			Platform requires `json:"platform"`
		} `json:"config"`
	}
	if json.Unmarshal(data, &c) != nil {
		return nil
	}
	for _, p := range []requires{c.Overrides, c.Config.Platform} {
		if v := pinRe.FindString(string(p)); v != "" {
			return []string{v}
		}
	}
	all := []string{string(c.Platform), string(c.Require)}
	for _, p := range slices.Concat(c.Packages, c.PackagesDev) {
		all = append(all, string(p.Require))
	}
	var out []string
	for _, constraint := range all {
		if constraint != "" && !slices.Contains(out, constraint) {
			out = append(out, constraint)
		}
	}
	return out
}

// maxPatch bounds the patch versions tried by Allows.
const maxPatch = 99

// Allows reports whether a patch release of version ("8.3") satisfies every
// constraint: the images follow the patch releases, their exact version is
// not known here.
func (r Requirement) Allows(version string) bool {
	v := semver.Numbers(version)
	if len(v) != 2 {
		return false
	}
	for patch := range maxPatch + 1 {
		full := []int{v[0], v[1], patch}
		if !slices.ContainsFunc(r.constraints, func(c string) bool { return !semver.Satisfies(full, c) }) {
			return true
		}
	}
	return false
}
