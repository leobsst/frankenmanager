package store

import (
	"database/sql"
	"time"
)

// The secrets are encrypted and decrypted by package vault: the store keeps
// them as it is given them.

// AddSetting stores a setting unless it exists, and returns the one kept.
func (s *Store) AddSetting(key, value string) (string, error) {
	if _, err := s.db.Exec("INSERT OR IGNORE INTO settings (key, value) VALUES (?, ?)", key, value); err != nil {
		return "", err
	}
	kept, _, err := s.Setting(key)
	return kept, err
}

// AddSetting stores a setting unless it exists, and returns the one kept.
func (c ConfigDB) AddSetting(key, value string) (kept string, err error) {
	return kept, c.With(func(s *Store) error { kept, err = s.AddSetting(key, value); return err })
}

// DBPassword is a root password a database server was given.
type DBPassword struct {
	ID       int64
	Engine   string
	Password string
}

// maxDBPasswords is how many passwords are kept for each server.
const maxDBPasswords = 10

// DBPasswords returns the passwords of every server, oldest first.
func (s *Store) DBPasswords() ([]DBPassword, error) {
	return queryList(s.db, "SELECT id, engine, password FROM db_password_history ORDER BY id", func(r *sql.Rows) (DBPassword, error) {
		var p DBPassword
		return p, r.Scan(&p.ID, &p.Engine, &p.Password)
	})
}

// AddDBPassword records the latest password of a server, replacing the
// earlier ones it repeats (by id) and forgetting the oldest.
func (s *Store) AddDBPassword(engine, password string, repeated ...int64) error {
	return s.inTx(func(tx *sql.Tx) error {
		for _, id := range repeated {
			if _, err := tx.Exec("DELETE FROM db_password_history WHERE id = ?", id); err != nil {
				return err
			}
		}
		if _, err := tx.Exec("INSERT INTO db_password_history (engine, password, added) VALUES (?, ?, ?)",
			engine, password, time.Now().Unix()); err != nil {
			return err
		}
		_, err := tx.Exec("DELETE FROM db_password_history WHERE engine = ? AND id NOT IN "+
			"(SELECT id FROM db_password_history WHERE engine = ? ORDER BY id DESC LIMIT ?)", engine, engine, maxDBPasswords)
		return err
	})
}

// Replacement is a value written another way: encrypted, or decrypted.
type Replacement struct{ Old, New string }

// SecretChanges are values to rewrite, by key or id.
type SecretChanges struct {
	Config      map[string]Replacement
	Settings    map[string]Replacement
	DBPasswords map[int64]Replacement
}

// Len returns the number of values.
func (c SecretChanges) Len() int { return len(c.Config) + len(c.Settings) + len(c.DBPasswords) }

// RewriteSecrets applies changes and stores the setting key=value with them,
// in one transaction. A value changed in the meantime is left alone.
func (s *Store) RewriteSecrets(c SecretChanges, key, value string) error {
	return s.inTx(func(tx *sql.Tx) error {
		for k, r := range c.Config {
			if _, err := tx.Exec("UPDATE configuration SET value = ? WHERE key = ? AND value = ?", r.New, k, r.Old); err != nil {
				return err
			}
		}
		for k, r := range c.Settings {
			if _, err := tx.Exec("UPDATE settings SET value = ? WHERE key = ? AND value = ?", r.New, k, r.Old); err != nil {
				return err
			}
		}
		for id, r := range c.DBPasswords {
			if _, err := tx.Exec("UPDATE db_password_history SET password = ? WHERE id = ? AND password = ?", r.New, id, r.Old); err != nil {
				return err
			}
		}
		_, err := tx.Exec("INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value", key, value)
		return err
	})
}

// ForgetSecrets removes values, and settings with them.
func (s *Store) ForgetSecrets(c SecretChanges, settings ...string) error {
	return s.inTx(func(tx *sql.Tx) error {
		for k := range c.Config {
			if _, err := tx.Exec("DELETE FROM configuration WHERE key = ?", k); err != nil {
				return err
			}
		}
		for k := range c.Settings {
			settings = append(settings, k)
		}
		for id := range c.DBPasswords {
			if _, err := tx.Exec("DELETE FROM db_password_history WHERE id = ?", id); err != nil {
				return err
			}
		}
		for _, k := range settings {
			if _, err := tx.Exec("DELETE FROM settings WHERE key = ?", k); err != nil {
				return err
			}
		}
		return nil
	})
}

// Compact rewrites the file without its unused pages, which may hold what
// was deleted or replaced.
func (s *Store) Compact() error {
	_, err := s.db.Exec("VACUUM")
	return err
}
