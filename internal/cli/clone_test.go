package cli

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/leobsst/frankenmanager/internal/command"
	"github.com/leobsst/frankenmanager/internal/core/docker"
	"github.com/leobsst/frankenmanager/internal/core/store"
	"github.com/leobsst/frankenmanager/internal/core/vault/vaulttest"
)

// cloneTestEnv is a started server whose app.test is a Laravel project in a
// real Git repository (local: no remote is ever reached).
func cloneTestEnv(t *testing.T) (*testEnv, func(dir string, args ...string) string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	e := startedEnv(t)
	e.docker.ps += "\n" + `{"Names":"franken_mariadb","State":"running","Status":"Up 2 minutes (healthy)"}`
	// Neither the configuration nor the hooks of the machine
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, who := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+who+"_NAME", "Test")
		t.Setenv("GIT_"+who+"_EMAIL", "test@example.test")
	}
	e.cmd.Paths["git"] = "git"
	fake := e.cmd.Handle
	e.cmd.Handle = func(c command.Cmd) (command.Result, error) {
		if c.Name == "git" {
			return command.Exec{}.Run(context.Background(), c)
		}
		return fake(c)
	}
	git := func(dir string, args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}

	app := filepath.Join(e.projects(), "app")
	writeFile(t, filepath.Join(app, "public", "index.php"), "<?php")
	writeFile(t, filepath.Join(app, "artisan"), "<?php")
	writeFile(t, filepath.Join(app, "composer.json"), "{}")
	writeFile(t, filepath.Join(app, ".gitignore"), ".env\n/vendor\n/uploads\n")
	writeFile(t, e.site("8.4", "app"), "http://app.test {\n\troot * /{$CUSTOM_PATH}/app/public/\n}\n")
	git(app, "init", "-q", "-b", "main")
	git(app, "add", ".")
	git(app, "commit", "-q", "-m", "init")
	writeFile(t, filepath.Join(app, ".env"), "APP_URL=https://app.test\nDB_CONNECTION=mariadb\nDB_DATABASE=app\nDB_USERNAME=root\n")
	writeFile(t, filepath.Join(app, "vendor", "autoload.php"), "<?php")
	writeFile(t, filepath.Join(app, "uploads", "a.txt"), "a")
	return e, git
}

// queries returns the SQL run on the database servers.
func (e *testEnv) queries() string {
	var out []string
	for _, env := range e.docker.envs {
		if sql := env["FM_SQL"]; sql != "" {
			out = append(out, sql)
		}
	}
	return strings.Join(out, "\n")
}

func TestClone(t *testing.T) {
	e, git := cloneTestEnv(t)
	e.docker.handle = nil // the images are built
	var installed []string
	e.interactive = func(_ context.Context, _ string, args []string) (int, error) {
		installed = args
		return 0, nil
	}
	code, out, _ := e.run("clone", "add", "app.test", "feature-x")
	if code != 0 {
		t.Fatalf("code %d, out:\n%s", code, out)
	}

	// The tracked files and its own .env, not what Git ignores
	app, dir := filepath.Join(e.projects(), "app"), filepath.Join(e.projects(), "app-feature-x")
	if !exists(filepath.Join(dir, "public", "index.php")) || exists(filepath.Join(dir, "uploads")) {
		t.Error("not the tracked files")
	}
	if branch := git(dir, "branch", "--show-current"); branch != "feature-x" {
		t.Errorf("branch %s", branch)
	}
	mustContain(t, readFile(t, filepath.Join(dir, ".env")), "APP_URL=https://app-feature-x.test\n", "DB_DATABASE=app_feature_x\n")
	mustContain(t, readFile(t, filepath.Join(app, ".env")), "APP_URL=https://app.test\n", "DB_DATABASE=app\n")
	mustContain(t, e.queries(), "CREATE DATABASE `app_feature_x`")
	if !slices.Equal(installed[len(installed)-3:], []string{"custom-frankenphp:8.4", "composer", "install"}) {
		t.Errorf("installed with %v", installed)
	}

	// Served like its source
	mustContain(t, readFile(t, e.site("8.4", "app-feature-x")), "/app-feature-x/public/")
	mustContain(t, readFile(t, e.hostsFile), "127.0.0.1\tapp-feature-x.test\n")
	if code, out, _ := e.run("clone", "list"); code != 0 || !strings.Contains(out, "app-feature-x.test") {
		t.Errorf("code %d, list:\n%s", code, out)
	}

	// Removed: its database on demand only, its branch never
	if code, out, _ := e.run("clone", "remove", "app-feature-x.test", "--yes", "--drop-database"); code != 0 {
		t.Fatalf("code %d, out:\n%s", code, out)
	}
	if exists(dir) || strings.Contains(readFile(t, e.hostsFile), "app-feature-x.test") {
		t.Error("the clone is still there")
	}
	mustContain(t, e.queries(), "DROP DATABASE `app_feature_x`")
	mustContain(t, git(app, "branch", "--list"), "feature-x", "main")
	if list, err := e.store().Clones(); err != nil || len(list) != 0 {
		t.Errorf("%v, %v", list, err)
	}
	if !exists(filepath.Join(app, "uploads", "a.txt")) {
		t.Error("the source lost files")
	}
}

