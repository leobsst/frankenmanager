package cli

import (
	"maps"
	"strings"
	"testing"

	"github.com/leobsst/frankenmanager/internal/core/vault/vaulttest"
)

// The key follows the data directory to another machine.
func TestEncryptionKeyTransfer(t *testing.T) {
	keys := vaulttest.Use(t)
	e := newEnv(t)
	e.writeEnv("REDIS_PASSWORD=redis-secret")
	code, key, errOut := e.run("encryption", "export-key")
	if code != 0 {
		t.Fatalf("export-key = %d\n%s%s", code, key, errOut)
	}
	// The first command also tells that it encrypted the passwords
	lines := strings.Split(strings.TrimSpace(key), "\n")
	key = lines[len(lines)-1]

	// Another machine: an empty keychain
	saved := maps.Clone(keys.Saved)
	clear(keys.Saved)
	keys.Restart()
	if code, out, _ := e.run("configuration", "get", "REDIS_PASSWORD"); code == 0 || strings.Contains(out, "redis-secret") {
		t.Errorf("get without the key = %d\n%s", code, out)
	}
	if code, out, _ := e.run("encryption", "status"); code == 0 || !strings.Contains(out, "REDIS_PASSWORD") {
		t.Errorf("status without the key = %d\n%s", code, out)
	}

	readKey := func(text string) Deps { return Deps{ReadPassword: func() (string, error) { return text, nil }} }
	if code, out, _ := e.runWith(readKey("bm90IHRoZSBrZXk="), "encryption", "import-key"); code == 0 || len(keys.Saved) != 0 {
		t.Errorf("another key accepted = %d\n%s", code, out)
	}
	if code, out, _ := e.runWith(readKey(key+"\n"), "encryption", "import-key"); code != 0 || len(keys.Saved) != len(saved) {
		t.Fatalf("import-key = %d\n%s", code, out)
	}
	if code, out, _ := e.run("configuration", "get", "REDIS_PASSWORD"); code != 0 || out != "redis-secret\n" {
		t.Errorf("get with the key = %d\n%s", code, out)
	}
}
