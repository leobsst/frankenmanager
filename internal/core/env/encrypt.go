package env

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/leobsst/frankenmanager/internal/core/dbpasswords"
	"github.com/leobsst/frankenmanager/internal/core/store"
	"github.com/leobsst/frankenmanager/internal/core/vault"
	"github.com/leobsst/frankenmanager/internal/i18n"
	"github.com/leobsst/frankenmanager/internal/platform"
)

// PushKeyName is what the key of the push notifications is encrypted as.
const PushKeyName = "settings:" + store.SettingPushKey

// SecretName is what a secret of a project is encrypted as.
func SecretName(project, name string) string { return secretPrefix + project + "/" + name }

const secretPrefix = "secret:"

// configName is what the value of a setting is encrypted as.
func configName(key string) string { return "configuration:" + key }

// Encrypted reports whether the value of the setting is stored encrypted.
// The password of the dashboard is stored hashed.
func (d Definition) Encrypted() bool { return d.Secret && d.Key != DashboardPasswordKey }

func database(dataDir string) store.ConfigDB {
	return store.ConfigDB{Path: filepath.Join(dataDir, "db.sqlite")}
}

// eachSecret calls fn with every secret of s, in clear or encrypted: label
// is for the user, name what it is encrypted as. It returns the values fn
// changed.
func eachSecret(s *store.Store, fn func(label, name, value string) (string, error)) (store.SecretChanges, error) {
	c := store.SecretChanges{
		Config: map[string]store.Replacement{}, Settings: map[string]store.Replacement{}, DBPasswords: map[int64]store.Replacement{},
		Secrets: map[[2]string]store.Replacement{},
	}
	config, err := s.Config()
	if err != nil {
		return c, err
	}
	for key, value := range config {
		d, _ := Lookup(key) // the zero Definition is no secret
		if secret := vault.Sealed(value) || d.Encrypted(); value == "" || !secret {
			continue
		}
		now, err := fn(key, configName(key), value)
		if err != nil {
			return c, err
		}
		if now != value {
			c.Config[key] = store.Replacement{Old: value, New: now}
		}
	}
	push, _, err := s.Setting(store.SettingPushKey)
	if err != nil {
		return c, err
	}
	if push != "" {
		now, err := fn(store.SettingPushKey, PushKeyName, push)
		if err != nil {
			return c, err
		}
		if now != push {
			c.Settings[store.SettingPushKey] = store.Replacement{Old: push, New: now}
		}
	}
	passwords, err := s.DBPasswords()
	if err != nil {
		return c, err
	}
	for _, p := range passwords {
		now, err := fn("db_password_history ("+p.Engine+")", dbpasswords.Name(p.Engine), p.Password)
		if err != nil {
			return c, err
		}
		if now != p.Password {
			c.DBPasswords[p.ID] = store.Replacement{Old: p.Password, New: now}
		}
	}
	projects, err := s.Secrets()
	if err != nil {
		return c, err
	}
	for _, p := range projects {
		now, err := fn(p.Project+"/"+p.Name, SecretName(p.Project, p.Name), p.Value)
		if err != nil {
			return c, err
		}
		if now != p.Value {
			c.Secrets[[2]string{p.Project, p.Name}] = store.Replacement{Old: p.Value, New: now}
		}
	}
	return c, nil
}

// protect encrypts the secrets of dataDir that are still in clear, and moves
// the files of the former database passwords to db.sqlite. It reports whether
// it encrypted any.
func protect(dataDir string) (encrypted bool, err error) {
	if platform.UnderSudo() {
		// The files would belong to root, and the key be in its keychain
		return false, nil
	}
	return encrypted, database(dataDir).With(func(s *store.Store) error {
		v := vault.New(s)
		on, err := v.Active()
		if err != nil {
			return err
		}
		state, _, err := s.Setting(vault.SettingState)
		if err != nil {
			return err
		}
		// An earlier release reads the files while the encryption is off
		imported, err := dbpasswords.Of(s).Import(dataDir, state == vault.StateOff)
		if err != nil || !on {
			return err
		}
		changes, err := eachSecret(s, func(_, name, value string) (string, error) {
			if vault.Sealed(value) {
				return value, nil
			}
			sealed, err := v.Seal(name, value)
			if err != nil {
				return "", err
			}
			// Read back before the value in clear is gone
			_, err = v.Open(name, sealed)
			return sealed, err
		})
		if err != nil {
			return err
		}
		encrypted = imported > 0 || changes.Len() > 0
		if changes.Len() > 0 {
			if err := s.RewriteSecrets(changes, vault.SettingState, vault.StatePurge); err != nil {
				return err
			}
			state = vault.StatePurge
		}
		// Another process may hold the file: done at the next command then
		if state == vault.StatePurge && s.Compact() == nil {
			return s.SetSetting(vault.SettingState, "")
		}
		return nil
	})
}

