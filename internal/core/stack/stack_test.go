package stack

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/leobsst/frankenmanager/internal/core/compose"
	"github.com/leobsst/frankenmanager/internal/core/docker"
	"github.com/leobsst/frankenmanager/internal/core/env"
	"github.com/leobsst/frankenmanager/internal/core/store"
)

func newEnv(content string) *env.Env {
	return env.FromMap(env.Parse(content))
}

// fakeRunner records the docker calls; Docker is never reached.
type fakeRunner struct {
	args [][]string
	envs []map[string]string
}

func (f *fakeRunner) Run(_ context.Context, _ string, env map[string]string, args ...string) (docker.Result, error) {
	f.args = append(f.args, args)
	f.envs = append(f.envs, env)
	if args[0] == "image" {
		return docker.Result{ExitCode: 1}, nil // no image yet
	}
	return docker.Result{}, nil
}

type memLog struct{ lines []string }

func (l *memLog) Info(msg string)    { l.lines = append(l.lines, "info: "+msg) }
func (l *memLog) Warning(msg string) { l.lines = append(l.lines, "warning: "+msg) }

func newStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestProjectPath(t *testing.T) {
	s := newStore(t)
	for _, tc := range []struct{ env, setting, want string }{
		{"DEFAULT_PROJECT_PATH=\n", "", ""},
		{"DEFAULT_PROJECT_PATH=/default\n", "", "/default"},
		{"DEFAULT_PROJECT_PATH=/default\n", "/stored", "/stored"},
	} {
		if tc.setting != "" {
			if err := s.SetSetting(store.SettingProjectPath, tc.setting); err != nil {
				t.Fatal(err)
			}
		}
		got, err := ProjectPath(newEnv(tc.env), s)
		if err != nil || got != tc.want {
			t.Errorf("ProjectPath = %q, %v; want %q", got, err, tc.want)
		}
	}
}

func TestComposeOptionsFromEnv(t *testing.T) {
	e := newEnv("APP_ENV=production\nDB_ENGINES=postgresql\nREDIS_ENABLED=true\nSOKETI_ENABLED=true\nPGADMIN_ENABLED=false\n")
	got := ComposeOptions(e, []string{"8.4"}, false)
	want := compose.Options{PHPVersions: []string{"8.4"}, Production: true, DBEngines: []string{"postgresql"},
		Redis: true, Websocket: true}
	if !slices.Equal(got.DBEngines, want.DBEngines) || got.Production != want.Production ||
		got.Redis != want.Redis || got.Websocket != want.Websocket ||
		!got.PHPMyAdmin || got.PGAdmin || // PMA_ENABLED is on by default
		!slices.Equal(got.PHPVersions, want.PHPVersions) {
		t.Errorf("got %+v", got)
	}
}

func TestComposeUpWritesFileThenStarts(t *testing.T) {
	dir := t.TempDir()
	e := newEnv("UID=501\nGID=20\nMARIADB_ROOT_PASSWORD=secret\n")
	r := &fakeRunner{}
	d := &docker.Manager{Dir: dir, Runner: r, Log: &memLog{}}

	if err := ComposeUp(context.Background(), d, e, newStore(t), []string{"8.3"}, "/Users/me/Sites"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, compose.FileName))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != compose.Build(compose.Options{PHPVersions: []string{"8.3"}, PHPMyAdmin: true, PGAdmin: true}) {
		t.Error("compose file differs from compose.Build")
	}
	if len(r.args) != 1 || !slices.Contains(r.args[0], "--remove-orphans") {
		t.Fatalf("calls = %v", r.args)
	}
	if v := r.envs[0]; v["CUSTOM_PATH"] != "/Users/me/Sites" || v["UID"] != "501" || v["PWD"] != dir {
		t.Errorf("compose env = %v", v)
	}
}

func TestComposeUpMissingUID(t *testing.T) {
	dir := t.TempDir()
	r := &fakeRunner{}
	d := &docker.Manager{Dir: dir, Runner: r, Log: &memLog{}}
	if err := ComposeUp(context.Background(), d, newEnv(""), newStore(t), nil, ""); err == nil || len(r.args) != 0 {
		t.Errorf("err=%v calls=%v", err, r.args)
	}
}

