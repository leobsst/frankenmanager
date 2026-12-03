package release

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"regexp"

	"github.com/leobsst/frankenmanager/internal/core/updater"
)

// Sign writes <file>.sig: the base64 Ed25519 signature of
// updater.SignedRelease(version, the exact bytes of file), file being
// SHA256SUMS.txt, which the updater verifies with its releasePublicKey for
// the version the release is published as. pemKey is a PKCS#8 PEM Ed25519 private key (openssl
// genpkey -algorithm ed25519). When wantPublicKey (base64 of the raw
// 32-byte public key) is set and is not the key's, nothing is written:
// updaters holding it would refuse the release. Sign returns the key's
// public key, in the format of wantPublicKey.
func Sign(file, version string, pemKey []byte, wantPublicKey string) (string, error) {
	if !validVersion(version) {
		return "", fmt.Errorf("invalid release version %q: expected X.Y.Z or X.Y.Z-suffix, without the v", version)
	}
	block, _ := pem.Decode(pemKey)
	if block == nil || block.Type != "PRIVATE KEY" {
		return "", errors.New("the signing key is not a PKCS#8 PEM private key (-----BEGIN PRIVATE KEY-----)")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return "", fmt.Errorf("signing key: %w", err)
	}
	key, ok := parsed.(ed25519.PrivateKey)
	if !ok {
		return "", fmt.Errorf("the signing key is a %T, not an Ed25519 key", parsed)
	}
	pub := base64.StdEncoding.EncodeToString(key.Public().(ed25519.PublicKey))
	if wantPublicKey != "" && pub != wantPublicKey {
		return "", fmt.Errorf("the signing key does not match the updater's release public key (its public key is %s)", pub)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(key, updater.SignedRelease(version, data)))
	return pub, os.WriteFile(file+".sig", []byte(sig+"\n"), 0o644)
}

// versionPattern is the release version as release.yml checks it.
var versionPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$`)

// validVersion reports whether version is a release version, without its
// "v": the updater compares the signature with the tag stripped of it.
func validVersion(version string) bool { return versionPattern.MatchString(version) }