// Encrypt turns the encryption back on and encrypts the secrets.
func Encrypt(dataDir string) error {
	if platform.UnderSudo() {
		return i18n.NewError("Run this command as your user, without sudo.")
	}
	db := database(dataDir)
	state, _, err := db.Setting(vault.SettingState)
	if err != nil {
		return err
	}
	if state == vault.StateOff {
		if err := db.SetSetting(vault.SettingState, ""); err != nil {
			return err
		}
	}
	_, err = protect(dataDir)
	return err
}

// Decrypt puts the secrets back in clear, as earlier releases read them, and
// keeps them so. Those of the projects, which these do not know, stay
// encrypted.
func Decrypt(dataDir string) error {
	return database(dataDir).With(func(s *store.Store) error {
		v := vault.New(s)
		changes, err := eachSecret(s, func(_, name, value string) (string, error) {
			if strings.HasPrefix(name, secretPrefix) {
				return value, nil
			}
			return v.Open(name, value)
		})
		if err != nil {
			return err
		}
		if err := s.RewriteSecrets(changes, vault.SettingState, vault.StateOff); err != nil {
			return err
		}
		return dbpasswords.Of(s).Export(dataDir)
	})
}

// EncryptionStatus is the state of the encryption of a data directory.
type EncryptionStatus struct {
	Off       bool     // turned off by the user
	Place     string   // where the key is, "" when there is none
	Encrypted int      // how many secrets are encrypted
	Clear     []string // the secrets in clear
	Locked    []string // the secrets that cannot be decrypted
	Err       error    // why, or why nothing more can be encrypted
	Leftovers []string // the .env files kept by the migration, in clear
}

// Encryption returns the state of the encryption of dataDir.
func Encryption(dataDir string) (EncryptionStatus, error) {
	var st EncryptionStatus
	err := database(dataDir).With(func(s *store.Store) error {
		v := vault.New(s)
		state, _, err := s.Setting(vault.SettingState)
		if err != nil {
			return err
		}
		st.Off = state == vault.StateOff
		if st.Place, err = v.Place(); err != nil {
			return err
		}
		id, err := v.KeyID()
		if err != nil {
			return err
		}
		if id != "" {
			if _, err := v.Key(); err != nil {
				st.Err = &vault.LockedError{Err: err} // even with nothing encrypted: nothing can be
			}
		}
		_, err = eachSecret(s, func(label, name, value string) (string, error) {
			if !vault.Sealed(value) {
				st.Clear = append(st.Clear, label)
				return value, nil
			}
			st.Encrypted++
			if _, err := v.Open(name, value); err != nil {
				st.Err = err
				st.Locked = append(st.Locked, label)
			}
			return value, nil
		})
		return err
	})
	slices.Sort(st.Clear)
	slices.Sort(st.Locked)
	st.Leftovers = leftovers(dataDir)
	return st, err
}

// leftovers returns the .env files kept as a backup by the migration.
func leftovers(dataDir string) []string {
	files, _ := filepath.Glob(filepath.Join(dataDir, MigratedFileName+"*"))
	return files
}

// ForgetLocked removes the secrets that cannot be decrypted, and the key
// when it is lost: the next ones are encrypted with a new key.
func ForgetLocked(dataDir string) error {
	return database(dataDir).With(func(s *store.Store) error {
		v := vault.New(s)
		lost, err := eachSecret(s, func(_, name, value string) (string, error) {
			if _, err := v.Open(name, value); err != nil {
				return "", nil // a change: removed below
			}
			return value, nil
		})
		if err != nil {
			return err
		}
		if _, err := v.Key(); err != nil {
			return s.ForgetSecrets(lost, vault.SettingKeyID)
		}
		return s.ForgetSecrets(lost)
	})
}
