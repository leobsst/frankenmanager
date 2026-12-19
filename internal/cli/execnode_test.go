package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leobsst/frankenmanager/internal/core/docker"
	"github.com/leobsst/frankenmanager/internal/core/node"
	"github.com/leobsst/frankenmanager/internal/core/store"
)

// The commands of Node.js run in its image, at the version of the project;
// the others, or those given a PHP version, in the PHP image.
func TestExecNode(t *testing.T) {
	for name, tc := range map[string]struct {
		args []string
		want string // end of the docker run line
	}{
		"tool":             {[]string{"npm", "ci"}, " custom-node:22 npm ci"},
		"shell":            {[]string{"CI=1 npm ci && npm test"}, " custom-node:22 sh -c CI=1 npm ci && npm test"},
		"given version":    {[]string{"node@20", "node", "-v"}, " custom-node:20 node -v"},
		"any command":      {[]string{"node@20", "env"}, " custom-node:20 sh -c env"},
		"PHP command":      {[]string{"php", "node"}, " custom-frankenphp:8.4 php node"},
		"given PHP target": {[]string{"php@8.4", "npm", "ci"}, " custom-frankenphp:8.4 npm ci"},
	} {
		t.Run(name, func(t *testing.T) {
			e, ran := execEnv(t, 0)
			e.initEnv("DEFAULT_PHP_VERSION=8.4\n")
			home := t.TempDir()
			t.Setenv("HOME", home)        // Unix
			t.Setenv("USERPROFILE", home) // Windows
			writeFile(t, filepath.Join(home, ".npmrc"), "")
			projects := e.projects()
			if err := e.store().SetSetting(store.SettingProjectPath, projects); err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(projects, "app", ".nvmrc"), "22")
			t.Chdir(filepath.Join(projects, "app"))

			code, out, errOut := e.run(append([]string{"exec"}, tc.args...)...)
			got := strings.Join(*ran, " ")
			if code != 0 || out != "" || !strings.HasSuffix(got, tc.want) {
				t.Fatalf("code %d, out %q, err %q, docker run: %s", code, out, errOut, got)
			}
			isNode := strings.Contains(tc.want, "custom-node")
			for _, part := range []string{
				" --init ", " HOME=" + node.Home + " ",
				filepath.Join(e.dir, "node", "home") + ":" + node.Home + " ",
				filepath.Join(home, ".npmrc") + ":" + node.Home + "/.npmrc:ro ",
			} {
				if strings.Contains(got, part) != isNode {
					t.Errorf("%q in %s: want %v", part, got, isNode)
				}
			}
		})
	}
}

// A failed build stops there, and is not mistaken for the command's result.
func TestExecNodeErrors(t *testing.T) {
	e, ran := execEnv(t, 0)
	t.Setenv("HOME", t.TempDir())
	if code, out, _ := e.run("exec", "node@16", "npm", "ci"); code != 1 || !strings.Contains(out, "Unsupported Node.js version '16'") {
		t.Errorf("code %d, out %q", code, out)
	}
	e.docker.handle = func(args []string) docker.Result {
		if args[0] == "build" {
			return docker.Result{ExitCode: 1, Stderr: []byte("no network")}
		}
		return docker.Result{}
	}
	code, out, errOut := e.run("exec", "node@22", "npm", "ci")
	if code != 1 || !strings.Contains(out, "no network") || !strings.Contains(errOut, "Building the Node.js 22 image") {
		t.Errorf("code %d, out %q, err %q", code, out, errOut)
	}
	if len(*ran) != 0 {
		t.Errorf("docker run = %v", *ran)
	}
	dockerfile, err := os.ReadFile(filepath.Join(e.dir, "node", "image-22", "Dockerfile"))
	if err != nil || !strings.Contains(string(dockerfile), "FROM node:22-") {
		t.Errorf("Dockerfile %q, %v", dockerfile, err)
	}
}
