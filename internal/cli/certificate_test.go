package cli

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/leobsst/frankenmanager/internal/core/ssl/ssltest"
)

// A host is served with a certificate of one's own, which mkcert leaves
// alone until the host goes back to it; a removed host forgets its own.
func TestCertificateOfOnesOwn(t *testing.T) {
	e := startedEnv(t)
	cert, key := ssltest.SelfSigned(t, time.Now().Add(24*time.Hour), "app.test")
	certFile, keyFile := filepath.Join(e.root, "fullchain.pem"), filepath.Join(e.root, "privkey.pem")
	writeFile(t, certFile, string(cert))
	writeFile(t, keyFile, string(key))
	installed := filepath.Join(e.dir, "caddy", "certs", "app.test.pem")
	mkcertFor := func(host string) bool {
		return slices.ContainsFunc(e.cmd.Lines(), func(l string) bool {
			return strings.Contains(l, "mkcert") && strings.HasSuffix(l, " "+host)
		})
	}

	// Not its host: refused, nothing installed
	if code, out, _ := e.run("certificate", "set", "other.test", "--cert", certFile, "--key", keyFile); code == 0 || exists(installed) {
		t.Fatalf("certificate accepted for a host that is not registered, out:\n%s", out)
	}

	code, out, _ := e.run("certificate", "set", "app.test", "--cert", certFile, "--key", keyFile)
	if code != 0 {
		t.Fatalf("code %d, out:\n%s", code, out)
	}
	if readFile(t, installed) != string(cert) {
		t.Error("certificate not installed")
	}
	if lines := e.dockerLines(); !slices.Contains(lines, "restart frankenphp-8.4") || !slices.Contains(lines, "restart franken-caddy-proxy") {
		t.Errorf("docker: %v", lines)
	}
	if _, out, _ := e.run("certificate"); !strings.Contains(out, "app.test") || !strings.Contains(out, "Test CA") {
		t.Errorf("list:\n%s", out)
	}

	// Every certificate made again: not this one
	if code, out, _ := e.run("restart", "--force-ssl"); code != 0 {
		t.Fatalf("code %d, out:\n%s", code, out)
	}
	if mkcertFor("app.test") || readFile(t, installed) != string(cert) {
		t.Errorf("mkcert replaced the certificate:\n%s", strings.Join(e.cmd.Lines(), "\n"))
	}

	// Back to mkcert
	if code, out, _ := e.run("certificate", "reset", "app.test"); code != 0 {
		t.Fatalf("code %d, out:\n%s", code, out)
	}
	if !mkcertFor("app.test") {
		t.Errorf("mkcert not asked for the certificate:\n%s", strings.Join(e.cmd.Lines(), "\n"))
	}
	if list, _ := e.store().Certificates(); len(list) != 0 {
		t.Errorf("certificates = %v", list)
	}

	// Removed with its own certificate: registered again, mkcert makes its
	if code, out, _ := e.run("certificate", "set", "app.test", "--cert", certFile, "--key", keyFile, "--copy"); code != 0 {
		t.Fatalf("code %d, out:\n%s", code, out)
	}
	if list, _ := e.store().Certificates(); len(list) != 1 || list[0].CertPath != "" {
		t.Fatalf("certificates = %v", list)
	}
	if code, out, _ := e.run("remove-host", "app.test"); code != 0 {
		t.Fatalf("code %d, out:\n%s", code, out)
	}
	if list, _ := e.store().Certificates(); len(list) != 0 {
		t.Errorf("certificates after removal = %v", list)
	}
}
