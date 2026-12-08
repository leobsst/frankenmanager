package domains

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/leobsst/frankenmanager/internal/core/ssl"
	"github.com/leobsst/frankenmanager/internal/core/store"
	"github.com/leobsst/frankenmanager/internal/i18n"
)

// Certificate is the certificate of one's own a host is served with.
type Certificate struct {
	store.Certificate
	// What the installed certificate is; left out when it cannot be read
	Issuer  string     `json:"issuer,omitempty"`
	Names   []string   `json:"names,omitempty"`
	Expires *time.Time `json:"expires,omitempty"`
}

func certificate(c store.Certificate, info ssl.Info, known bool) Certificate {
	out := Certificate{Certificate: c}
	if known {
		out.Issuer, out.Names, out.Expires = info.Issuer, info.Names, &info.Expires
	}
	return out
}

// CertificateSource is where a certificate of one's own comes from: its
// content (Cert and Key, in PEM, the chain after the certificate), or the
// files of this machine holding it (CertPath and KeyPath), which are then
// read again on every start so that a renewed certificate is picked up.
type CertificateSource struct {
	Cert     string
	Key      string
	CertPath string
	KeyPath  string
}

// ByPath checks that the source is complete and of one kind, and reports
// whether it names files.
func (c CertificateSource) ByPath() (bool, error) {
	content := c.Cert != "" || c.Key != ""
	files := c.CertPath != "" || c.KeyPath != ""
	switch {
	case content == files:
		return false, i18n.NewError("Provide the certificate and its private key, either as content or as files of this machine.")
	case files && (c.CertPath == "" || c.KeyPath == ""), content && (c.Cert == "" || c.Key == ""):
		return false, i18n.NewError("A certificate comes with its private key: provide both.")
	}
	return files, nil
}

// Certificates returns the hosts served with a certificate of one's own.
func (s *Service) Certificates() ([]Certificate, error) {
	list, err := s.Store.Certificates()
	if err != nil || len(list) == 0 {
		return []Certificate{}, err
	}
	certs, err := s.Certs()
	if err != nil {
		return nil, err
	}
	out := make([]Certificate, 0, len(list))
	for _, c := range list {
		info, ok := certs.Describe(c.Host)
		out = append(out, certificate(c, info, ok))
	}
	return out, nil
}

// SetCertificate serves host with a certificate of one's own in place of
// the mkcert one, which is never made again for it. The certificate must
// match its key, cover host and not be expired. With restart (the stack
// runs), what serves the host is restarted to load it.
func (s *Service) SetCertificate(ctx context.Context, host string, src CertificateSource, restart bool) (Certificate, error) {
	php, isDomain, err := s.servedHost(host)
	if err != nil {
		return Certificate{}, err
	}
	files, err := src.ByPath()
	if err != nil {
		return Certificate{}, err
	}
	certs, err := s.Certs()
	if err != nil {
		return Certificate{}, err
	}
	record := store.Certificate{Host: host}
	var info ssl.Info
	if files {
		record.CertPath, record.KeyPath = strings.TrimSpace(src.CertPath), strings.TrimSpace(src.KeyPath)
		info, err = certs.InstallFiles(host, record.CertPath, record.KeyPath)
	} else {
		info, err = certs.Install(host, []byte(src.Cert), []byte(src.Key))
	}
	if err != nil {
		return Certificate{}, err
	}
	if err := s.Store.SetCertificate(record); err != nil {
		return Certificate{}, err
	}
	s.Log.Success(i18n.Tf("Certificate of %s installed: issued by %s, valid until %s.", host, info.Issuer,
		info.Expires.Format(time.DateOnly)))
	if restart {
		s.restartServing(ctx, php, isDomain)
	}
	return certificate(record, info, true), nil
}

// ResetCertificate gives host a mkcert certificate again, in development.
// In production, where mkcert makes none, the installed files stay in
// place and are simply no longer managed.
func (s *Service) ResetCertificate(ctx context.Context, host string, restart bool) error {
	list, err := s.Store.Certificates()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(list, func(c store.Certificate) bool { return c.Host == host })
	if i < 0 {
		return i18n.Errorf("%s has no certificate of its own.", host)
	}
	if err := s.Store.RemoveCertificates([]string{host}); err != nil {
		return err
	}
	if s.Env.IsProduction() {
		s.Log.Success(i18n.Tf("Certificate of %s no longer managed: its files stay in place.", host))
		return nil
	}
	// The record is gone: registered or not, the host gets its mkcert
	// certificate back
	php, isDomain, _ := s.Store.DomainPHPVersion(host)
	certs, err := s.Certs()
	if err != nil {
		return err
	}
	s.Log.Step(i18n.T("Generating SSL certificates..."))
	if err := certs.GenerateAll(ctx, []string{host}, true, false); err != nil {
		// Not left without a managed certificate: its own one stays
		_ = s.Store.SetCertificate(list[i])
		return err
	}
	if restart {
		s.restartServing(ctx, php, isDomain)
	}
	return nil
}

// restartServing restarts what serves a host: the PHP container of a
// domain, and the reverse proxy.
func (s *Service) restartServing(ctx context.Context, php string, isDomain bool) {
	if isDomain {
		s.restartVersion(ctx, php)
	}
	s.restartProxy(ctx)
}
