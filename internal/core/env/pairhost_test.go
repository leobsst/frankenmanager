package env

import "testing"

func TestValidatePairHost(t *testing.T) {
	for _, ok := range []string{"frankenmanager.dev", "pair.example.org", "Pair.Example.ORG", "a-b.example.co"} {
		if err := validatePairHost(ok); err != nil {
			t.Errorf("validatePairHost(%q) = %v, want it accepted", ok, err)
		}
	}
	for _, bad := range []string{"", "localhost", "https://frankenmanager.dev", "frankenmanager.dev:443", "frankenmanager.dev/pair", "-a.example.org", "a..org", "192.168.1.1"} {
		if err := validatePairHost(bad); err == nil {
			t.Errorf("validatePairHost(%q) accepted", bad)
		}
	}
}
