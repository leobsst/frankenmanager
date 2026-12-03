package safefile

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// A symbolic link planted at the target (dangling or not) is replaced,
// never written through; reading it is refused.
func TestSymlinkNeverFollowed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links need privileges on Windows")
	}
	dir, outside := t.TempDir(), t.TempDir()
	victim := filepath.Join(outside, "victim")
	if err := os.WriteFile(victim, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, target := range map[string]string{"existing": victim, "dangling": filepath.Join(outside, "created")} {
		path := filepath.Join(dir, name)
		if err := os.Symlink(target, path); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadFile(path); !errors.Is(err, ErrNotRegular) {
			t.Errorf("%s: read through the link: %v", name, err)
		}
		if err := WriteFile(path, []byte("new"), 0o644); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
			t.Errorf("%s: link not replaced by a regular file: %v", name, err)
		}
		if data, err := ReadFile(path); err != nil || string(data) != "new" {
			t.Errorf("%s: read %q, %v", name, data, err)
		}
	}
	if data, _ := os.ReadFile(victim); string(data) != "keep" {
		t.Errorf("file outside overwritten: %q", data)
	}
	if _, err := os.Lstat(filepath.Join(outside, "created")); err == nil {
		t.Error("file created outside through the dangling link")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 2 {
		t.Errorf("temporary file left: %v", entries)
	}
}
