package phpproject

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAllows(t *testing.T) {
	versions := []string{"8.2", "8.3", "8.4", "8.5"}
	for constraint, want := range map[string][]string{
		"^8.3":             {"8.3", "8.4", "8.5"},
		"^7.4|^8.0":        versions,
		"^7.4 || ~8.4.0":   {"8.4"},
		"~8.3":             {"8.3", "8.4", "8.5"},
		">=8.1 <8.4":       {"8.2", "8.3"},
		">= 8.3, < 8.5":    {"8.3", "8.4"},
		">8.3":             {"8.3", "8.4", "8.5"}, // 8.3.1
		"<=8.3":            {"8.2", "8.3"},        // 8.3.0
		"8.4.*":            {"8.4"},
		"8.2 - 8.3":        {"8.2", "8.3"},
		"^8.3.12":          {"8.3", "8.4", "8.5"},
		"*":                versions,
		"^7.4":             nil,
		"^8.2 || ^9.0@dev": versions,
	} {
		r := Requirement{constraints: []string{constraint}}
		got := slices.DeleteFunc(slices.Clone(versions), func(v string) bool { return !r.Allows(v) })
		if !slices.Equal(got, want) {
			t.Errorf("%q allows %v, want %v", constraint, got, want)
		}
	}
	// Every constraint must hold
	r := Requirement{constraints: []string{"^8.2", "<8.4", ">=8.3"}}
	if r.Allows("8.2") || !r.Allows("8.3") || r.Allows("8.4") {
		t.Error("constraints not combined")
	}
}

func TestFindComposer(t *testing.T) {
	for name, tc := range map[string]struct {
		files map[string]string
		file  string
		want  []string
	}{
		"the lock tells what the dependencies ask": {
			map[string]string{
				LockFile: `{"platform":{"php":"^8.2"},"packages":[{"require":{"php":">=8.4"}}],"packages-dev":[{"require":[]},{"require":{"php":"^8.2"}}]}`,
				JSONFile: `{"require":{"php":"^8.2"}}`,
			}, LockFile, []string{"^8.2", ">=8.4"}},
		"the platform wins over the constraints": {
			map[string]string{LockFile: `{"platform":{"php":"^8.2"},"platform-overrides":{"php":"8.3.12"},"packages":[]}`}, LockFile, []string{"8.3"}},
		"composer.json alone": {
			map[string]string{JSONFile: `{"require":{"php":"^8.3"},"config":{"platform":[]}}`}, JSONFile, []string{"^8.3"}},
		"a lock asking nothing leaves it to composer.json": {
			map[string]string{LockFile: `{"platform":[],"packages":[]}`, JSONFile: `{"require":{"php":"^8.4"}}`}, JSONFile, []string{"^8.4"}},
		"a broken file is skipped":                  {map[string]string{JSONFile: `{`}, "", nil},
		"a package leaves it to the project around": {map[string]string{"../composer.json": `{"require":{"php":"^8.5"}}`, JSONFile: `{}`}, JSONFile, []string{"^8.5"}},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "app", "pkg")
			for f, content := range tc.files {
				write(t, filepath.Join(dir, f), content)
			}
			r, ok := FindComposer(dir, root)
			if ok != (tc.want != nil) || r.File != tc.file || !slices.Equal(r.constraints, tc.want) {
				t.Errorf("got %+v, %v", r, ok)
			}
		})
	}
}

// The nearest .php-version wins; the limit itself (the projects root, the
// home directory) is not a project.
func TestFindPin(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "app", "src")
	write(t, filepath.Join(root, PinFile), "8.2\n")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if r, ok := FindPin(dir, root); ok {
		t.Errorf("limit read: %+v", r)
	}
	write(t, filepath.Join(root, "app", PinFile), "php-8.4.1\n")
	if r, ok := FindPin(dir, root); !ok || !r.Allows("8.4") || r.Allows("8.3") {
		t.Errorf("got %+v, %v", r, ok)
	}
}
