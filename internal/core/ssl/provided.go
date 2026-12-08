package ssl

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/leobsst/frankenmanager/internal/core/safefile"
	"github.com/leobsst/frankenmanager/internal/i18n"
)

// MaxPEMSize bounds a certificate (with its chain) or a private key: far
// above any real one, far below what would weigh on the daemon.
const MaxPEMSize = 256 << 10

// Provided is a certificate of one's own, served in place of the mkcert
// one. CertPath and KeyPath are the files it comes from, read again on
// every GenerateAll (a renewed certificate is picked up on the next start);
// both empty for an uploaded one, which only another upload replaces.
type Provided struct {
	CertPath string
	KeyPath  string
}

// Info describes a certificate.
type Info struct {
	Issuer  string    `json:"issuer"`
	Names   []string  `json:"names"` // the DNS names and addresses it covers
	Expires time.Time `json:"expires"`
}

// provided returns the hosts served with a certificate of one's own.
func (m *Manager) provided() (map[string]Provided, error) {
	if m.Provided == nil {
		return nil, nil
	}
	return m.Provided()
}

// validName refuses a host that would not name a file of the certs
// directory.
func validName(host string) error {
	if host == "" || host == ".." || strings.ContainsAny(host, `/\`) {
		return &Error{i18n.Tf("Invalid domain name: %s", host)}
	}
	return nil
}

// Check returns what the PEM certificate is, once checked that the PEM key
// is its own, that it has not expired and that it covers host ("" for any
// name). The chain may follow the certificate, which comes first.
func Check(certPEM, keyPEM []byte, host string, now time.Time) (Info, error) {
	if len(certPEM) > MaxPEMSize || len(keyPEM) > MaxPEMSize {
		return Info{}, &Error{i18n.Tf("The certificate and its key are limited to %d KiB each.", MaxPEMSize>>10)}
	}
	if block, _ := pem.Decode(keyPEM); block != nil && (block.Type == "ENCRYPTED PRIVATE KEY" ||
		strings.Contains(block.Headers["Proc-Type"], "ENCRYPTED")) {
		return Info{}, &Error{i18n.T("The private key is protected by a passphrase: provide it without one.")}
	}
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return Info{}, &Error{i18n.Tf("The certificate and its private key cannot be used together: %v", err)}
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return Info{}, &Error{i18n.Tf("The certificate cannot be read: %v", err)}
	}
	info := describe(leaf)
	if now.After(leaf.NotAfter) {
		return info, &Error{i18n.Tf("The certificate expired on %s.", leaf.NotAfter.Format(time.DateOnly))}
	}
	if host != "" && leaf.VerifyHostname(host) != nil {
		return info, &Error{i18n.Tf("The certificate does not cover %s: it is made for %s.", host, strings.Join(info.Names, ", "))}
	}
	return info, nil
}

func describe(leaf *x509.Certificate) Info {
	issuer := leaf.Issuer.CommonName
	if issuer == "" {
		issuer = strings.Join(leaf.Issuer.Organization, ", ")
	}
	names := slices.Clone(leaf.DNSNames)
	for _, ip := range leaf.IPAddresses {
		names = append(names, ip.String())
	}
	if len(names) == 0 && leaf.Subject.CommonName != "" {
		names = []string{leaf.Subject.CommonName}
	}
	return Info{Issuer: issuer, Names: names, Expires: leaf.NotAfter}
}

// Install makes certPEM and keyPEM the certificate of host, once checked
// (see Check). Like the mkcert ones, the files never go through a link the
// containers may have planted in the certs directory.
func (m *Manager) Install(host string, certPEM, keyPEM []byte) (Info, error) {
	if err := validName(host); err != nil {
		return Info{}, err
	}
	info, err := Check(certPEM, keyPEM, host, m.Now())
	if err != nil {
		return info, err
	}
	if err := safefile.WriteFile(filepath.Join(m.Dir, host+"-key.pem"), keyPEM, certMode); err != nil {
		return info, err
	}
	return info, safefile.WriteFile(filepath.Join(m.Dir, host+".pem"), certPEM, certMode)
}

// InstallFiles is Install with the certificate and the key read from the
// files certPath and keyPath of this machine.
func (m *Manager) InstallFiles(host, certPath, keyPath string) (Info, error) {
	certPEM, err := readPEM(certPath)
	if err != nil {
		return Info{}, err
	}
	keyPEM, err := readPEM(keyPath)
	if err != nil {
		return Info{}, err
	}
	return m.Install(host, certPEM, keyPEM)
}

// readPEM reads a certificate or key file, which must be a regular file of
// a sensible size: the path comes from a request.
func readPEM(path string) ([]byte, error) {
	if !filepath.IsAbs(path) {
		return nil, &Error{i18n.Tf("Certificate file %s: give its absolute path.", path)}
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, &Error{i18n.Tf("Certificate file %s: %v", path, unwrapPath(err))}
	}
	defer func() { _ = f.Close() }()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return nil, &Error{i18n.Tf("Certificate file %s: not a regular file.", path)}
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxPEMSize+1))
	if err != nil {
		return nil, &Error{i18n.Tf("Certificate file %s: %v", path, err)}
	}
	return data, nil
}

// unwrapPath drops the path an *os.PathError repeats.
func unwrapPath(err error) error {
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		return pathErr.Err
	}
	return err
}

// Describe returns what the certificate installed for host is, false when
// there is none or it cannot be read.
func (m *Manager) Describe(host string) (Info, bool) {
	if validName(host) != nil {
		return Info{}, false
	}
	data, err := safefile.ReadFile(filepath.Join(m.Dir, host+".pem"))
	if err != nil {
		return Info{}, false
	}
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "CERTIFICATE" {
		return Info{}, false
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return Info{}, false
	}
	return describe(leaf), true
}

// refresh brings the provided certificate of host up to date: read again
// from its files when it has some, the installed copy staying in place when
// they cannot be read or no longer hold a usable certificate.
func (m *Manager) refresh(host string, p Provided) {
	if p.CertPath == "" {
		m.Log.Info(i18n.Tf("Certificate for %s is provided, kept as is", host))
		return
	}
	if _, err := m.InstallFiles(host, p.CertPath, p.KeyPath); err != nil {
		m.Log.Info(i18n.Tf("Certificate for %s not read again, the installed one is kept: %v", host, err))
		return
	}
	m.Log.Info(i18n.Tf("Certificate for %s read again from %s", host, p.CertPath))
}