// Work that is nowhere else is never deleted.
func TestCloneRemoveKeepsWork(t *testing.T) {
	e, git := cloneTestEnv(t)
	if code, out, _ := e.run("clone", "add", "app.test", "x", "--no-install"); code != 0 {
		t.Fatalf("code %d, out:\n%s", code, out)
	}
	dir := filepath.Join(e.projects(), "app-x")
	refused := func(reason string) {
		t.Helper()
		code, out, _ := e.run("clone", "remove", "app-x.test", "--yes")
		if code != 1 || !strings.Contains(out, reason) || !exists(dir) {
			t.Errorf("code %d, out:\n%s", code, out)
		}
		mustContain(t, readFile(t, e.hostsFile), "app-x.test")
	}
	writeFile(t, filepath.Join(dir, "new.php"), "<?php")
	refused("new.php")
	git(dir, "add", ".")
	refused("new.php")
	git(dir, "checkout", "-q", "--detach")
	git(dir, "commit", "-q", "-m", "work")
	refused("in no branch")

	git(dir, "switch", "-q", "-c", "kept")
	if code, out, _ := e.run("clone", "remove", "app-x.test", "--yes"); code != 0 || exists(dir) {
		t.Fatalf("code %d, out:\n%s", code, out)
	}
	if strings.Contains(e.queries(), "DROP DATABASE") {
		t.Error("database deleted without --drop-database")
	}
}

// A clone that fails leaves nothing, whatever the step.
func TestCloneFailure(t *testing.T) {
	reasons := map[string]string{"database": "denied", "host": "no certificate"}
	for name, fail := range map[string]func(e *testEnv){
		"database": func(e *testEnv) {
			e.docker.handle = func(args []string) docker.Result {
				if sql := e.docker.envs[len(e.docker.envs)-1]["FM_SQL"]; strings.HasPrefix(sql, "CREATE") {
					return docker.Result{ExitCode: 1, Stderr: []byte("denied")}
				}
				return docker.Result{}
			}
		},
		"host": func(e *testEnv) {
			fake := e.cmd.Handle
			e.cmd.Handle = func(c command.Cmd) (command.Result, error) {
				if strings.Contains(c.String(), "app-x.test") && c.Name != "git" {
					return command.Result{ExitCode: 1, Stderr: []byte("no certificate")}, nil
				}
				return fake(c)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			e, git := cloneTestEnv(t)
			fail(e)
			if code, out, _ := e.run("clone", "add", "app.test", "x", "--no-install"); code != 1 || !strings.Contains(out, reasons[name]) {
				t.Fatalf("code %d, out:\n%s", code, out)
			}
			app := filepath.Join(e.projects(), "app")
			if exists(filepath.Join(e.projects(), "app-x")) {
				t.Error("the directory is left")
			}
			if branches := git(app, "branch", "--format=%(refname:short)"); branches != "main" {
				t.Errorf("branches left: %s", branches)
			}
			if list, _ := e.store().Clones(); len(list) != 0 {
				t.Errorf("record left: %v", list)
			}
			if name == "host" {
				mustContain(t, e.queries(), "DROP DATABASE `app_x`")
			}
		})
	}
}

// An existing branch is checked out, and stays when the clone fails.
func TestCloneBranch(t *testing.T) {
	e, git := cloneTestEnv(t)
	app := filepath.Join(e.projects(), "app")
	git(app, "branch", "feature/y")
	if code, out, _ := e.run("clone", "add", "app.test", "y", "--branch", "main", "--no-install"); code != 1 {
		t.Errorf("a branch checked out twice: code %d, out:\n%s", code, out)
	}
	mustContain(t, git(app, "branch", "--list"), "main", "feature/y")
	if code, out, _ := e.run("clone", "add", "app.test", "y", "--branch", "feature/y", "--no-install"); code != 0 {
		t.Fatalf("code %d, out:\n%s", code, out)
	}
	if got := git(filepath.Join(e.projects(), "app-y"), "branch", "--show-current"); got != "feature/y" {
		t.Errorf("branch %s", got)
	}
}

func TestCloneRefusals(t *testing.T) {
	e, _ := cloneTestEnv(t)
	s := e.store()
	if err := s.AddProxies([]string{"proxy.test"}, "127.0.0.1:9000"); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveClone(store.Clone{Host: "app-taken.test"}); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"proxy.test", "x"}, {"ghost.test", "x"}, {"app.test", "../x"}, {"app.test", "taken"},
		{"app.test", "x", "--host", "proxy.test"}, {"app.test", "x", "--from", "nowhere"},
	} {
		if code, out, _ := e.run(append([]string{"clone", "add"}, args...)...); code != 1 {
			t.Errorf("%v: code %d, out:\n%s", args, code, out)
		}
	}
	entries, err := os.ReadDir(e.projects())
	if err != nil || len(entries) != 1 {
		t.Errorf("%v, %v", entries, err)
	}
}

