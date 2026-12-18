package node

import (
	"path/filepath"
	"testing"
)

func TestRequirementVersion(t *testing.T) {
	for constraint, want := range map[string]string{
		// The default version (24) when it fits, the newest otherwise
		">=18":                  "24",
		"*":                     "24",
		"^20.19.0 || >=22.12.0": "24",
		"^18.18.0 || ^20.9.0":   "20",
		">=20 <23":              "22",
		">= 18.0.0 < 21":        "20",
		"18 - 22":               "22",
		"22.x":                  "22",
		"~20.11.0":              "20",
		">24.5":                 "24",
		">=25":                  "26",
		// .nvmrc
		"v22.3.0":  "22",
		"18":       "18",
		"lts/*":    "24",
		"lts/Iron": "20",
		"node":     "26",
		// Not supported
		"16":          "",
		"lts/gallium": "",
	} {
		got, ok := Requirement{constraint: constraint}.Version("24")
		if got != want || ok != (want != "") {
			t.Errorf("%q: got %q, %v, want %q", constraint, got, ok, want)
		}
	}
}

func TestFind(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		".nvmrc":                     "18", // the limit itself is not a project
		"pin/.nvmrc":                 "# our version\nv22\n",
		"pin/app/package.json":       `{"engines":{"node":"^20"}}`,
		"mono/package.json":          `{"engines":{"node":"^20"}}`,
		"mono/apps/web/package.json": `{"name":"web"}`,
		"broken/package.json":        `{`,
	})

	for dir, want := range map[string]Requirement{
		"pin/app":       {".nvmrc", "v22"},
		"mono/apps/web": {"package.json", "^20"},
		"broken":        {},
	} {
		if got, ok := Find(filepath.Join(root, dir), root); got != want || ok != (want != Requirement{}) {
			t.Errorf("%s: got %+v, %v, want %+v", dir, got, ok, want)
		}
	}
}
