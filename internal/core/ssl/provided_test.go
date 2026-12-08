package ssl

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/leobsst/frankenmanager/internal/core/ssl/ssltest"
)

// A certificate of one's own is only accepted with its own key, for the
// host it is installed for, and while it is valid.
func TestCheck(t *testing.T) {
	now := time.Now()
	cert, key := ssltest.SelfSigned(t, now.Add(24*time.Hour), "app.test", "*.app.test")
	_, otherKey := ssltest.SelfSigned(t, now.Add(24*time.Hour), "app.test")
	expired, expiredKey := ssltest.SelfSigned(t, now.Add(-time.Hour), "app.test")

	info, err := Check(cert, key, "api.app.test", now)
	if err != nil || info.Issuer != "Test CA" || len(info.Names) != 2 || info.Expires.Before(now) {
		t.Fatalf("info = %+v, err = %v", info, err)
	}
	for name, tc := range map[string]struct {
		cert, key []byte
		host      string
	}{
		"key of another certificate": {cert, otherKey, "app.test"},
		"host not covered":           {cert, key, "other.test"},
		"expired":                    {expired, expiredKey, "app.test"},
		"not PEM":                    {[]byte("cert"), key, "app.test"},
		"too large":                  {append(cert, make([]byte, MaxPEMSize)...), key, "app.test"},
	} {
		if _, err := Check(tc.cert, tc.key, tc.host, now); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// mkcert never replaces a certificate of one's own, even when asked to
// make every certificate again; the others still come from it.
func TestGenerateAllKeepsProvidedCertificates(t *testing.T) {
	m, r, _, _ := setup(t)
	cert, key := ssltest.SelfSigned(t, time.Now().Add(24*time.Hour), "own.test")
	if _, err := m.Install("own.test", cert, key); err != nil {
		t.Fatal(err)
	}
	m.Provided = func() (map[string]Provided, error) { return map[string]Provided{"own.test": {}}, nil }

	if err := m.GenerateAll(context.Background(), []string{"own.test", "b.test"}, true, false); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(m.Dir, "own.test.pem")); string(got) != string(cert) {
		t.Error("the provided certificate was replaced")
	}
	lines := strings.Join(r.Lines(), "\n")
	if strings.Contains(lines, "own.test") || !strings.Contains(lines, "b.test") {
		t.Errorf("mkcert calls:\n%s", lines)
	}
}

// A certificate given by its files follows them: a renewed one is
// installed on the next GenerateAll, production included, and files that
// became unusable leave the installed certificate in place.
func TestGenerateAllReadsProvidedFilesAgain(t *testing.T) {
	m, _, _, _ := setup(t)
	src := t.TempDir()
	certPath, keyPath := filepath.Join(src, "fullchain.pem"), filepath.Join(src, "privkey.pem")
	write := func(cert, key []byte) {
		t.Helper()
		for path, data := range map[string][]byte{certPath: cert, keyPath: key} {
			if err := os.WriteFile(path, data, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	installed := func() string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(m.Dir, "own.test.pem"))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	m.Provided = func() (map[string]Provided, error) {
		return map[string]Provided{"own.test": {CertPath: certPath, KeyPath: keyPath}}, nil
	}

	first, firstKey := ssltest.SelfSigned(t, time.Now().Add(24*time.Hour), "own.test")
	write(first, firstKey)
	if _, err := m.InstallFiles("own.test", certPath, keyPath); err != nil {
		t.Fatal(err)
	}
	renewed, renewedKey := ssltest.SelfSigned(t, time.Now().Add(48*time.Hour), "own.test")
	write(renewed, renewedKey)
	if err := m.GenerateAll(context.Background(), []string{"own.test"}, false, true); err != nil {
		t.Fatal(err)
	}
	if installed() != string(renewed) {
		t.Error("the renewed certificate was not installed")
	}

	// The key of another certificate: nothing usable, the installed one stays
	write(first, renewedKey)
	if err := m.GenerateAll(context.Background(), []string{"own.test"}, false, true); err != nil {
		t.Fatal(err)
	}
	if installed() != string(renewed) {
		t.Error("unusable files replaced the installed certificate")
	}
}