func TestBuildImagesFromEnv(t *testing.T) {
	dir := t.TempDir()
	e := newEnv("WWWGROUP=20\nEXTRA_APT_PACKAGES=vim\nEXTRA_APK_PACKAGES_84=git\n" +
		"EXTRA_COMPOSER_PACKAGES=laravel/installer\nINSTALL_PDFTK=true\n")
	r := &fakeRunner{}
	log := &memLog{}
	d := &docker.Manager{Dir: dir, Runner: r, Log: log}

	if err := BuildImages(context.Background(), d, e, log, "/sites", []string{"8.4", "8.2"}, false); err != nil {
		t.Fatal(err)
	}
	var builds []string
	for _, a := range r.args {
		if a[0] == "build" {
			builds = append(builds, strings.Join(a, " "))
		}
	}
	if len(builds) != 2 || !strings.Contains(builds[0], "PHP_IMAGE_TAG=1-php8.2-alpine") {
		t.Fatalf("builds = %v", builds)
	}
	for _, arg := range []string{"WWWGROUP=20", "EXTRA_SYSTEM_PACKAGES=git", "EXTRA_COMPOSER_PACKAGES=laravel/installer",
		"INSTALL_PDFTK=true", "CUSTOM_PATH=/sites"} {
		if !strings.Contains(builds[1], "--build-arg "+arg) {
			t.Errorf("8.4 build misses %s: %s", arg, builds[1])
		}
	}
	if strings.Contains(builds[0], "EXTRA_SYSTEM_PACKAGES") {
		t.Errorf("8.2 build has system packages: %s", builds[0])
	}
	warning := "warning: EXTRA_APT_PACKAGES is ignored on Alpine images: use EXTRA_APK_PACKAGES, " +
		"or set PHP_IMAGE_DISTRO=trixie."
	if log.lines[0] != warning {
		t.Errorf("log = %v", log.lines)
	}

	bad := newEnv("PHP_IMAGE_DISTRO=debian\n")
	if _, err := BuildImage(context.Background(), d, bad, log, "", "8.3", false); err == nil {
		t.Error("no error for an unsupported distro")
	}
}

// The files the reverse proxy wrote as root are given back to the user by
// a container only when there are some, on Linux and in development: a
// start otherwise runs nothing more.
func TestOwnProxyFiles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no file owners on Windows")
	}
	prev := goos
	goos = "linux"
	t.Cleanup(func() { goos = prev })

	dir := t.TempDir()
	for _, name := range []string{"data", "log"} {
		if err := os.MkdirAll(filepath.Join(dir, "caddy", name, "caddy"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mine, other := strconv.Itoa(os.Getuid()), strconv.Itoa(os.Getuid()+1)
	run := func(content string) [][]string {
		t.Helper()
		r := &fakeRunner{}
		d := &docker.Manager{Dir: dir, Runner: r, Log: &memLog{}}
		if err := OwnProxyFiles(context.Background(), d, newEnv(content)); err != nil {
			t.Fatal(err)
		}
		return r.args
	}

	if calls := run("UID=" + mine + "\nGID=20\n"); len(calls) != 0 {
		t.Errorf("files of the user: %v", calls)
	}
	if calls := run("UID=" + other + "\nGID=20\nAPP_ENV=prod\n"); len(calls) != 0 {
		t.Errorf("production, where the proxy stays root: %v", calls)
	}
	calls := run("UID=" + other + "\nGID=20\n")
	if len(calls) != 1 {
		t.Fatalf("calls = %v", calls)
	}
	line := strings.Join(calls[0], " ")
	for _, want := range []string{
		"run --rm --network none --user 0:0 --cap-drop ALL",
		"-v " + filepath.Join(dir, "caddy", "data") + ":/mnt/0",
		"-v " + filepath.Join(dir, "caddy", "log") + ":/mnt/1",
		compose.ProxyImage + " -Rh " + other + ":20 /mnt/0 /mnt/1",
	} {
		if !strings.Contains(line, want) {
			t.Errorf("missing %q in: %s", want, line)
		}
	}
}
