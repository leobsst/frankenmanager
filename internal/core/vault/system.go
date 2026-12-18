package vault

import (
	"encoding/base64"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/zalando/go-keyring"

	"github.com/leobsst/frankenmanager/internal/i18n"
	"github.com/leobsst/frankenmanager/internal/platform"
)

// KeyringEnv set to "off" keeps the key in a file rather than in the
// keychain.
const KeyringEnv = "FRANKENMANAGER_KEYRING"

// service names the keys in the keychain.
const service = "FrankenManager"

// keyringTimeout bounds how long the keychain is waited for: it may ask the
// user to unlock it, with nobody in front of the screen.
const keyringTimeout = 20 * time.Second

// System keeps the keys in the keychain of the session: Keychain on macOS,
// Credential Manager on Windows, Secret Service on Linux. Where there is none
// (a server, an SSH session), they are in files of the configuration
// directory of the user, readable by them only.
func System() Keys {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = ""
	} else {
		dir = filepath.Join(dir, "frankenmanager", "keys")
	}
	// Root has another keychain than the user it runs for
	return system{dir: dir, keyring: os.Getenv(KeyringEnv) != "off" && !platform.UnderSudo()}
}

type system struct {
	dir     string // of the files, "" when there is none
	keyring bool
}

func (s system) file(id string) string { return filepath.Join(s.dir, id+".key") }

// wait runs fn, giving up after keyringTimeout.
func wait[T any](fn func() (T, error)) (T, error) {
	type result struct {
		v   T
		err error
	}
	done := make(chan result, 1)
	go func() {
		v, err := fn()
		done <- result{v, err}
	}()
	select {
	case r := <-done:
		return r.v, r.err
	case <-time.After(keyringTimeout):
		var zero T
		return zero, i18n.NewError("the keychain does not answer")
	}
}

func (s system) fromFile(id string) ([]byte, error) {
	if s.dir == "" {
		return nil, ErrNoKey
	}
	data, err := os.ReadFile(s.file(id))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNoKey
	}
	if err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(strings.TrimSpace(string(data)))
}

func (s system) fromKeyring(id string) ([]byte, error) {
	if !s.keyring {
		return nil, ErrNoKey
	}
	text, err := wait(func() (string, error) { return keyring.Get(service, id) })
	if errors.Is(err, keyring.ErrNotFound) {
		return nil, ErrNoKey
	}
	if err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(text)
}

// Load implements Keys.
func (s system) Load(id string) ([]byte, error) {
	if key, err := s.fromFile(id); !errors.Is(err, ErrNoKey) {
		return key, err
	}
	return s.fromKeyring(id)
}

// Save implements Keys: the key is read back before it is relied on.
func (s system) Save(id string, key []byte) (string, error) {
	text := base64.StdEncoding.EncodeToString(key)
	if s.keyring {
		_, err := wait(func() (struct{}, error) { return struct{}{}, keyring.Set(service, id, text) })
		if err == nil {
			if saved, err := s.fromKeyring(id); err == nil && string(saved) == string(key) {
				return keychainPlace(), nil
			}
		}
	}
	if s.dir == "" {
		return "", ErrNoKey
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(s.file(id), []byte(text+"\n"), 0o600); err != nil {
		return "", err
	}
	return s.file(id), nil
}

// Place implements Keys.
func (s system) Place(id string) string {
	if _, err := s.fromFile(id); err == nil {
		return s.file(id)
	}
	if _, err := s.fromKeyring(id); err == nil {
		return keychainPlace()
	}
	return ""
}

func keychainPlace() string { return i18n.T("the keychain of your session") }
