// Package env holds the user configuration. It used to live in the .env
// file of the data directory; it is now stored in db.sqlite (table
// configuration) and the .env file is migrated once (see Migrate). The keys
// keep their .env names.
package env

import (
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/leobsst/frankenmanager/internal/core/phpversions"
	"github.com/leobsst/frankenmanager/internal/core/s3"
	"github.com/leobsst/frankenmanager/internal/core/soketi"
	"github.com/leobsst/frankenmanager/internal/core/vault"
	"github.com/leobsst/frankenmanager/internal/i18n"
	"github.com/leobsst/frankenmanager/internal/randstr"
)

// validDBEngines are the database engines DB_ENGINES may list.
var validDBEngines = []string{"mariadb", "mysql", "postgresql"}

// Backend stores the values set by the user.
type Backend interface {
	Config() (map[string]string, error)
	SetConfig(values map[string]string) error
	DeleteConfig(keys ...string) error
}

// Env is the configuration: the values set by the user, over the defaults
// of the registry.
type Env struct {
	backend Backend
	vars    map[string]string // set by the user
	vault   *vault.Vault      // encrypts the secrets in backend, nil for none
	locked  map[string]error  // the secrets that cannot be decrypted, and why
}

// New returns the configuration stored in backend; call Load to read it.
func New(backend Backend) *Env {
	return &Env{backend: backend, vars: map[string]string{}}
}

// FromMap returns a configuration held in memory only (tests, previews).
func FromMap(vars map[string]string) *Env {
	m := MemoryBackend{}
	maps.Copy(m, vars)
	return &Env{backend: m, vars: maps.Clone(m)}
}

// MemoryBackend is a Backend held in memory.
type MemoryBackend map[string]string

// Config returns a copy of the values.
func (m MemoryBackend) Config() (map[string]string, error) { return maps.Clone(m), nil }

// SetConfig stores values.
func (m MemoryBackend) SetConfig(values map[string]string) error {
	maps.Copy(m, values)
	return nil
}

// DeleteConfig removes values.
func (m MemoryBackend) DeleteConfig(keys ...string) error {
	for _, k := range keys {
		delete(m, k)
	}
	return nil
}

// Load reads the stored values, replacing those in memory. A value the
// registry rejects (edited by hand in db.sqlite) is dropped silently: its
// key falls back to the default. A mere case difference ("True") is
// normalized.
func (e *Env) Load() error {
	stored, err := e.backend.Config()
	if err != nil {
		return err
	}
	vars, locked := make(map[string]string, len(stored)), map[string]error{}
	for key, value := range stored {
		if value, err = e.vault.Open(configName(key), value); err != nil {
			// What does not need it goes on (see Locked)
			locked[key] = err
			continue
		}
		if d, ok := Lookup(key); ok {
			value = d.canonical(value)
			if d.Check(value) != nil {
				continue
			}
		}
		vars[key] = value
	}
	e.vars, e.locked = vars, locked
	return nil
}

// Locked returns why some secrets cannot be decrypted: those of keys, any
// without keys. Get returns "" for them, which must not be taken for a
// password not set yet.
func (e *Env) Locked(keys ...string) error {
	for key, err := range e.locked {
		if len(keys) == 0 || slices.Contains(keys, key) {
			return err
		}
	}
	return nil
}

// Parse reads .env content like EnvironmentManager.load: each line is
// trimmed; empty lines, "#" lines and lines without "=" are skipped; the
// line is split on the first "="; the key is trimmed, the value is trimmed
// then stripped of surrounding " and ' characters. A later key wins.
func Parse(content string) map[string]string {
	vars := map[string]string{}
	for _, line := range splitLines(content) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		vars[strings.TrimSpace(key)] = strings.Trim(strings.TrimSpace(value), `"'`)
	}
	return vars
}

// splitLines splits s on the line endings a .env file can contain (\n,
// \r\n, \r): no trailing empty line, and no line at all for empty content.
func splitLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

// Get returns a value: the one set by the user, the default of the key
// otherwise, "" for an unknown key.
func (e *Env) Get(key string) string {
	if v, ok := e.vars[key]; ok {
		return v
	}
	return defaultOf(key)
}

// IsSet reports whether the user set key (as opposed to its default).
func (e *Env) IsSet(key string) bool {
	_, ok := e.vars[key]
	return ok || e.locked[key] != nil
}

// Vars returns a copy of the values set by the user.
func (e *Env) Vars() map[string]string { return maps.Clone(e.vars) }