// chdir moves to dir, after a t.Chdir that goes back where the test started
// once it ends. t.Chdir keeps the directory it leaves open until then, and
// Windows does not delete an open directory: a clone could not be removed.
func chdir(t *testing.T, dir string) {
	t.Helper()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		t.Setenv("PWD", dir) // As t.Chdir does: os.Getwd answers with it
	}
}

// A clone has the secrets of its source, some replaced for it alone, and its
// .env file follows the template without losing what tells it from its source.
func TestCloneSecrets(t *testing.T) {
	vaulttest.Use(t)
	e, git := cloneTestEnv(t)
	app := filepath.Join(e.projects(), "app")
	writeFile(t, filepath.Join(app, ".env"), "APP_URL=https://app.test\nDB_CONNECTION=mariadb\nDB_DATABASE=app\nDB_USERNAME=root\n"+
		"SESSION_DOMAIN=.app.test\nAPP_KEY=source-key\nAPI_TOKEN=source-token\n")
	t.Chdir(app)
	e.mustRun("secrets", "import", "--yes")
	git(app, "add", ".env.fkm")
	git(app, "commit", "-q", "-m", "template")
	e.stdin = "newer-token"
	e.mustRun("secrets", "set", "API_TOKEN")

	// From the template: the newer token is not in the .env of the source yet
	e.mustRun("clone", "add", "app.test", "x", "--no-install")
	dir := filepath.Join(e.projects(), "app-x")
	mustContain(t, readFile(t, filepath.Join(dir, ".env")),
		"APP_URL=https://app-x.test\n", "DB_DATABASE=app_x\n", "APP_KEY=source-key\n", "API_TOKEN=newer-token\n")
	mustContain(t, e.queries(), "CREATE DATABASE `app_x`")

	chdir(t, dir)
	if out := e.mustRun("secrets", "pull"); !strings.Contains(out, "up to date") {
		t.Errorf("pull changes a new clone:\n%s", out)
	}
	if code, out, _ := e.run("secrets", "import", "--yes"); code == 0 {
		t.Errorf("the .env of a clone was imported:\n%s", out)
	}
	e.stdin = "clone-token"
	e.mustRun("secrets", "set", "API_TOKEN", "--clone")
	e.mustRun("secrets", "pull", "--yes")
	mustContain(t, readFile(t, filepath.Join(dir, ".env")), "APP_URL=https://app-x.test\n", "DB_DATABASE=app_x\n", "API_TOKEN=clone-token\n")

	// A clone of the clone has it too; the source does not
	e.mustRun("clone", "add", "app-x.test", "y", "--no-install")
	mustContain(t, readFile(t, filepath.Join(e.projects(), "app-x-y", ".env")),
		"APP_URL=https://app-x-y.test\n", "SESSION_DOMAIN=.app-x-y.test\n", "DB_DATABASE=app_x_y\n", "API_TOKEN=clone-token\n")
	chdir(t, filepath.Join(e.projects(), "app-x-y"))
	if out := e.mustRun("secrets", "pull"); !strings.Contains(out, "up to date") {
		t.Errorf("pull changes a new clone of a clone:\n%s", out)
	}
	chdir(t, app)
	if out := e.mustRun("secrets", "show", "API_TOKEN"); out != "newer-token\n" {
		t.Errorf("secret of the source %q", out)
	}

	// Removed with it, those of the others kept
	e.mustRun("clone", "remove", "app-x.test", "--yes")
	list, err := e.store().Secrets()
	if err != nil {
		t.Fatal(err)
	}
	var left []string
	for _, s := range list {
		left = append(left, s.Project+"/"+s.Name)
	}
	if want := []string{"app/API_TOKEN", "app/APP_KEY", "app@app-x-y.test/API_TOKEN"}; !slices.Equal(left, want) {
		t.Errorf("secrets left %v, want %v", left, want)
	}
}

// Without one of the secrets, the .env file of the source is copied.
func TestCloneSecretMissing(t *testing.T) {
	vaulttest.Use(t)
	e, git := cloneTestEnv(t)
	app := filepath.Join(e.projects(), "app")
	writeFile(t, filepath.Join(app, ".env.fkm"), "APP_URL=https://app.test\nAPP_KEY=fkm://app/APP_KEY\n")
	git(app, "add", ".env.fkm")
	git(app, "commit", "-q", "-m", "template")
	if out := e.mustRun("clone", "add", "app.test", "x", "--no-install"); !strings.Contains(out, "missing secrets: fkm://app/APP_KEY") {
		t.Errorf("not told:\n%s", out)
	}
	mustContain(t, readFile(t, filepath.Join(e.projects(), "app-x", ".env")), "APP_URL=https://app-x.test\n", "DB_DATABASE=app_x\n")
}
