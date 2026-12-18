package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/leobsst/frankenmanager/internal/core/docker"
	"github.com/leobsst/frankenmanager/internal/core/store"
)

// nodeEnv is a started server with a Nuxt project in front/, its image built.
func nodeEnv(t *testing.T) *testEnv {
	t.Helper()
	e := startedEnv(t)
	t.Setenv("HOME", t.TempDir())
	writeFile(t, filepath.Join(e.projects(), "front", "package.json"), `{"scripts":{"dev":"nuxt dev"},"engines":{"node":"^22"}}`)
	return e
}

// An app is served as a proxy host to a port of its own, by a container that
// leaves with it.
func TestNodeApp(t *testing.T) {
	e := nodeEnv(t)
	code, out, _ := e.run("add-host", "front.test", "--node")
	if code != 0 {
		t.Fatalf("code %d, out:\n%s", code, out)
	}
	app, ok, err := e.store().NodeApp("front.test")
	want := store.NodeApp{Domain: "front.test", Directory: "front", Version: "22", Command: "npm run dev", Port: app.Port}
	if err != nil || !ok || app != want || app.Port < 13000 {
		t.Fatalf("app %+v, %v, %v", app, ok, err)
	}
	compose, main := filepath.Join(e.dir, "docker-compose-generated.yml"), filepath.Join(e.dir, "caddy", "Caddyfile")
	mustContain(t, readFile(t, compose), "    container_name: franken-node-front.test\n    image: custom-node:22\n", "container_name: frankenphp-8.4\n")
	mustContain(t, readFile(t, main), "front.test {")
	mustContain(t, readFile(t, e.hostsFile), "127.0.0.1\tfront.test\n")
	if code, out, _ := e.run("list"); code != 0 || !strings.Contains(out, "npm run dev") || strings.Contains(out, "Proxy Hosts") {
		t.Errorf("code %d, list:\n%s", code, out)
	}

	// Only what is given changes
	if code, out, _ := e.run("set-node", "front.test", "--node-version", "24", "--port", "14000"); code != 0 {
		t.Fatalf("code %d, out:\n%s", code, out)
	}
	want.Version, want.Port = "24", 14000
	if app, _, _ := e.store().NodeApp("front.test"); app != want {
		t.Errorf("app %+v", app)
	}
	mustContain(t, readFile(t, main), "127.0.0.1:14000")

	if code, out, _ := e.run("remove-host", "front.test"); code != 0 {
		t.Fatalf("code %d, out:\n%s", code, out)
	}
	if !slices.Contains(e.dockerLines(), "rm -f franken-node-front.test") || strings.Contains(readFile(t, compose), "front.test") {
		t.Errorf("app still there, docker: %v", e.dockerLines())
	}
	if apps, _ := e.store().NodeApps(); len(apps) != 0 {
		t.Errorf("apps %v", apps)
	}
}

// A container that does not start leaves the hosts, or the app, as they were.
func TestNodeAppFailure(t *testing.T) {
	e := nodeEnv(t)
	handle := e.docker.handle
	e.docker.handle = func(args []string) docker.Result {
		if slices.Contains(args, "up") {
			return docker.Result{ExitCode: 1, Stderr: []byte("no space left")}
		}
		return handle(args)
	}
	code, out, _ := e.run("add-host", "front.test", "--node")
	if code != 1 || !strings.Contains(out, "The Node.js app was not added.") {
		t.Errorf("code %d, out:\n%s", code, out)
	}
	if proxies, _ := e.store().Proxies(); len(proxies) != 0 || strings.Contains(readFile(t, e.hostsFile), "front.test") ||
		strings.Contains(readFile(t, filepath.Join(e.dir, "docker-compose-generated.yml")), "front.test") {
		t.Errorf("front.test is still there, proxies %v", proxies)
	}

	app := store.NodeApp{Domain: "front.test", Directory: "front", Version: "22", Command: "npm run dev", Port: 13000}
	if err := e.store().SaveNodeApp(app, "127.0.0.1:13000"); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := e.run("set-node", "front.test", "--node-version", "24"); code != 1 {
		t.Errorf("code %d", code)
	}
	if got, _, _ := e.store().NodeApp("front.test"); got != app {
		t.Errorf("app %+v", got)
	}
}

func TestNodeAppErrors(t *testing.T) {
	e := nodeEnv(t)
	if err := e.store().AddProxies([]string{"vite.test"}, "http://127.0.0.1:5173"); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(e.projects(), "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		args []string
		code int
		want string
	}{
		"no project":     {[]string{"ghost.test", "--node"}, 1, "Project directory does not exist"},
		"no command":     {[]string{"empty.test", "--node"}, 1, "give the command that starts the app"},
		"version":        {[]string{"front.test", "--node", "--node-version", "16"}, 1, "Unsupported Node.js version '16'"},
		"taken port":     {[]string{"front.test", "--node", "--port", "5173"}, 1, "Port 5173 is the one of 'vite.test'."},
		"outside root":   {[]string{"front.test", "--node", "--root", "../front"}, 1, "Invalid root"},
		"several":        {[]string{"front.test other.test", "--node"}, 1, "one domain"},
		"without --node": {[]string{"front.test", "--command", "npm start"}, ExitUsage, "requires '--node'"},
		"with PHP":       {[]string{"front.test", "--node", "--php", "8.4"}, ExitUsage, "cannot be used with '--node'"},
	} {
		code, out, errOut := e.run(append([]string{"add-host"}, tc.args...)...)
		if code != tc.code || !strings.Contains(out+errOut, tc.want) {
			t.Errorf("%s: code %d, out %q, err %q", name, code, out, errOut)
		}
	}
	if apps, _ := e.store().NodeApps(); len(apps) != 0 {
		t.Errorf("apps %v", apps)
	}
}

// exec in the project of an app, or for its domain, runs its version of
// Node.js: the one its native modules are built for.
func TestExecNodeApp(t *testing.T) {
	e, ran := execEnv(t, 0)
	t.Setenv("HOME", t.TempDir())
	projects := e.projects()
	s := e.store()
	if err := s.SetSetting(store.SettingProjectPath, projects); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveNodeApp(store.NodeApp{Domain: "front.test", Directory: "front", Version: "20", Command: "npm start", Port: 13000}, "127.0.0.1:13000"); err != nil {
		t.Fatal(err)
	}
	if err := s.AddAliases([]string{"alt.test"}, "front.test"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(projects, "front", "package.json"), `{"engines":{"node":">=18"}}`)
	t.Chdir(filepath.Join(projects, "front"))
	for _, args := range [][]string{{"npm", "ci"}, {"front.test", "npm", "ci"}, {"alt.test", "npm", "ci"}} {
		code, out, errOut := e.run(append([]string{"exec"}, args...)...)
		if got := strings.Join(*ran, " "); code != 0 || !strings.HasSuffix(got, " custom-node:20 npm ci") {
			t.Errorf("%v: code %d, out %q, err %q, docker run: %s", args, code, out, errOut, got)
		}
	}
}
