// Package docker drives Docker and Compose.
//
// Everything goes through the docker command: it honors the active Docker
// context like the user's shell, and docker compose is needed anyway.
package docker

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/leobsst/frankenmanager/internal/core/compose"
	"github.com/leobsst/frankenmanager/internal/core/phpversions"
	"github.com/leobsst/frankenmanager/internal/core/s3"
	"github.com/leobsst/frankenmanager/internal/core/soketi"
	"github.com/leobsst/frankenmanager/internal/i18n"
)

// BuildHashLabel is the image label holding the fingerprint of the inputs
// an image was built from.
const BuildHashLabel = "frankenmanager.build-hash"

// buildContextFiles are the files of the data directory the PHP image
// depends on, in fingerprint order.
var buildContextFiles = []string{"Dockerfile", "docker/entrypoint.sh"}

// Error is a Docker failure shown to the user.
type Error struct{ Msg string }

func (e *Error) Error() string { return e.Msg }

// Result is the outcome of a docker command.
type Result struct {
	Stdout, Stderr []byte
	ExitCode       int // -1 when the command could not run at all
}

// Runner runs the docker command. Tests replace it: they never reach Docker.
type Runner interface {
	// Run runs `docker <args>` in dir (the current directory when empty),
	// with env added to the process environment. err is set only when the
	// command could not run; a non-zero exit is reported in ExitCode.
	Run(ctx context.Context, dir string, env map[string]string, args ...string) (Result, error)
}

// Streamer is a Runner that can also run a command with its output shown
// live, on out, instead of captured.
type Streamer interface {
	// Stream runs `docker <args>` in dir with its stdout and stderr on out
	// and returns its exit code. err is set only when it could not run.
	Stream(ctx context.Context, dir string, out io.Writer, args ...string) (int, error)
}

// ExecRunner runs the real docker command.
type ExecRunner struct{}

// Stream implements Streamer. When out is the terminal, docker sees it and
// shows its interactive progress.
func (ExecRunner) Stream(ctx context.Context, dir string, out io.Writer, args ...string) (int, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = out, out
	err := cmd.Run()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), nil
	}
	if err != nil {
		return -1, err
	}
	return 0, nil
}

// Run implements Runner.
func (ExecRunner) Run(ctx context.Context, dir string, env map[string]string, args ...string) (Result, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Dir = dir
	if len(env) > 0 {
		cmd.Env = os.Environ()
		for k, v := range env {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	res := Result{Stdout: stdout.Bytes(), Stderr: stderr.Bytes()}
	var exitErr *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exitErr):
		res.ExitCode = exitErr.ExitCode()
		err = nil
	default:
		res.ExitCode = -1
	}
	return res, err
}

// Logger receives the progress messages.
type Logger interface {
	Info(msg string)
}

// Manager runs the containers of a data directory.
type Manager struct {
	Dir    string // data directory: compose project and build context
	Runner Runner
	Log    Logger
	// BuildOutput, when set, receives the logs of the image builds, shown
	// live (`--verbose`) instead of a quiet build. It needs a Runner that
	// is a Streamer.
	BuildOutput io.Writer
	// Engine is the Engine API to read the containers with; nil looks for
	// it with the real runner (see engine), never in tests.
	Engine *Engine
}

// New returns a Manager using the real docker command.
func New(dataDir string, log Logger) *Manager {
	return &Manager{Dir: dataDir, Runner: ExecRunner{}, Log: log}
}

func (m *Manager) run(ctx context.Context, args ...string) (Result, error) {
	return m.Runner.Run(ctx, m.Dir, nil, args...)
}

// ok runs a command and reports whether it exited with 0.
func (m *Manager) ok(ctx context.Context, args ...string) bool {
	res, err := m.run(ctx, args...)
	return err == nil && res.ExitCode == 0
}

// Containers is what the stack runs, to list its containers.
type Containers struct {
	PHPVersions []string
	DBEngines   []string // nil means ["mariadb"]
	Production  bool
	// PHPMyAdmin and PGAdmin are the admin UIs when enabled (they also
	// need development and their engine)
	PHPMyAdmin bool
	PGAdmin    bool
	Redis      bool
	Websocket  bool
	S3         bool
	Nodes      []string // the containers of the Node.js apps
}

