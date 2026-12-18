// Package vault encrypts the secrets db.sqlite holds: the passwords of the
// configuration, those the databases had before, the key of the push
// notifications. The key is kept out of the data directory (see System): a
// copy of db.sqlite, in a backup or sent by mistake, tells nothing.
//
// It does not protect from a program run by the user, who can read the key.
package vault

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/leobsst/frankenmanager/internal/i18n"
	"github.com/leobsst/frankenmanager/internal/platform"
)

// prefix starts the encrypted values: AES-256-GCM, then the base64 of the
// nonce followed by the ciphertext.
const prefix = "enc:v1:"

// keySize is the size of the key, for AES-256.
const keySize = 32

// The settings of the encryption, in db.sqlite.
const (
	// SettingKeyID is the key the values are encrypted with (see keyID)
	SettingKeyID = "encryption_key_id"
	// SettingState is how far the encryption is
	SettingState = "encryption_state"
)

// The values of SettingState, "" when there is nothing left to do.
const (
	// StatePurge: the values that were in clear may still be in the unused
	// pages of the file
	StatePurge = "purge"
	// StateOff: the values stay in clear, as the user asked
	StateOff = "off"
)

// Keys keeps the keys, by id.
type Keys interface {
	// Load returns a key, ErrNoKey when it is not there
	Load(id string) ([]byte, error)
	// Save keeps a key and returns where, for the user
	Save(id string, key []byte) (place string, err error)
	// Place returns where a key is, "" when it is not there
	Place(id string) string
}

// ErrNoKey is returned when the key is nowhere.
var ErrNoKey = i18n.NewError("the encryption key is not on this machine")

// LockedError is raised when a secret cannot be read: its key is missing, or
// the keychain refuses it.
type LockedError struct{ Err error }

func (e *LockedError) Error() string {
	return i18n.Tf("The passwords of the configuration cannot be decrypted: %v. Unlock the keychain of your session, "+
		"or see 'frankenmanager encryption --help'.", e.Err)
}
func (e *LockedError) Unwrap() error { return e.Err }

// Settings are the settings of db.sqlite.
type Settings interface {
	Setting(key string) (string, bool, error)
	// AddSetting stores a setting unless it exists, and returns the one kept
	AddSetting(key, value string) (string, error)
}

var (
	mu    sync.Mutex
	keys  Keys                  // nil: nothing is encrypted
	cache = map[string][]byte{} // the keys read, by id: asked once to the keychain
	// failed are the keys that could not be read: a locked keychain may ask
	// the user each time, and take long to give up
	failed = map[string]failure{}
)

// retryAfter is how long a key that could not be read is not asked again.
const retryAfter = 30 * time.Second

type failure struct {
	err error
	at  time.Time
}

// Use sets where the keys are kept, and turns the encryption on. The program
// calls it; without it (tests), the values are written in clear and the
// encrypted ones cannot be read.
func Use(k Keys) {
	mu.Lock()
	defer mu.Unlock()
	keys = k
	clear(cache)
	clear(failed)
}

// Vault encrypts the values of a db.sqlite. A nil one writes in clear.
type Vault struct{ settings Settings }

// New returns the vault of a db.sqlite.
func New(s Settings) *Vault { return &Vault{s} }

// Sealed reports whether a value is encrypted.
func Sealed(value string) bool { return strings.HasPrefix(value, prefix) }

// keyID names a key without telling anything about it.
func keyID(key []byte) string {
	sum := sha256.Sum256(append([]byte("frankenmanager key id\x00"), key...))
	return hex.EncodeToString(sum[:8])
}

// Active reports whether the values are to be encrypted.
func (v *Vault) Active() (bool, error) {
	mu.Lock()
	on := keys != nil
	mu.Unlock()
	if v == nil || !on {
		return false, nil
	}
	state, _, err := v.settings.Setting(SettingState)
	return state != StateOff, err
}

// KeyID returns the id of the key of the values, "" when there is none yet.
func (v *Vault) KeyID() (string, error) {
	id, _, err := v.settings.Setting(SettingKeyID)
	return id, err
}