// Require returns a value, or an error when it is missing or empty.
func (e *Env) Require(key string) (string, error) {
	if err := e.Locked(key); err != nil {
		return "", err
	}
	if v := e.Get(key); v != "" {
		return v, nil
	}
	return "", i18n.Errorf("Required configuration '%s' is not set (frankenmanager configuration set %s <value>)", key, key)
}

// Set stores a value, encrypted when it is a secret. A secret that cannot be
// decrypted is not replaced: its server still has it.
func (e *Env) Set(key, value string) error {
	if err := e.Locked(key); err != nil {
		return err
	}
	stored := value
	if d, ok := Lookup(key); ok && d.Encrypted() {
		var err error
		if stored, err = e.vault.Seal(configName(key), value); err != nil {
			return err
		}
	}
	if err := e.backend.SetConfig(map[string]string{key: stored}); err != nil {
		return err
	}
	e.vars[key] = value
	return nil
}

// Reset removes the value set by the user: the key falls back to its
// default.
func (e *Env) Reset(key string) error {
	if err := e.backend.DeleteConfig(key); err != nil {
		return err
	}
	delete(e.vars, key)
	delete(e.locked, key)
	return nil
}

// GeneratePassword returns a random 32-character alphanumeric password.
func GeneratePassword() string { return randstr.New(randstr.Alphanumeric, 32) }

// ExtraPackages merges EXTRA_<type>_PACKAGES (every PHP version) and
// EXTRA_<type>_PACKAGES_<version without dot> (e.g. _84), space-separated,
// without duplicates. packageType is "APT", "APK" or "COMPOSER".
func (e *Env) ExtraPackages(phpVersion, packageType string) string {
	suffix := strings.ReplaceAll(phpVersion, ".", "")
	all := e.Get("EXTRA_"+packageType+"_PACKAGES") + " " + e.Get("EXTRA_"+packageType+"_PACKAGES_"+suffix)

	var packages []string
	for _, pkg := range strings.Fields(all) {
		if !slices.Contains(packages, pkg) {
			packages = append(packages, pkg)
		}
	}
	return strings.Join(packages, " ")
}

// ImageDistro returns PHP_IMAGE_DISTRO ("alpine" by default, or "trixie").
func (e *Env) ImageDistro() (string, error) {
	return phpversions.ResolveDistro(e.Get("PHP_IMAGE_DISTRO"))
}

// ExtraSystemPackages returns the extra packages of the configured
// distribution: EXTRA_APK_PACKAGES* on Alpine, EXTRA_APT_PACKAGES* on
// Trixie. warning is set when APT packages are configured on Alpine, where
// they are ignored.
func (e *Env) ExtraSystemPackages(phpVersion string) (packages, warning string, err error) {
	distro, err := e.ImageDistro()
	if err != nil {
		return "", "", err
	}
	if distro != "alpine" {
		return e.ExtraPackages(phpVersion, "APT"), "", nil
	}
	if e.ExtraPackages(phpVersion, "APT") != "" {
		warning = i18n.T("EXTRA_APT_PACKAGES is ignored on Alpine images: use EXTRA_APK_PACKAGES, " +
			"or set PHP_IMAGE_DISTRO=trixie.")
	}
	return e.ExtraPackages(phpVersion, "APK"), warning, nil
}

// PdftkEnabled reports whether INSTALL_PDFTK is exactly "true".
func (e *Env) PdftkEnabled() bool { return e.Get("INSTALL_PDFTK") == "true" }

// WorkersKey turns on the workers of the PHP projects.
const WorkersKey = "PHP_WORKERS"

// WorkersEnabled reports whether PHP_WORKERS is exactly "true": the PHP
// images have supervisord, which runs the workers.
func (e *Env) WorkersEnabled() bool { return e.Get(WorkersKey) == "true" }

// IsProduction reports whether APP_ENV is "prod" or "production".
func (e *Env) IsProduction() bool {
	appEnv := e.Get("APP_ENV")
	return appEnv == "prod" || appEnv == "production"
}

// RedisEnabled reports whether REDIS_ENABLED is "true" (trimmed, any case).
func (e *Env) RedisEnabled() bool {
	return strings.ToLower(strings.TrimSpace(e.Get("REDIS_ENABLED"))) == "true"
}

// DNSServerEnabled reports whether DNS_SERVER is exactly "true".
func (e *Env) DNSServerEnabled() bool { return e.Get("DNS_SERVER") == "true" }

