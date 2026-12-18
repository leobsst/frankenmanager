package env

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/leobsst/frankenmanager/internal/core/access"
	"github.com/leobsst/frankenmanager/internal/core/dbpasswords"
	"github.com/leobsst/frankenmanager/internal/core/store"
	"github.com/leobsst/frankenmanager/internal/core/vault"
	"github.com/leobsst/frankenmanager/internal/core/vault/vaulttest"
)

// plainDir is the data directory of an earlier release.
func plainDir(t *testing.T) (dir string, config map[string]string) {
	t.Helper()
	dir = t.TempDir()
	hash, err := access.HashPassword("dashboard-secret")
	if err != nil {
		t.Fatal(err)
	}
	config = map[string]string{
		"MARIADB_ROOT_PASSWORD": "mariadb-secret", "REDIS_PASSWORD": "redis-secret",
		DashboardPasswordKey: hash, "DB_PORT": "3310",
	}
	db := database(dir)
	if err := db.SetConfig(config); err != nil {
		t.Fatal(err)
	}
	if err := db.SetSetting(store.SettingPushKey, "push-secret"); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		".db_password_history":         "first-secret\nsecond-secret\n",
		".db_password_history_mariadb": "second-secret\nmariadb-secret\n",
		".db_password_history_mysql":   "mysql-secret\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir, config
}

func open(t *testing.T, dir string) (*Env, Migration) {
	t.Helper()
	e, m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return e, m
}

func history(t *testing.T, dir, engine string) (passwords []string) {
	t.Helper()
	if err := database(dir).With(func(s *store.Store) (err error) {
		passwords, err = dbpasswords.Of(s).Passwords(engine)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return passwords
}

func historyFiles(t *testing.T, dir string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, ".db_password_history*"))
	if err != nil {
		t.Fatal(err)
	}
	return files
}

var mariadbHistory = []string{"first-secret", "second-secret", "mariadb-secret"}

// The first command after an update leaves nothing in clear, not even in the
// unused pages of db.sqlite, and loses nothing.
func TestOpenEncrypts(t *testing.T) {
	keys := vaulttest.Use(t)
	dir, config := plainDir(t)
	e, m := open(t, dir)
	if !m.Encrypted || m.EncryptErr != nil {
		t.Fatalf("migration %+v", m)
	}
	if !maps.Equal(e.Vars(), config) {
		t.Errorf("configuration %v", e.Vars())
	}
	data, err := os.ReadFile(filepath.Join(dir, "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"mariadb-secret", "redis-secret", "push-secret", "first-secret", "second-secret", "mysql-secret"} {
		if bytes.Contains(data, []byte(secret)) {
			t.Errorf("%s still in db.sqlite", secret)
		}
	}
	if !bytes.Contains(data, []byte(config[DashboardPasswordKey])) {
		t.Error("the hash of the dashboard password is encrypted: an access check must not need the key")
	}
	if files := historyFiles(t, dir); len(files) != 0 {
		t.Errorf("history files left: %v", files)
	}
	if got := history(t, dir, "mariadb"); !slices.Equal(got, mariadbHistory) {
		t.Errorf("mariadb history %v", got)
	}

	// Another process, then nothing left to do
	keys.Restart()
	if err := e.Set("REDIS_PASSWORD", "changed-secret"); err != nil {
		t.Fatal(err)
	}
	e, m = open(t, dir)
	if m.Encrypted || e.Get("REDIS_PASSWORD") != "changed-secret" {
		t.Errorf("second run: %+v, %q", m, e.Get("REDIS_PASSWORD"))
	}
	if stored, _ := database(dir).Config(); !vault.Sealed(stored["REDIS_PASSWORD"]) {
		t.Error("a new password is stored in clear")
	}
}

// A keychain that does not answer must not pass for passwords not set yet:
// new ones would be generated over those of the servers.
func TestLocked(t *testing.T) {
	keys := vaulttest.Use(t)
	dir, _ := plainDir(t)
	open(t, dir)
	stored, _ := database(dir).Config()

	keys.Err = errors.New("keychain locked")
	keys.Restart()
	e, _ := open(t, dir)
	if e.Get("DB_PORT") != "3310" || e.Locked("DB_PORT") != nil {
		t.Error("the other settings are not readable")
	}
	const key = "MARIADB_ROOT_PASSWORD"
	if _, err := e.Require(key); !errors.Is(err, keys.Err) {
		t.Errorf("require: %v", err)
	}
	if err := e.Set(key, "generated"); !errors.Is(err, keys.Err) || !e.IsSet(key) {
		t.Errorf("set: %v", err)
	}
	if _, err := e.ComposeEnvVars(dir, dir, nil); !errors.Is(err, keys.Err) {
		t.Errorf("compose variables: %v", err) // Redis would start without a password
	}
	if now, _ := database(dir).Config(); !maps.Equal(now, stored) {
		t.Error("the stored passwords changed")
	}

	keys.Err = nil
	keys.Restart()
	if e, _ = open(t, dir); e.Get(key) != "mariadb-secret" {
		t.Errorf("unlocked: %q", e.Get(key))
	}
}

// Decrypt gives an earlier release what it reads, until Encrypt.
func TestDecrypt(t *testing.T) {
	vaulttest.Use(t)
	dir, config := plainDir(t)
	open(t, dir)
	if err := Decrypt(dir); err != nil {
		t.Fatal(err)
	}
	open(t, dir) // does not encrypt again
	if stored, _ := database(dir).Config(); !maps.Equal(stored, config) {
		t.Errorf("configuration %v", stored)
	}
	if push, _, _ := database(dir).Setting(store.SettingPushKey); push != "push-secret" {
		t.Errorf("push key %q", push)
	}
	data, _ := os.ReadFile(filepath.Join(dir, ".db_password_history_mariadb"))
	if string(data) != "first-secret\nsecond-secret\nmariadb-secret\n" {
		t.Errorf("history file %q", data)
	}

	if err := Encrypt(dir); err != nil {
		t.Fatal(err)
	}
	st, err := Encryption(dir)
	if err != nil || st.Off || len(st.Clear) != 0 || st.Err != nil || len(historyFiles(t, dir)) != 0 {
		t.Errorf("encrypted again: %+v, %v", st, err)
	}
	if got := history(t, dir, "mariadb"); !slices.Equal(got, mariadbHistory) {
		t.Errorf("mariadb history %v", got)
	}
}

// With the key lost, the configuration is usable again.
func TestForgetLocked(t *testing.T) {
	keys := vaulttest.Use(t)
	dir, _ := plainDir(t)
	open(t, dir)
	clear(keys.Saved)
	keys.Restart()
	if err := ForgetLocked(dir); err != nil {
		t.Fatal(err)
	}
	e, _ := open(t, dir)
	if e.Locked() != nil || e.IsSet("MARIADB_ROOT_PASSWORD") || e.Get("DB_PORT") != "3310" {
		t.Errorf("configuration %v, locked: %v", e.Vars(), e.Locked())
	}
	if err := e.Set("MARIADB_ROOT_PASSWORD", "new"); err != nil || len(keys.Saved) != 1 {
		t.Errorf("set: %v, %d keys", err, len(keys.Saved))
	}
}