// AllContainers returns the container names of the stack: PHP versions
// (sorted), Node.js apps, reverse proxy, Redis, Soketi, S3, databases in DB_ENGINES order,
// then phpMyAdmin and pgAdmin (when enabled, development only) and the DNS
// server.
func AllContainers(c Containers) []string {
	engines := c.DBEngines
	if engines == nil {
		engines = []string{"mariadb"}
	}
	var names []string
	for _, v := range slices.Sorted(slices.Values(c.PHPVersions)) {
		names = append(names, phpversions.ContainerName(v))
	}
	names = append(append(names, c.Nodes...), compose.ReverseProxyContainer)
	if c.Redis {
		names = append(names, compose.RedisContainer)
	}
	if c.Websocket {
		names = append(names, soketi.ContainerName)
	}
	if c.S3 {
		names = append(names, s3.ContainerName, s3.GatewayContainer)
	}
	for _, e := range engines {
		if name, ok := compose.DBContainers[e]; ok {
			names = append(names, name)
		}
	}
	if !c.Production {
		if c.PHPMyAdmin && len(compose.PMAServers(engines)) > 0 {
			names = append(names, compose.PHPMyAdminContainer)
		}
		if c.PGAdmin && slices.Contains(engines, "postgresql") {
			names = append(names, compose.PGAdminContainer)
		}
	}
	return names
}

// BuildHash fingerprints everything a PHP image is built from: the build
// context files and the build arguments. Byte for byte the one of earlier
// releases, so that no image is rebuilt after upgrading.
func (m *Manager) BuildHash(buildArgs map[string]string) (string, error) {
	h := sha256.New()
	for _, rel := range buildContextFiles {
		h.Write([]byte(rel))
		data, err := os.ReadFile(filepath.Join(m.Dir, filepath.FromSlash(rel)))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		h.Write(data)
	}
	h.Write([]byte(buildHashJSON(buildArgs)))
	return hex.EncodeToString(h.Sum(nil)), nil
}

// buildHashJSON serializes m the way earlier releases did for the build hash:
// keys sorted, ", " and ": " separators, every character outside printable
// ASCII escaped as \uXXXX (surrogate pairs beyond the BMP).
func buildHashJSON(m map[string]string) string {
	keys := slices.Sorted(func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	})
	var b strings.Builder
	b.WriteByte('{')
	for i, k := range keys {
		if i > 0 {
			b.WriteString(", ")
		}
		buildHashJSONString(&b, k)
		b.WriteString(": ")
		buildHashJSONString(&b, m[k])
	}
	b.WriteByte('}')
	return b.String()
}

func buildHashJSONString(b *strings.Builder, s string) {
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		default:
			switch {
			case r >= 0x20 && r <= 0x7e:
				b.WriteRune(r)
			case r > 0xffff:
				r -= 0x10000
				fmt.Fprintf(b, `\u%04x\u%04x`, 0xd800+(r>>10), 0xdc00+(r&0x3ff))
			default:
				fmt.Fprintf(b, `\u%04x`, r)
			}
		}
	}
	b.WriteByte('"')
}

// IsImageCurrent reports whether image exists and was built from the
// inputs fingerprinted by buildHash.
func (m *Manager) IsImageCurrent(ctx context.Context, image, buildHash string) bool {
	res, err := m.run(ctx, "image", "inspect", "--format", "{{json .Config.Labels}}", image)
	if err != nil || res.ExitCode != 0 {
		return false
	}
	var labels map[string]string
	if json.Unmarshal(bytes.TrimSpace(res.Stdout), &labels) != nil {
		return false
	}
	return labels[BuildHashLabel] == buildHash
}

// ImageExists reports whether Docker has image.
func (m *Manager) ImageExists(ctx context.Context, image string) bool {
	return m.ok(ctx, "image", "inspect", "--format", "{{.Id}}", image)
}

// Build is how a PHP image is built.
type Build struct {
	CustomPath            string // projects root, mounted at the same path
	PHPVersion            string
	WWWGroup              string
	ExtraSystemPackages   string // apk or apt packages, space-separated
	ExtraComposerPackages string
	Distro                string // "" means phpversions.DefaultDistro
	InstallPdftk          bool
	InstallSupervisor     bool // supervisord, for the workers
	Force                 bool // build even if up to date, pulling the base image
}

