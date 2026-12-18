package vault_test

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leobsst/frankenmanager/internal/core/store"
	"github.com/leobsst/frankenmanager/internal/core/vault"
	"github.com/leobsst/frankenmanager/internal/core/vault/vaulttest"
)

func TestSeal(t *testing.T) {
	keys := vaulttest.Use(t)
	v := vault.New(store.ConfigDB{Path: filepath.Join(t.TempDir(), "db.sqlite")})
	sealed, err := v.Seal("a", "hunter2")
	if err != nil || !vault.Sealed(sealed) || strings.Contains(sealed, "hunter2") {
		t.Fatalf("seal = %q, %v", sealed, err)
	}
	keys.Restart()
	if plain, err := v.Open("a", sealed); err != nil || plain != "hunter2" {
		t.Errorf("open = %q, %v", plain, err)
	}
	// Moved to another setting of db.sqlite
	if plain, err := v.Open("b", sealed); err == nil {
		t.Errorf("opened as another value: %q", plain)
	}
	if again, _ := v.Seal("a", "hunter2"); again == sealed || len(keys.Saved) != 1 {
		t.Errorf("same ciphertext twice, or %d keys", len(keys.Saved))
	}
	if plain, err := v.Open("a", "in clear"); err != nil || plain != "in clear" {
		t.Errorf("value in clear = %q, %v", plain, err)
	}

	// The key of another machine: nothing is readable, and nothing is
	// encrypted with a second key
	clear(keys.Saved)
	keys.Restart()
	var locked *vault.LockedError
	if _, err := v.Open("a", sealed); !errors.As(err, &locked) {
		t.Errorf("open without the key: %v", err)
	}
	if _, err := v.Seal("a", "x"); !errors.As(err, &locked) || len(keys.Saved) != 0 {
		t.Errorf("seal without the key: %v, %d keys", err, len(keys.Saved))
	}
}
