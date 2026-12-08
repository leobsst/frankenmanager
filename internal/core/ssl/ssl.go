// Package ssl generates the site certificates with mkcert.
package ssl

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/leobsst/frankenmanager/internal/command"
	"github.com/leobsst/frankenmanager/internal/core/s3"
	"github.com/leobsst/frankenmanager/internal/core/safefile"
	"github.com/leobsst/frankenmanager/internal/i18n"
)

const (
	// maxAge is the age under which a certificate is kept.
	maxAge = 30 * 24 * time.Hour
	// certMode is the mode of every file of the certs directory.
	certMode = 0o750
)

// Error is a certificate failure.
type Error struct{ Msg string }

func (e *Error) Error() string { return e.Msg }

// Logger receives the progress messages.
type Logger interface {
	Info(msg string)
	Success(msg string)
}

// Manager writes certificates into a certs directory.
type Manager struct {
	Dir string // <CADDY_DIR>/certs, mounted as /certs in the containers
	Run command.Runner
	Log Logger
	Now func() time.Time
	// Provided returns the hosts served with a certificate of one's own,
	// by name: mkcert never makes theirs. Nil when there is none.
	Provided func() (map[string]Provided, error)
}

// New returns a Manager for certsDir, which it creates.
func New(certsDir string, log Logger) (*Manager, error) {
	if err := os.MkdirAll(certsDir, 0o755); err != nil {
		return nil, err
	}
	return &Manager{Dir: certsDir, Run: command.Exec{}, Log: log, Now: time.Now}, nil
}

func (m *Manager) mkcert() (string, error) {
	p := m.Run.LookPath("mkcert")
	if p == "" {
		return "", &Error{i18n.T("mkcert not found. Please install mkcert first.")}
	}
	return p, nil
}

// RootCAPath returns mkcert's own rootCA.pem, the CA trusted on this
// machine, not a copy in caddy/certs.
func RootCAPath(ctx context.Context, run command.Runner) (string, error) {
	mkcert := run.LookPath("mkcert")
	if mkcert == "" {
		return "", &Error{Msg: i18n.T("mkcert not found. Run `sudo frankenmanager setup --install-mkcert` first.")}
	}
	res, err := run.Run(ctx, command.Cmd{Name: mkcert, Args: []string{"-CAROOT"}})
	if err != nil {
		return "", &Error{Msg: i18n.Tf("Could not determine mkcert's CA root: %v", err)}
	}
	if !res.OK() {
		return "", &Error{Msg: i18n.Tf("Could not determine mkcert's CA root: %v", strings.TrimSpace(string(res.Stderr)))}
	}
	return filepath.Join(strings.TrimSpace(string(res.Stdout)), "rootCA.pem"), nil
}

// InstallCA copies the root CA installed by `setup` into the certs
// directory: the containers trust it on startup, so that PHP calls between
// local domains validate too.
func (m *Manager) InstallCA(ctx context.Context) error {
	mkcert, err := m.mkcert()
	if err != nil {
		return err
	}
	res, err := m.Run.Run(ctx, command.Cmd{Name: mkcert, Args: []string{"-CAROOT"}})
	if err != nil || !res.OK() {
		return &Error{i18n.T("Could not determine mkcert's CA root. Run `sudo frankenmanager setup --install-mkcert` first.")}
	}
	caRoot := strings.TrimSpace(string(res.Stdout))
	cert, key := filepath.Join(caRoot, "rootCA.pem"), filepath.Join(caRoot, "rootCA-key.pem")
	if !isFile(cert) || !isFile(key) {
		return &Error{i18n.T("No root CA installed yet. Run `sudo frankenmanager setup --install-mkcert` first.")}
	}
	if f, err := os.Open(key); err != nil {
		// Typically left owned by root by an older `sudo frankenmanager setup`
		return &Error{i18n.Tf("Cannot read the root CA key %s (permission denied). "+
			"Run `sudo frankenmanager setup --install-mkcert` again to fix its "+
			`ownership, or: sudo chown -R "$(whoami)" "%s"`, key, caRoot)}
	} else {
		_ = f.Close()
	}
	data, err := os.ReadFile(cert)
	if err != nil {
		return err
	}
	// The containers mount the certs directory read-write: never through a
	// link planted there
	return safefile.WriteFile(filepath.Join(m.Dir, "rootCA.pem"), data, 0o644)
}

// generateEnv limits mkcert's trust store checks to the system store: before
// each certificate it otherwise checks that its CA is in Firefox's NSS
// databases, reading the Firefox profiles. Run by the daemon (through
// FrankenManager.app on macOS), that read asks for access to Firefox's data
// in Privacy & Security, blocked until accepted. Generating a certificate
// needs none of it: `setup --install-mkcert` installs the CA in Firefox.
var generateEnv = map[string]string{"TRUST_STORES": "system"}