// load returns the key id.
func load(id string) ([]byte, error) {
	mu.Lock()
	defer mu.Unlock()
	if key := cache[id]; key != nil {
		return key, nil
	}
	if keys == nil {
		return nil, ErrNoKey
	}
	if f, ok := failed[id]; ok && time.Since(f.at) < retryAfter {
		return nil, f.err
	}
	key, err := keys.Load(id)
	if err != nil {
		failed[id] = failure{err, time.Now()}
		return nil, err
	}
	if keyID(key) != id {
		return nil, i18n.NewError("the encryption key is not the one the passwords were encrypted with")
	}
	cache[id] = key
	return key, nil
}

// Key returns the key of the values, ErrNoKey when there is none yet.
func (v *Vault) Key() ([]byte, error) {
	id, err := v.KeyID()
	if err != nil {
		return nil, err
	}
	if id == "" {
		return nil, ErrNoKey
	}
	return load(id)
}

// Place returns where the key is, "" when it is not there.
func (v *Vault) Place() (string, error) {
	id, err := v.KeyID()
	mu.Lock()
	defer mu.Unlock()
	if err != nil || id == "" || keys == nil {
		return "", err
	}
	return keys.Place(id), nil
}

// create makes the key of the values. Two processes may do it at once: the
// first to record its id wins, and the other uses that key. It is saved
// before its id is recorded, never the other way round.
func (v *Vault) create() ([]byte, error) {
	key := make([]byte, keySize)
	_, _ = rand.Read(key) // never fails
	id := keyID(key)
	mu.Lock()
	_, err := keys.Save(id, key)
	mu.Unlock()
	if err != nil {
		return nil, err
	}
	kept, err := v.settings.AddSetting(SettingKeyID, id)
	if err != nil {
		return nil, err
	}
	return load(kept)
}

// Import keeps a key exported from another machine, once checked that it is
// the one of the values.
func (v *Vault) Import(key []byte) (place string, err error) {
	id, err := v.KeyID()
	if err != nil {
		return "", err
	}
	if id == "" {
		return "", i18n.NewError("Nothing is encrypted: there is no key to import.")
	}
	if len(key) != keySize || keyID(key) != id {
		return "", i18n.NewError("This is not the key the passwords were encrypted with.")
	}
	mu.Lock()
	defer mu.Unlock()
	if keys == nil {
		return "", ErrNoKey
	}
	delete(failed, id)
	return keys.Save(id, key)
}

func gcm(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Seal encrypts a value. name is what it is the value of: it can only be
// decrypted as such. It returns the value as it is while the encryption is
// off, and when it is empty.
func (v *Vault) Seal(name, value string) (string, error) {
	on, err := v.Active()
	if err != nil || !on || value == "" {
		return value, err
	}
	id, err := v.KeyID()
	if err != nil {
		return "", err
	}
	var key []byte
	switch {
	case id != "":
		key, err = load(id)
	case platform.UnderSudo():
		// The key would be in the keychain of root: the next command of the
		// user encrypts the value
		return value, nil
	default:
		key, err = v.create()
	}
	if err != nil {
		return "", &LockedError{err}
	}
	aead, err := gcm(key)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	_, _ = rand.Read(nonce) // never fails
	return prefix + base64.StdEncoding.EncodeToString(aead.Seal(nonce, nonce, []byte(value), []byte(name))), nil
}

// Open decrypts a value sealed as name, a *LockedError when it cannot. One in
// clear is returned as it is.
func (v *Vault) Open(name, value string) (string, error) {
	encoded, ok := strings.CutPrefix(value, prefix)
	if !ok {
		return value, nil
	}
	if v == nil {
		return "", &LockedError{ErrNoKey}
	}
	key, err := v.Key()
	if err != nil {
		return "", &LockedError{err}
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", &LockedError{err}
	}
	aead, err := gcm(key)
	if err != nil {
		return "", err
	}
	if len(data) < aead.NonceSize() {
		return "", &LockedError{errors.New("truncated value")}
	}
	plain, err := aead.Open(nil, data[:aead.NonceSize()], data[aead.NonceSize():], []byte(name))
	if err != nil {
		return "", &LockedError{err}
	}
	return string(plain), nil
}
