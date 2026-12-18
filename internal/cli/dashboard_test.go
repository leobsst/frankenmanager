package cli

import (
	"slices"
	"strings"
	"testing"
)

// DASHBOARD_ENABLED=false takes the names of the dashboard away at once, the
// ones of the sites staying, and the dashboard command tells how to turn it
// back on.
func TestDashboardTurnedOff(t *testing.T) {
	e := newEnv(t)
	e.initEnv("")
	e.docker.ps = running
	writeFile(t, e.hostsFile, "127.0.0.1\tlocalhost\n127.0.0.1\tapp.test\n127.0.0.1\tfrankenmanager.test\n127.0.0.1\tfkm.test\n")

	if code, out, errOut := e.run("configuration", "set", "DASHBOARD_ENABLED", "false"); code != 0 {
		t.Fatalf("code %d, out %q, err %q", code, out, errOut)
	}
	hosts := readFile(t, e.hostsFile)
	if strings.Contains(hosts, "frankenmanager.test") || strings.Contains(hosts, "fkm.test") || !strings.Contains(hosts, "app.test") {
		t.Errorf("hosts file:\n%s", hosts)
	}
	if !slices.ContainsFunc(e.dockerLines(), func(l string) bool {
		return strings.Contains(l, "franken-caddy-proxy") && strings.HasPrefix(l, "restart")
	}) {
		t.Errorf("reverse proxy not restarted: %v", e.dockerLines())
	}
	code, out, errOut := e.run("dashboard", "--print")
	if code != 1 || !strings.Contains(out+errOut, "configuration set DASHBOARD_ENABLED true") {
		t.Errorf("code %d, out %q, err %q", code, out, errOut)
	}
}

// The reason of a failed update is its first error, in either language.
func TestUpdateFailure(t *testing.T) {
	for out, want := range map[string]string{
		"-- Checking for updates...\nERROR: Download failed\n-- Restarting the server...\n": "Download failed",
		"-- Checking for updates...\nsudo: no tty\n":                                        "sudo: no tty",
		"": "The update failed.",
	} {
		if got := updateFailure(out); got != want {
			t.Errorf("%q: %q, want %q", out, got, want)
		}
	}
}
