package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/leobsst/frankenmanager/internal/command"
	"github.com/leobsst/frankenmanager/internal/core/vault/vaulttest"
)

// secretsTestEnv is a project with a .env file, Git answering git: nil is a
// repository that ignores it.
func secretsTestEnv(t *testing.T, git func(args []string) int) (e *testEnv, dir string) {
	t.Helper()
	vaulttest.Use(t)
	e = newEnv(t)
	dir = filepath.Join(e.root, "My Blog")
	writeFile(t, filepath.Join(dir, ".git", "HEAD"), "")
	writeFile(t, filepath.Join(dir, ".env"), "APP_NAME=Blog\nAPP_KEY=first-secret\n")
	t.Chdir(dir)
	handle := e.cmd.Handle
	e.cmd.Handle = func(c command.Cmd) (command.Result, error) {
		if c.Name != "git" {
			return handle(c)
		}
		if git != nil {
			return command.Result{ExitCode: git(c.Args[2:])}, nil
		}
		if c.Args[2] == "ls-files" {
			return command.Result{ExitCode: 1}, nil
		}
		return command.Result{}, nil
	}
	return e, dir
}

func (e *testEnv) mustRun(args ...string) string {
	e.t.Helper()
	code, out, errOut := e.run(args...)
	if code != 0 {
		e.t.Fatalf("%v = %d\n%s%s", args, code, out, errOut)
	}
	return out
}

func TestSecretsImportPull(t *testing.T) {
	e, dir := secretsTestEnv(t, nil)
	envFile := filepath.Join(dir, ".env")
	if out := e.mustRun("secrets", "import", "--yes"); strings.Contains(out, "first-secret") {
		t.Errorf("value shown:\n%s", out)
	}
	if got := readFile(t, envFile+".fkm"); got != "APP_NAME=Blog\nAPP_KEY=fkm://my-blog/APP_KEY\n" {
		t.Errorf("template %q", got)
	}
	data, err := os.ReadFile(filepath.Join(e.dir, "db.sqlite"))
	if err != nil || bytes.Contains(data, []byte("first-secret")) {
		t.Errorf("secret in clear in db.sqlite, %v", err)
	}

	// Changed, on several lines, from a directory of the project
	writeFile(t, filepath.Join(dir, "src", "a"), "")
	t.Chdir(filepath.Join(dir, "src"))
	e.stdin = "line 1\nline 2\n"
	e.mustRun("secrets", "set", "APP_KEY")
	if out := e.mustRun("secrets", "show", "APP_KEY"); out != "line 1\nline 2\n" {
		t.Errorf("show = %q", out)
	}

	// Shown, and refused
	e.stdin = "n\n"
	code, out, _ := e.run("secrets", "pull")
	if code == 0 || !strings.Contains(out, "Changed: APP_KEY") || strings.Contains(out, "line 1") {
		t.Errorf("pull refused = %d\n%s", code, out)
	}
	if got := readFile(t, envFile); !strings.Contains(got, "first-secret") {
		t.Errorf("written all the same: %q", got)
	}
	e.mustRun("secrets", "pull", "--yes")
	if got := readFile(t, envFile); got != "APP_NAME=Blog\nAPP_KEY=\"line 1\\nline 2\"\n" {
		t.Errorf(".env %q", got)
	}
	if info, _ := os.Stat(envFile); runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", info.Mode())
	}

	e.mustRun("secrets", "remove", "APP_KEY", "--yes")
	before := readFile(t, envFile)
	if code, out, _ := e.run("secrets", "pull", "--yes"); code == 0 || !strings.Contains(out, "secrets set APP_KEY --project my-blog") {
		t.Errorf("pull without the secret = %d\n%s", code, out)
	}
	if readFile(t, envFile) != before {
		t.Error(".env changed although a secret is missing")
	}
}

func TestSecretsPullTracked(t *testing.T) {
	e, dir := secretsTestEnv(t, func([]string) int { return 0 }) // tracked
	writeFile(t, filepath.Join(dir, ".env.fkm"), "APP_NAME=Other\n")
	if code, out, _ := e.run("secrets", "pull", "--yes"); code == 0 || !strings.Contains(out, "Git tracks") {
		t.Errorf("pull = %d\n%s", code, out)
	}
	if got := readFile(t, filepath.Join(dir, ".env")); !strings.Contains(got, "APP_NAME=Blog") {
		t.Errorf("a tracked file was written: %q", got)
	}
}

// Putting the configuration back in clear for an earlier release leaves the
// secrets of the projects encrypted, and refuses new ones.
func TestSecretsStayEncrypted(t *testing.T) {
	e, _ := secretsTestEnv(t, nil)
	e.mustRun("secrets", "import", "--yes")
	e.mustRun("encryption", "decrypt")
	if data, _ := os.ReadFile(filepath.Join(e.dir, "db.sqlite")); bytes.Contains(data, []byte("first-secret")) {
		t.Error("the secret of a project was decrypted")
	}
	if out := e.mustRun("secrets", "show", "APP_KEY"); out != "first-secret\n" {
		t.Errorf("show = %q", out)
	}
	e.stdin = "other-secret"
	if code, out, _ := e.run("secrets", "set", "APP_KEY"); code == 0 {
		t.Errorf("stored while the encryption is off\n%s", out)
	}
}
