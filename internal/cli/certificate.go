package cli

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/leobsst/frankenmanager/internal/core/ssl"
	"github.com/leobsst/frankenmanager/internal/i18n"
	"github.com/leobsst/frankenmanager/internal/ui"
)

func newCertificateCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "certificate",
		Aliases: []string{"cert"},
		Short:   i18n.T("Serve hosts with certificates of your own instead of the mkcert ones."),
		Long: i18n.T(`Serve hosts with certificates of your own instead of the mkcert ones.

A certificate must match its private key, cover the host and not be
expired. mkcert never makes the certificate of that host again.

By default the certificate is given by the path of its files, which are
read again on every start and restart: a renewed certificate is picked up.
With --copy, their content is stored once, and only another 'set' replaces
it: use it for files that will not stay where they are.

Examples:
    frankenmanager certificate                       # List them
    frankenmanager certificate set "app.example.com" --cert /etc/ssl/app.pem --key /etc/ssl/app-key.pem
    frankenmanager certificate set "app.example.com" --cert ./fullchain.pem --key ./privkey.pem --copy
    frankenmanager certificate reset "app.example.com"   # Back to mkcert`),
		Args: noArgs,
		RunE: func(*cobra.Command, []string) error { return a.listCertificates() },
	}
	list := &cobra.Command{
		Use:   "list",
		Short: i18n.T("List the hosts served with a certificate of your own."),
		Args:  noArgs,
		RunE:  func(*cobra.Command, []string) error { return a.listCertificates() },
	}
	var certFile, keyFile string
	var copyFiles bool
	set := &cobra.Command{
		Use:   "set HOST",
		Short: i18n.T("Serve a host with a certificate of your own."),
		Args:  rangeArgs(1, "HOST"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.setCertificate(cmd.Context(), args[0], certFile, keyFile, copyFiles)
		},
	}
	f := set.Flags()
	f.StringVar(&certFile, "cert", "", i18n.T("Certificate file (PEM, its chain after it)"))
	f.StringVar(&keyFile, "key", "", i18n.T("Private key file (PEM, without a passphrase)"))
	f.BoolVar(&copyFiles, "copy", false, i18n.T("Store the content of the files once instead of reading them again on every start"))
	_ = set.MarkFlagRequired("cert")
	_ = set.MarkFlagRequired("key")
	reset := &cobra.Command{
		Use:   "reset HOST",
		Short: i18n.T("Give a host its mkcert certificate back."),
		Args:  rangeArgs(1, "HOST"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.resetCertificate(cmd.Context(), args[0])
		},
	}
	cmd.AddCommand(list, set, reset)
	return cmd
}

// listCertificates prints the hosts served with a certificate of one's own.
func (a *app) listCertificates() (err error) {
	dir, e, err := a.prepare()
	if err != nil {
		return err
	}
	s, err := a.openStore(dir)
	if err != nil {
		return err
	}
	defer closeStore(s, &err)
	list, err := s.Certificates()
	if err != nil {
		return err
	}
	if len(list) == 0 {
		a.log.Info(i18n.T("Every host is served with its mkcert certificate."))
		a.log.Info(i18n.T(`Use 'frankenmanager certificate set "domain" --cert FILE --key FILE' to provide one.`))
		return nil
	}
	certs, err := a.ssl(e.CertsDir(dir))
	if err != nil {
		return err
	}
	t := ui.Table{Title: i18n.T("Certificates of your own"), Columns: []ui.Column{
		{Header: i18n.T("Domain"), Color: ui.Cyan}, {Header: i18n.T("Issuer")}, {Header: i18n.T("Valid until")},
		{Header: i18n.T("Source"), Faint: true},
	}}
	for _, c := range list {
		issuer, until := "-", "-"
		if info, ok := certs.Describe(c.Host); ok {
			issuer, until = info.Issuer, info.Expires.Format(time.DateOnly)
		}
		source := c.CertPath
		if source == "" {
			source = i18n.T("stored copy")
		}
		t.Rows = append(t.Rows, []string{c.Host, issuer, until, source})
	}
	a.con.PrintTable(t)
	return nil
}

// setCertificate serves host with the certificate of certFile and keyFile:
// by their path, or by their content with copyFiles.
func (a *app) setCertificate(ctx context.Context, host, certFile, keyFile string, copyFiles bool) error {
	dir, _, err := a.prepare()
	if err != nil {
		return err
	}
	body := map[string]string{}
	for field, file := range map[string]string{"cert": certFile, "key": keyFile} {
		// The daemon reads the files from its own working directory
		path, err := filepath.Abs(file)
		if err != nil {
			return err
		}
		if !copyFiles {
			body[field+"_path"] = path
			continue
		}
		info, err := os.Stat(path)
		if err != nil {
			return i18n.Errorf("Certificate file %s: %v", path, err)
		}
		if !info.Mode().IsRegular() || info.Size() > ssl.MaxPEMSize {
			return i18n.Errorf("Certificate file %s: not a certificate or key file.", path)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return i18n.Errorf("Certificate file %s: %v", path, err)
		}
		body[field] = string(data)
	}
	return reported(a.runOp(ctx, dir, http.MethodPut, "/api/v1/hosts/"+url.PathEscape(host)+"/certificate", body, nil))
}

// resetCertificate gives host its mkcert certificate back.
func (a *app) resetCertificate(ctx context.Context, host string) error {
	dir, _, err := a.prepare()
	if err != nil {
		return err
	}
	return reported(a.runOp(ctx, dir, http.MethodDelete, "/api/v1/hosts/"+url.PathEscape(host)+"/certificate", nil, nil))
}
