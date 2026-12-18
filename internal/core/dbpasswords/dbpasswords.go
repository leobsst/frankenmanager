// Package dbpasswords keeps the root passwords the database servers had:
// one whose password changed in the configuration still has the old one (see
// package password). They are in db.sqlite, encrypted; earlier releases kept
// them in files of the data directory.
package dbpasswords

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/leobsst/frankenmanager/internal/core/store"
	"github.com/leobsst/frankenmanager/internal/core/vault"
)

// legacyFile is the file of MariaDB before there was one per engine.
const legacyFile = ".db_password_history"

// engines are those whose password is synced.
var engines = []string{"mariadb", "mysql"}

// History is the passwords of the servers of a data directory.
type History struct {
	Store *store.Store
	Vault *vault.Vault
}

// Of returns the history kept in s.
func Of(s *store.Store) History { return History{Store: s, Vault: vault.New(s)} }

// Name is what the passwords of engine are encrypted as.
func Name(engine string) string { return "db_password_history:" + engine }

type entry struct {
	id       int64
	password string
}

// entries returns the passwords of engine, oldest first. One that cannot be
// decrypted is left out: it would not open the server.
func (h History) entries(engine string) ([]entry, error) {
	rows, err := h.Store.DBPasswords()
	if err != nil {
		return nil, err
	}
	var list []entry
	for _, r := range rows {
		if r.Engine != engine {
			continue
		}
		if p, err := h.Vault.Open(Name(engine), r.Password); err == nil {
			list = append(list, entry{r.ID, p})
		}
	}
	return list, nil
}

// Passwords returns the passwords engine had, oldest first.
func (h History) Passwords(engine string) ([]string, error) {
	list, err := h.entries(engine)
	var passwords []string
	for _, e := range list {
		passwords = append(passwords, e.password)
	}
	return passwords, err
}

// Add records the password engine now has, as the latest.
func (h History) Add(engine, password string) error {
	list, err := h.entries(engine)
	if err != nil {
		return err
	}
	if n := len(list); n > 0 && list[n-1].password == password {
		return nil
	}
	var repeated []int64
	for _, e := range list {
		if e.password == password {
			repeated = append(repeated, e.id)
		}
	}
	sealed, err := h.Vault.Seal(Name(engine), password)
	if err != nil {
		return err
	}
	return h.Store.AddDBPassword(engine, sealed, repeated...)
}

func file(dir, engine string) string { return filepath.Join(dir, legacyFile+"_"+engine) }

func readFile(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var passwords []string
	for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) != "" {
			passwords = append(passwords, line)
		}
	}
	return passwords, nil
}

// Import records the passwords of the files earlier releases wrote in dir,
// then deletes the files unless keep. It returns how many it recorded.
func (h History) Import(dir string, keep bool) (int, error) {
	imported := 0
	for _, engine := range engines {
		paths := []string{file(dir, engine)}
		if engine == "mariadb" {
			paths = []string{filepath.Join(dir, legacyFile), file(dir, engine)} // oldest first
		}
		for _, path := range paths {
			passwords, err := readFile(path)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return imported, err
			}
			known, err := h.Passwords(engine)
			if err != nil {
				return imported, err
			}
			for _, p := range passwords {
				if slices.Contains(known, p) {
					continue
				}
				if err := h.Add(engine, p); err != nil {
					return imported, err
				}
				known = append(known, p)
				imported++
			}
			if keep {
				continue
			}
			if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return imported, err
			}
		}
	}
	return imported, nil
}

// Export writes the passwords back to the files of earlier releases.
func (h History) Export(dir string) error {
	for _, engine := range engines {
		passwords, err := h.Passwords(engine)
		if err != nil {
			return err
		}
		if len(passwords) == 0 {
			continue
		}
		if err := os.WriteFile(file(dir, engine), []byte(strings.Join(passwords, "\n")+"\n"), 0o600); err != nil {
			return err
		}
	}
	return nil
}