// Args returns the build arguments: CUSTOM_PATH and PHP_IMAGE_TAG always,
// the others only when set.
func (b Build) Args() (map[string]string, error) {
	distro := b.Distro
	if distro == "" {
		distro = phpversions.DefaultDistro
	}
	tag, err := phpversions.ImageTag(b.PHPVersion, distro)
	if err != nil {
		return nil, err
	}
	args := map[string]string{"CUSTOM_PATH": b.CustomPath, "PHP_IMAGE_TAG": tag}
	if b.WWWGroup != "" {
		args["WWWGROUP"] = b.WWWGroup
	}
	if b.ExtraSystemPackages != "" {
		args["EXTRA_SYSTEM_PACKAGES"] = b.ExtraSystemPackages
	}
	if b.ExtraComposerPackages != "" {
		args["EXTRA_COMPOSER_PACKAGES"] = b.ExtraComposerPackages
	}
	if b.InstallPdftk {
		args["INSTALL_PDFTK"] = "true"
	}
	if b.InstallSupervisor {
		args["INSTALL_SUPERVISOR"] = "true"
	}
	return args, nil
}

// BuildImage builds the image of a PHP version, unless an up-to-date one
// exists and Force is off. It reports whether it built.
func (m *Manager) BuildImage(ctx context.Context, b Build) (bool, error) {
	args, err := b.Args()
	if err != nil {
		return false, err
	}
	hash, err := m.BuildHash(args)
	if err != nil {
		return false, err
	}
	image := phpversions.ImageName(b.PHPVersion)
	if !b.Force && m.IsImageCurrent(ctx, image, hash) {
		m.Log.Info(i18n.Tf("PHP %s image is up to date, skipping build", b.PHPVersion))
		return false, nil
	}

	m.Log.Info(i18n.Tf("Building Docker image for PHP %s...", b.PHPVersion))
	streamer, verbose := m.Runner.(Streamer)
	verbose = verbose && m.BuildOutput != nil
	cmd := []string{"build"}
	if !verbose {
		cmd = append(cmd, "--quiet")
	}
	cmd = append(cmd, "--pull", "--rm", "--tag", image, "--label", BuildHashLabel+"="+hash)
	for _, k := range slices.Sorted(func(yield func(string) bool) {
		for k := range args {
			if !yield(k) {
				return
			}
		}
	}) {
		cmd = append(cmd, "--build-arg", k+"="+args[k])
	}
	cmd = append(cmd, m.Dir)
	if verbose {
		// The error is in the logs just shown: the exit code is enough here
		code, err := streamer.Stream(ctx, m.Dir, m.BuildOutput, cmd...)
		if err == nil && code != 0 {
			err = i18n.Errorf("docker build exited with code %d (see the logs above)", code)
		}
		if err != nil {
			return false, &Error{i18n.Tf("Failed to build image for PHP %s: %v", b.PHPVersion, err)}
		}
		return true, nil
	}
	res, err := m.run(ctx, cmd...)
	if err == nil && res.ExitCode != 0 {
		err = errors.New(strings.TrimSpace(string(res.Stderr)))
	}
	if err != nil {
		return false, &Error{i18n.Tf("Failed to build image for PHP %s: %v", b.PHPVersion, err)}
	}
	return true, nil
}

// BuildLocalImage builds image from contextDir, labeled with hash, unless
// an image with that label exists. It reports whether it built.
func (m *Manager) BuildLocalImage(ctx context.Context, image, hash, contextDir string) (bool, error) {
	if m.IsImageCurrent(ctx, image, hash) {
		return false, nil
	}
	err := m.buildLocal(ctx, image, hash, contextDir)
	return err == nil, err
}

// RebuildLocalImage is BuildLocalImage whatever the image there is, on the
// latest base image.
func (m *Manager) RebuildLocalImage(ctx context.Context, image, hash, contextDir string) error {
	return m.buildLocal(ctx, image, hash, contextDir, "--pull")
}

