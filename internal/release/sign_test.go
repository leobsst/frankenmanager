package release

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leobsst/frankenmanager/internal/core/updater"
)

// The signature is the one the updater checks: base64 Ed25519 over the
// version and the exact bytes (updater.SignedRelease), with the public key
// in the format of releasePublicKey.
func TestSign(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	key := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	file := filepath.Join(t.TempDir(), "SHA256SUMS.txt")
	sums := []byte("abc  frankenmanager-linux-x86_64.tar.gz\n")
	if err := os.WriteFile(file, sums, 0o644); err != nil {
		t.Fatal(err)
	}
	wantPub := base64.StdEncoding.EncodeToString(pub)

	// A key that is not the updater's: nothing written
	_, other, _ := ed25519.GenerateKey(nil)
	if _, err := Sign(file, "1.2.3", key, base64.StdEncoding.EncodeToString(other.Public().(ed25519.PublicKey))); err == nil {
		t.Error("signed with a key the updater does not hold")
	}
	if _, err := os.Stat(file + ".sig"); err == nil {
		t.Error(".sig written for a mismatched key")
	}

	got, err := Sign(file, "1.2.3", key, wantPub)
	if err != nil || got != wantPub {
		t.Fatalf("Sign = %q, %v", got, err)
	}
	data, err := os.ReadFile(file + ".sig")
	if err != nil {
		t.Fatal(err)
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(data)))
	if err != nil || !ed25519.Verify(pub, updater.SignedRelease("1.2.3", sums), sig) {
		t.Errorf("signature does not verify: %q", data)
	}
	if ed25519.Verify(pub, updater.SignedRelease("1.2.4", sums), sig) || ed25519.Verify(pub, sums, sig) {
		t.Error("signature verifies without its version")
	}

	// The version as the updater reads it from the tag: no "v", nothing
	// that could change the signed text around it
	for _, v := range []string{"", "v1.2.3", "1.2", "1.2.3\nx", "1.2.3 "} {
		if _, err := Sign(file, v, key, wantPub); err == nil {
			t.Errorf("signed for version %q", v)
		}
	}

	if _, err := Sign(file, "1.2.3", []byte("not a key"), ""); err == nil {
		t.Error("accepted a key that is not PEM")
	}
}
