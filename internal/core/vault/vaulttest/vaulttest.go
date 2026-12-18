// Package vaulttest turns the encryption on in tests, with the keys in
// memory: the keychain of the user is never reached.
package vaulttest

import (
	"testing"

	"github.com/leobsst/frankenmanager/internal/core/vault"
)

// Keys is a keychain held in memory.
type Keys struct {
	Saved map[string][]byte
	Err   error // what Load answers, as a locked keychain does
}

// Use turns the encryption on for the test, with an empty keychain.
func Use(t *testing.T) *Keys {
	t.Helper()
	k := &Keys{Saved: map[string][]byte{}}
	vault.Use(k)
	t.Cleanup(func() { vault.Use(nil) })
	return k
}

// Restart forgets the keys already read, as another process would.
func (k *Keys) Restart() { vault.Use(k) }

// Load implements vault.Keys.
func (k *Keys) Load(id string) ([]byte, error) {
	if k.Err != nil {
		return nil, k.Err
	}
	if key := k.Saved[id]; key != nil {
		return key, nil
	}
	return nil, vault.ErrNoKey
}

// Save implements vault.Keys.
func (k *Keys) Save(id string, key []byte) (string, error) {
	k.Saved[id] = key
	return "memory", nil
}

// Place implements vault.Keys.
func (k *Keys) Place(id string) string {
	if k.Saved[id] == nil {
		return ""
	}
	return "memory"
}