func (m *Manager) buildLocal(ctx context.Context, image, hash, contextDir string, options ...string) error {
	args := append([]string{"build", "--quiet", "--rm"}, options...)
	res, err := m.run(ctx, append(args, "--tag", image, "--label", BuildHashLabel+"="+hash, contextDir)...)
	if err == nil && res.ExitCode != 0 {
		err = errors.New(strings.TrimSpace(string(res.Stderr)))
	}
	if err != nil {
		return &Error{i18n.Tf("Failed to build image %s: %v", image, err)}
	}
	return nil
}

// composeArgs prefixes a compose subcommand on the generated file.
func composeArgs(args ...string) []string {
	return append([]string{"--log-level", "error", "compose", "-f", compose.FileName}, args...)
}

// ComposeUp brings the stack up to date with env, the variables of the
// compose file. With services, only those are updated, without their dependencies;
// otherwise --remove-orphans drops the services removed from the file
// (e.g. Redis once disabled).
func (m *Manager) ComposeUp(ctx context.Context, env map[string]string, services ...string) error {
	args := []string{"up", "-d"}
	if len(services) > 0 {
		args = append(append(args, "--no-deps"), services...)
	} else {
		args = append(args, "--remove-orphans")
	}
	res, err := m.Runner.Run(ctx, m.Dir, env, composeArgs(args...)...)
	if err == nil && res.ExitCode != 0 {
		err = errors.New(string(res.Stderr))
	}
	if err != nil {
		return &Error{i18n.Tf("Failed to start containers: %s", err.Error())}
	}
	return nil
}

// ComposeDown stops and removes the containers of the generated compose
// file. env holds its variables, as for ComposeUp: without them, compose
// cannot read the file (e.g. the empty projects root of the static sites
// mount) and stops nothing.
func (m *Manager) ComposeDown(ctx context.Context, env map[string]string) error {
	res, err := m.Runner.Run(ctx, m.Dir, env, composeArgs("down")...)
	if err == nil && res.ExitCode != 0 {
		err = errors.New(strings.TrimSpace(string(res.Stderr)))
	}
	if err != nil {
		return &Error{i18n.Tf("Failed to stop containers: %s", err.Error())}
	}
	return nil
}

// RestartContainer restarts a container, false when it failed (missing).
func (m *Manager) RestartContainer(ctx context.Context, name string) bool {
	return m.ok(ctx, "restart", name)
}

// RestartAll restarts every container of the stack.
func (m *Manager) RestartAll(ctx context.Context, c Containers) {
	for _, name := range AllContainers(c) {
		m.RestartContainer(ctx, name)
	}
}

// RemoveContainer force-removes a container, false when it failed
// (missing).
func (m *Manager) RemoveContainer(ctx context.Context, name string) bool {
	return m.ok(ctx, "rm", "-f", name)
}

// OwnFiles gives the host directories dirs and everything in them to owner
// ("uid:gid"), from a one-off root container of image (which must hold
// chown): a user cannot take back by themselves what a root container wrote
// in a bind mount. The container has no network and no capability but the
// two this takes, and changes the links themselves, never their target.
func (m *Manager) OwnFiles(ctx context.Context, image, owner string, dirs ...string) error {
	args := []string{"run", "--rm", "--network", "none", "--user", "0:0",
		"--cap-drop", "ALL", "--cap-add", "CHOWN", "--cap-add", "DAC_READ_SEARCH",
		"--security-opt", "no-new-privileges:true", "--entrypoint", "chown"}
	targets := make([]string, 0, len(dirs))
	for i, dir := range dirs {
		target := fmt.Sprintf("/mnt/%d", i)
		args = append(args, "-v", dir+":"+target)
		targets = append(targets, target)
	}
	args = append(append(args, image, "-Rh", owner), targets...)
	res, err := m.run(ctx, args...)
	if err == nil && res.ExitCode != 0 {
		err = errors.New(strings.TrimSpace(string(res.Stderr)))
	}
	return err
}

// StopContainer stops then removes a container, false when it failed.
func (m *Manager) StopContainer(ctx context.Context, name string) bool {
	return m.ok(ctx, "stop", name) && m.ok(ctx, "rm", name)
}

// Exec runs command in a container and returns its exit code and output
// (stdout then stderr). The code is -1 when docker could not run.
func (m *Manager) Exec(ctx context.Context, container string, command ...string) (int, string) {
	res, err := m.run(ctx, append([]string{"exec", container}, command...)...)
	if err != nil {
		return -1, err.Error()
	}
	return res.ExitCode, string(res.Stdout) + string(res.Stderr)
}