// generate runs mkcert for domain into <domain>.pem / <domain>-key.pem,
// valid for domain and the extra names. mkcert writes them into a private
// temporary directory, then they are moved into the certs directory without
// following a link the containers may have planted there (mkcert would
// write through it). The names come after "--": never read as flags.
func (m *Manager) generate(ctx context.Context, mkcert, domain string, extra ...string) (command.Result, error) {
	tmp, err := os.MkdirTemp("", "frankenmanager-cert-")
	if err != nil {
		return command.Result{}, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	if domain == "" || domain == ".." || strings.ContainsAny(domain, `/\`) {
		return command.Result{}, &Error{i18n.Tf("Invalid domain name: %s", domain)}
	}
	files := []string{domain + ".pem", domain + "-key.pem"}
	args := []string{
		"-cert-file", filepath.Join(tmp, files[0]),
		"-key-file", filepath.Join(tmp, files[1]),
		"--", domain,
	}
	res, err := m.Run.Run(ctx, command.Cmd{Name: mkcert, Args: append(args, extra...), Env: generateEnv})
	if err != nil || !res.OK() {
		return res, err
	}
	for _, f := range files {
		if err := install(filepath.Join(tmp, f), filepath.Join(m.Dir, f)); err != nil {
			return res, err
		}
	}
	return res, nil
}

// install copies the file mkcert wrote at src to dst, with its mode. mkcert
// succeeded: a file it did not write is left as is.
func install(src, dst string) error {
	info, err := os.Lstat(src)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return safefile.WriteFile(dst, data, info.Mode().Perm())
}

// GenerateLocalhost (re)generates the localhost certificate.
func (m *Manager) GenerateLocalhost(ctx context.Context) error {
	mkcert, err := m.mkcert()
	if err != nil {
		return err
	}
	res, err := m.generate(ctx, mkcert, "localhost")
	if err != nil || !res.OK() {
		return &Error{i18n.Tf("Failed to generate localhost certificate: %s", failure(res, err))}
	}
	return nil
}

// GenerateDomain generates the certificate of domain, unless one younger
// than 30 days exists and force is off, or the domain is served with a
// certificate of one's own. It reports whether it generated.
// The S3 certificate also covers every bucket host.
func (m *Manager) GenerateDomain(ctx context.Context, domain string, force bool) (bool, error) {
	provided, err := m.provided()
	if err != nil {
		return false, err
	}
	if _, ok := provided[domain]; ok {
		return false, nil
	}
	var extra []string
	if domain == s3.Domain {
		extra = s3.CertNames[1:]
	}
	mkcert, err := m.mkcert()
	if err != nil {
		return false, err
	}
	if !force && isFile(filepath.Join(m.Dir, domain+"-key.pem")) {
		if age, ok := m.age(domain); ok && age < maxAge {
			return false, nil
		}
	}
	res, err := m.generate(ctx, mkcert, domain, extra...)
	if err != nil || !res.OK() {
		return false, &Error{i18n.Tf("Failed to generate certificate for %s: %s", domain, failure(res, err))}
	}
	return true, nil
}

func failure(res command.Result, err error) string {
	if err != nil {
		return err.Error()
	}
	return string(res.Stderr)
}

// age returns the age of a domain's certificate (file modification time).
func (m *Manager) age(domain string) (time.Duration, bool) {
	info, err := os.Stat(filepath.Join(m.Dir, domain+".pem"))
	if err != nil {
		return 0, false
	}
	return m.Now().Sub(info.ModTime()), true
}

// GenerateAll syncs the CA, regenerates the localhost certificate and, in
// development, generates the certificates of domains. Those served with a
// certificate of one's own keep it in every mode, read again from its files
// when it has some. Every file of the certs directory then gets mode 0750.
func (m *Manager) GenerateAll(ctx context.Context, domains []string, force, production bool) error {
	if err := m.InstallCA(ctx); err != nil {
		return err
	}
	if err := m.GenerateLocalhost(ctx); err != nil {
		return err
	}
	provided, err := m.provided()
	if err != nil {
		return err
	}
	// mkcert makes the certificates of the others
	local := make([]string, 0, len(domains))
	for _, d := range domains {
		if p, ok := provided[d]; ok {
			m.refresh(d, p)
		} else {
			local = append(local, d)
		}
	}
	if !production && (len(local) > 0 || len(domains) == 0) {
		domains = local
		m.Log.Info(i18n.Tf("Creating SSL certificates for: %s", strings.Join(domains, ", ")))
		for _, d := range domains {
			generated, err := m.GenerateDomain(ctx, d, force)
			if err != nil {
				return err
			}
			if !generated {
				age, _ := m.age(d)
				m.Log.Info(i18n.Tf("Certificate for %s still valid (%d days old), skipping", d,
					int(age/(24*time.Hour))))
			}
		}
		m.Log.Success(i18n.T("SSL certificates generated!"))
	}

	// Through a root: a regular file swapped for a link meanwhile cannot
	// get another file outside the directory changed
	root, err := os.OpenRoot(m.Dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	entries, err := os.ReadDir(m.Dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Type().IsRegular() {
			if err := root.Chmod(e.Name(), certMode); err != nil {
				return err
			}
		}
	}
	return nil
}

func isFile(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.Mode().IsRegular()
}