// SoketiEnabled reports whether SOKETI_ENABLED is "true" (trimmed, any case).
func (e *Env) SoketiEnabled() bool { return soketi.Enabled(e) }

// S3Enabled reports whether S3_ENABLED is "true" (trimmed, any case).
func (e *Env) S3Enabled() bool { return s3.Enabled(e) }

// ParseDBEngines parses a comma-separated DB_ENGINES value: trimmed,
// lowercased, unknown engines dropped, order and duplicates kept.
func ParseDBEngines(s string) []string {
	var engines []string
	for _, e := range strings.Split(s, ",") {
		e = strings.ToLower(strings.TrimSpace(e))
		if slices.Contains(validDBEngines, e) {
			engines = append(engines, e)
		}
	}
	return engines
}

// DBEngines returns the enabled database engines, ["mariadb"] when none.
func (e *Env) DBEngines() []string {
	value := e.Get("DB_ENGINES")
	if value == "" {
		value = "mariadb"
	}
	if engines := ParseDBEngines(value); len(engines) > 0 {
		return engines
	}
	return []string{"mariadb"}
}

// PHPMyAdminEnabled reports whether PMA_ENABLED is "true" (trimmed, any
// case). phpMyAdmin also needs MariaDB or MySQL: see PHPMyAdminRuns.
func (e *Env) PHPMyAdminEnabled() bool {
	return strings.ToLower(strings.TrimSpace(e.Get(PMAEnabledKey))) == "true"
}

// PGAdminEnabled reports whether PGADMIN_ENABLED is "true" (trimmed, any
// case). pgAdmin also needs PostgreSQL: see PGAdminRuns.
func (e *Env) PGAdminEnabled() bool {
	return strings.ToLower(strings.TrimSpace(e.Get(PGAdminEnabledKey))) == "true"
}

// PHPMyAdminRuns reports whether the stack runs phpMyAdmin: enabled, in
// development, with MariaDB or MySQL.
func (e *Env) PHPMyAdminRuns() bool {
	engines := e.DBEngines()
	return e.PHPMyAdminEnabled() && !e.IsProduction() &&
		(slices.Contains(engines, "mariadb") || slices.Contains(engines, "mysql"))
}

// PGAdminRuns reports whether the stack runs pgAdmin: enabled, in
// development, with PostgreSQL.
func (e *Env) PGAdminRuns() bool {
	return e.PGAdminEnabled() && !e.IsProduction() && slices.Contains(e.DBEngines(), "postgresql")
}

// PHPMyAdminPort returns the host port of phpMyAdmin (PMA_PORT).
func (e *Env) PHPMyAdminPort() string { return e.getOr("PMA_PORT", "8080") }

// PGAdminPort returns the host port of pgAdmin (PGADMIN_PORT).
func (e *Env) PGAdminPort() string { return e.getOr("PGADMIN_PORT", "8081") }

// ServicesExposed reports whether EXPOSE_SERVICES is "true": the service
// ports are published on every interface instead of 127.0.0.1 only.
func (e *Env) ServicesExposed() bool { return e.Get("EXPOSE_SERVICES") == "true" }

// ResolveDir returns the directory configured by key (default when empty),
// relative to projectDir unless absolute.
func (e *Env) ResolveDir(key, def, projectDir string) string {
	p := e.getOr(key, def)
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(projectDir, p)
}

// CertsDir returns <CADDY_DIR>/certs. Every command uses it: a CERTS_DIR
// variable is ignored.
func (e *Env) CertsDir(projectDir string) string {
	return filepath.Join(e.ResolveDir("CADDY_DIR", "./caddy", projectDir), "certs")
}