// ExecEnv runs command in a container with the variables named by pass
// set from env: docker reads them from its own environment, so that their
// values (passwords, queries) never show on a command line.
func (m *Manager) ExecEnv(ctx context.Context, container string, env map[string]string, command ...string) (Result, error) {
	args := []string{"exec"}
	for _, k := range slices.Sorted(maps.Keys(env)) {
		args = append(args, "-e", k)
	}
	return m.Runner.Run(ctx, m.Dir, env, append(append(args, container), command...)...)
}

// Status is a container's state ("running", "exited"...) and health
// ("healthy", "unhealthy", "starting" or "N/A").
type Status struct {
	State  string
	Health string
}

// NotFound is the status of a container Docker does not know.
var NotFound = Status{State: "not found", Health: "N/A"}

// healthPattern finds the health in the human-readable Status of the
// container list, e.g. "Up 2 minutes (healthy)" or "(health: starting)".
var healthPattern = regexp.MustCompile(`\((?:health: )?(healthy|unhealthy|starting)\)`)

// Statuses maps every container name to its status, in a single call. It
// is empty when Docker is unreachable.
type Statuses map[string]Status

// Get returns the status of name, NotFound when absent.
func (s Statuses) Get(name string) Status {
	if st, ok := s[name]; ok {
		return st
	}
	return NotFound
}

// Running reports whether name is running.
func (s Statuses) Running(name string) bool { return s[name].State == "running" }

// Bounds of the reads that must answer quickly, even when Docker hangs
// (Docker Desktop starting or stuck).
var (
	// reachTimeout bounds Reachable.
	reachTimeout = 3 * time.Second
	// statusesTimeout bounds ContainerStatuses.
	statusesTimeout = 15 * time.Second
)

// Reachable reports whether the Docker engine answers, within a few
// seconds: false when Docker is stopped, not installed or stuck.
func (m *Manager) Reachable(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, reachTimeout)
	defer cancel()
	if e := m.engine(ctx); e != nil {
		if e.ping(ctx) {
			return true
		}
		forgetEngine()
	}
	// Without the Engine API: `docker version` fails when the client cannot
	// reach the server
	return m.ok(ctx, "version", "--format", "{{.Server.Version}}")
}

// ContainerStatuses lists every container, stopped ones included.
func (m *Manager) ContainerStatuses(ctx context.Context) Statuses {
	ctx, cancel := context.WithTimeout(ctx, statusesTimeout)
	defer cancel()
	if e := m.engine(ctx); e != nil {
		if st, err := e.statuses(ctx); err == nil {
			return st
		}
		forgetEngine()
	}
	res, err := m.run(ctx, "ps", "--all", "--no-trunc", "--format", "json")
	if err != nil || res.ExitCode != 0 {
		return Statuses{}
	}
	return parsePS(res.Stdout)
}

// parsePS parses `docker ps --format json`: one JSON object per line.
func parsePS(out []byte) Statuses {
	statuses := Statuses{}
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024) // label-heavy lines can be long
	for sc.Scan() {
		var line struct {
			Names  string // comma-separated
			State  string
			Status string
		}
		if json.Unmarshal(sc.Bytes(), &line) != nil {
			continue
		}
		st := Status{State: line.State, Health: "N/A"}
		if st.State == "" {
			st.State = "unknown"
		}
		if m := healthPattern.FindStringSubmatch(line.Status); m != nil {
			st.Health = m[1]
		}
		for _, name := range strings.Split(line.Names, ",") {
			if name = strings.TrimSpace(name); name != "" {
				statuses[name] = st
			}
		}
	}
	return statuses
}

// IsRunning reports whether the server runs: the reverse proxy runs and,
// when PHP domains exist, the container of at least one of their versions.
// A server without PHP domains (proxies only, fresh install) runs none.
func IsRunning(s Statuses, activeVersions []string) bool {
	if !s.Running(compose.ReverseProxyContainer) {
		return false
	}
	if len(activeVersions) == 0 {
		return true
	}
	return slices.ContainsFunc(activeVersions, func(v string) bool {
		return s.Running(phpversions.ContainerName(v))
	})
}