// ComposeEnvVars returns every variable the generated compose file expects.
func (e *Env) ComposeEnvVars(projectDir, customPath string, dbEngines []string) (map[string]string, error) {
	if err := e.Locked(); err != nil {
		return nil, err
	}
	// localhost prefixes the development port bindings; bind is the address
	// the services listen on in production (host network)
	localhost, bind := "127.0.0.1:", "127.0.0.1"
	if e.ServicesExposed() {
		localhost, bind = "", "0.0.0.0"
	}
	// Redis has no authentication without REDIS_PASSWORD: it then stays on
	// 127.0.0.1 even with EXPOSE_SERVICES, or any peer of the network would
	// read and write the sessions, caches and queues of every project
	redisPassword := e.Get("REDIS_PASSWORD")
	redisLocalhost, redisBind := "127.0.0.1:", "127.0.0.1"
	if redisPassword != "" {
		redisLocalhost, redisBind = localhost, bind
	}
	uid, err := e.Require("UID")
	if err != nil {
		return nil, err
	}
	gid, err := e.Require("GID")
	if err != nil {
		return nil, err
	}

	vars := map[string]string{
		"CUSTOM_PATH":              customPath,
		"UID":                      uid,
		"GID":                      gid,
		"BIND_ADDRESS":             bind,
		"DB_PORT":                  localhost + e.getOr("DB_PORT", "3306") + ":3306",
		"DB_LISTEN_PORT":           e.getOr("DB_PORT", "3306"),
		"PMA_PORT":                 localhost + e.PHPMyAdminPort() + ":80",
		"PMA_AUTOLOGIN":            strconv.FormatBool(!e.ServicesExposed()), // root auto-login only on 127.0.0.1
		"REDIS_PORT":               redisLocalhost + e.getOr("REDIS_PORT", "6379") + ":6379",
		"REDIS_LISTEN_PORT":        e.getOr("REDIS_PORT", "6379"),
		"REDIS_BIND_ADDRESS":       redisBind,
		"REDIS_PASSWORD":           redisPassword,
		"WEB_HTTP_PORT":            e.getOr("WEB_HTTP_PORT", "80"),
		"WEB_HTTPS_PORT":           e.getOr("WEB_HTTPS_PORT", "443"),
		"MYSQL_MAX_ALLOWED_PACKET": e.getOr("MYSQL_MAX_ALLOWED_PACKET", "512M"),
		"PWD":                      projectDir,
		"CADDY_DIR":                e.ResolveDir("CADDY_DIR", "./caddy", projectDir),
		"DATABASE_DIR":             e.ResolveDir("DATABASE_DIR", "./database", projectDir),
	}
	dbVars, err := e.dbEnvVars(dbEngines, localhost)
	if err != nil {
		return nil, err
	}
	soketiVars, err := soketi.ComposeEnvVars(e, localhost)
	if err != nil {
		return nil, err
	}
	s3Vars, err := s3.ComposeEnvVars(e, localhost, e.ResolveDir(s3.DirKey, s3.DefaultDir, projectDir))
	if err != nil {
		return nil, err
	}
	maps.Copy(vars, dbVars)
	maps.Copy(vars, soketiVars)
	maps.Copy(vars, s3Vars)
	return vars, nil
}

// dbEnvVars returns the compose variables of the enabled database engines.
func (e *Env) dbEnvVars(dbEngines []string, localhost string) (map[string]string, error) {
	vars := map[string]string{}
	if slices.Contains(dbEngines, "mariadb") {
		password, err := e.Require("MARIADB_ROOT_PASSWORD")
		if err != nil {
			return nil, err
		}
		vars["MARIADB_ROOT_PASSWORD"] = password
		vars["MARIADB_VERSION"] = e.getOr("MARIADB_VERSION", "10.11.9")
	}
	if slices.Contains(dbEngines, "mysql") {
		password, err := e.Require("MYSQL_ROOT_PASSWORD")
		if err != nil {
			return nil, err
		}
		vars["MYSQL_ROOT_PASSWORD"] = password
		vars["MYSQL_VERSION"] = e.getOr("MYSQL_VERSION", "8.0")
		vars["MYSQL_PORT"] = localhost + e.getOr("MYSQL_PORT", "3307") + ":3306"
		vars["MYSQL_LISTEN_PORT"] = e.getOr("MYSQL_PORT", "3307")
	}
	if slices.Contains(dbEngines, "postgresql") {
		password, err := e.Require("POSTGRES_PASSWORD")
		if err != nil {
			return nil, err
		}
		vars["POSTGRES_PASSWORD"] = password
		vars["POSTGRES_USER"] = e.getOr("POSTGRES_USER", "postgres")
		vars["POSTGRES_VERSION"] = e.getOr("POSTGRES_VERSION", "16")
		vars["POSTGRES_PORT"] = localhost + e.getOr("POSTGRES_PORT", "5432") + ":5432"
		vars["POSTGRES_LISTEN_PORT"] = e.getOr("POSTGRES_PORT", "5432")
		vars["PGADMIN_PORT"] = localhost + e.PGAdminPort() + ":80"
	}
	return vars, nil
}

// getOr returns a variable, def when missing or empty.
func (e *Env) getOr(key, def string) string {
	if v := e.Get(key); v != "" {
		return v
	}
	return def
}
