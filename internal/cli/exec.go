package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"

	"github.com/leobsst/frankenmanager/internal/core/env"
	"github.com/leobsst/frankenmanager/internal/core/node"
	"github.com/leobsst/frankenmanager/internal/core/phpproject"
	"github.com/leobsst/frankenmanager/internal/core/phpversions"
	"github.com/leobsst/frankenmanager/internal/core/resources"
	"github.com/leobsst/frankenmanager/internal/core/stack"
	"github.com/leobsst/frankenmanager/internal/core/store"
	"github.com/leobsst/frankenmanager/internal/core/validate"
	"github.com/leobsst/frankenmanager/internal/core/workers"
	"github.com/leobsst/frankenmanager/internal/i18n"
)

// Fallback user when the host has no Unix IDs (Windows) and the configuration sets
// none: the default user of WSL2 distributions and most Linux desktops.
const defaultUID, defaultGID = "1000", "1000"

func newExecCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "exec [DOMAIN|VERSION] COMMAND...",
		Short: i18n.T("Run a command with the PHP or Node.js version of the current project, from the current directory."),
		Long: i18n.Tf(`Run a command with the PHP or Node.js version of the current project, from the current directory.

The command runs as the current user in a one-off container of the
version's image, with the current directory mounted at the same path.
A quoted command is run through a shell, so pipes and && work.

Without DOMAIN|VERSION, the PHP version is the one of the project of the
current directory (or of a parent one), the first found of:
    1. its .php-version file
    2. the version its domain is served with
    3. its composer.lock, otherwise composer.json: DEFAULT_PHP_VERSION when
       it satisfies the project and its dependencies, otherwise the oldest
       version that does and whose image is built
    4. DEFAULT_PHP_VERSION

The commands of Node.js (%s)
run in the image of Node.js instead, built the first time. Its version is
the one of the .nvmrc or .node-version of the project, otherwise the one its
domain is served with, that of its package.json, or DEFAULT_NODE_VERSION.

DOMAIN|VERSION: version to use instead, php@VERSION (%s)
or node@VERSION (%s), or domain (or alternate host) whose PHP
or Node.js version to use.

Examples:
    frankenmanager exec php -v
    frankenmanager exec composer install
    frankenmanager exec "php artisan config:clear && php artisan cache:clear"
    frankenmanager exec php@8.4 php -v
    frankenmanager exec myapp.test composer install
    frankenmanager exec npm install
    frankenmanager exec node@22 npm run build`, strings.Join(node.Tools, ", "),
			strings.Join(phpversions.Supported, ", "), strings.Join(node.Supported, ", ")),
		// Everything after DOMAIN belongs to the command, -v and --help
		// included
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			_, args = stripRootOptions(args)
			if len(args) > 0 && (args[0] == "--help" || args[0] == "-h") {
				return cmd.Help()
			}
			if len(args) > 0 && args[0] == "--" {
				args = args[1:]
			}
			if len(args) == 0 {
				return errNoExecCommand()
			}
			return a.exec(cmd.Context(), args)
		},
	}
	return cmd
}

func errNoExecCommand() error {
	return usageError{i18n.Errorf("Missing argument '%s'.", "COMMAND...")}
}

// The targets of exec that set a version: php@8.4, node@22.
const (
	phpTargetPrefix  = "php@"
	nodeTargetPrefix = "node@"
)

// bareVersion matches the PHP version earlier releases took without its
// prefix (exec 8.4 php -v): no command has such a name.
var bareVersion = regexp.MustCompile(`^[0-9]+\.[0-9]+$`)

// isExecHost reports whether the first argument of exec is the host whose
// version to use, rather than the command: a registered host, or a name that can only be a local host (a typo is then reported, not run).
func isExecHost(s *store.Store, arg string) (bool, error) {
	if validate.Host(arg) != nil {
		return false, nil
	}
	for _, tld := range []string{".test", ".local", ".localhost"} {
		if strings.HasSuffix(strings.ToLower(arg), tld) {
			return true, nil
		}
	}
	for _, lookup := range []func(string) (string, bool, error){s.DomainPHPVersion, s.AliasTarget, s.ProxyTarget} {
		if _, ok, err := lookup(arg); err != nil || ok {
			return ok, err
		}
	}
	statics, err := s.StaticHostNames()
	return slices.Contains(statics, arg), err
}

// projectPHPVersions returns the PHP versions to run the project of cwd
// with, the preferred one first, and where they come from ("" for the
// default version). root is the projects root, limit the directory its files
// are searched below.
func (a *app) projectPHPVersions(dir string, e *env.Env, s *store.Store, cwd, root, limit string) ([]string, string, error) {
	def := phpversions.ResolveDefault(e.Get("DEFAULT_PHP_VERSION"))
	candidates := append([]string{def}, slices.DeleteFunc(slices.Clone(phpversions.Supported),
		func(v string) bool { return v == def })...)
	// allowed keeps the versions r accepts, the default one first
	allowed := func(r phpproject.Requirement) []string {
		out := slices.DeleteFunc(slices.Clone(candidates), func(v string) bool { return !r.Allows(v) })
		if len(out) == 0 {
			fmt.Fprintln(a.errOut, i18n.Tf("No supported PHP version (%s) satisfies %s: using PHP %s.",
				strings.Join(phpversions.Supported, ", "), r.File, def))
			return []string{def}
		}
		return out
	}

	if r, ok := phpproject.FindPin(cwd, limit); ok {
		return allowed(r), r.File, nil
	}
	if root != "" {
		version, domain, err := servedVersion(&workers.Service{Dir: dir, Env: e, Store: s}, cwd, root)
		if err != nil || version != "" {
			return []string{version}, domain, err
		}
	}
	if r, ok := phpproject.FindComposer(cwd, limit); ok {
		return allowed(r), r.File, nil
	}
	return []string{def}, "", nil
}

// searchLimit returns the directory below which the files of the project of
// cwd are searched: the projects root, or the home directory outside it.
func searchLimit(cwd, root string) string {
	if home, err := os.UserHomeDir(); err == nil && (root == "" || !isUnder(cwd, root)) {
		return realPath(home)
	}
	return root
}

// servedVersion returns the PHP version of the domain whose project holds
// cwd, the deepest one, and that domain. "" when there is none, or when
// domains serve that project with different versions.
func servedVersion(svc *workers.Service, cwd, root string) (version, domain string, err error) {
	projects, err := svc.Projects()
	if err != nil {
		return "", "", err
	}
	deepest := ""
	for _, p := range projects {
		if p.Directory == "" {
			continue // no known folder of its own
		}
		dir := realPath(filepath.Join(root, filepath.FromSlash(p.Directory)))
		switch {
		case !isUnder(cwd, dir) || len(dir) < len(deepest):
		case dir != deepest:
			deepest, version, domain = dir, p.PHPVersion, p.Domain
		case p.PHPVersion != version:
			version, domain = "", ""
		}
	}
	return version, domain, nil
}

// realPath is p with its symlinks resolved, p itself when it cannot be.
func realPath(p string) string {
	if real, err := filepath.EvalSymlinks(p); err == nil && p != "" {
		return real
	}
	return p
}

// expandHome replaces a leading ~ of p by the home directory.
func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[1:])
		}
	}
	return p
}

// resolvePHPVersion returns the PHP version serving a domain or the target of
// an alias.
func resolvePHPVersion(s *store.Store, domain string) (string, error) {
	if v, ok, err := s.DomainPHPVersion(domain); err != nil || ok {
		return v, err
	}
	if target, ok, err := s.AliasTarget(domain); err != nil {
		return "", err
	} else if ok {
		if v, ok, err := s.DomainPHPVersion(target); err != nil || ok {
			return v, err
		}
	}
	if _, ok, err := s.ProxyTarget(domain); err != nil {
		return "", err
	} else if ok {
		return "", &validate.Error{Msg: i18n.Tf("'%s' is a proxy host: it has no PHP version.", domain)}
	}
	if statics, err := s.StaticHostNames(); err != nil {
		return "", err
	} else if slices.Contains(statics, domain) {
		return "", &validate.Error{Msg: i18n.Tf("'%s' is a static host: it has no PHP version.", domain)}
	}
	return "", &validate.Error{Msg: i18n.Tf("Domain '%s' is not configured.", domain)}
}

// containerPath is where a host directory is mounted in the container:
// POSIX paths as-is, Windows ones as /c/Users/...
func containerPath(p string) string {
	if len(p) >= 2 && p[1] == ':' && ('a' <= p[0]|0x20 && p[0]|0x20 <= 'z') {
		rest := strings.Trim(strings.ReplaceAll(p[2:], `\`, "/"), "/")
		out := "/" + strings.ToLower(p[:1])
		if rest != "" {
			out += "/" + rest
		}
		return out
	}
	return filepath.ToSlash(p)
}

// execUser returns the current user as a Docker uid:gid, from the configuration (or
// 1000:1000) on Windows.
func execUser(goos string, e *env.Env) string {
	if goos != "windows" {
		return fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid())
	}
	uid, gid := e.Get("UID"), e.Get("GID")
	if uid == "" {
		uid = defaultUID
	}
	if gid == "" {
		gid = defaultGID
	}
	return uid + ":" + gid
}

// isUnder reports whether p is root or inside it, lexically (Path.parents).
func isUnder(p, root string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && (rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))))
}

// execMounts returns the host directories to mount, each at the same path:
// the projects root, so that apps reaching sibling projects keep working,
// plus cwd unless it is inside it.
func execMounts(cwd, projectPath string) []string {
	var mounts []string
	if projectPath != "" {
		root := expandHome(projectPath)
		if info, err := os.Stat(root); err == nil && info.IsDir() {
			mounts = append(mounts, root)
			candidates := []string{root}
			if real, err := filepath.EvalSymlinks(root); err == nil {
				if abs, err := filepath.Abs(real); err == nil {
					candidates = append(candidates, abs)
				}
			}
			for _, c := range candidates {
				if isUnder(cwd, c) {
					return mounts
				}
			}
		}
	}
	return append(mounts, cwd)
}

// execImage is an image exec runs commands in, and what they need there.
type execImage struct {
	name    string
	env     []string
	volumes []string
	// init runs a process that forwards the signals to the command
	init bool
}

// runArgs is the `docker run` command line. A single argument goes through
// a shell, so that a quoted command line (pipes, &&) works as typed;
// several are run as-is, keeping the user's quoting.
func runArgs(image execImage, user, workdir string, mounts, command []string, tty bool) []string {
	args := []string{"run", "--rm", "-i"}
	if tty {
		args = append(args, "-t")
	}
	if image.init {
		args = append(args, "--init")
	}
	args = append(args,
		// Same network as the PHP containers: databases, Redis and the
		// other domains are reachable as from the served sites
		"--network", "host",
		"--user", user,
		// No entrypoint: it updates the CA store, which needs root
		"--entrypoint", "",
	)
	for _, v := range image.env {
		args = append(args, "-e", v)
	}
	args = append(args,
		// Mounted files may belong to another UID than the user's
		"-e", "GIT_CONFIG_COUNT=1",
		"-e", "GIT_CONFIG_KEY_0=safe.directory",
		"-e", "GIT_CONFIG_VALUE_0=*",
	)
	for _, m := range mounts {
		args = append(args, "-v", m+":"+containerPath(m))
	}
	for _, v := range image.volumes {
		args = append(args, "-v", v)
	}
	args = append(args, "-w", containerPath(workdir), image.name)
	if len(command) == 1 {
		return append(args, "sh", "-c", command[0])
	}
	return append(args, command...)
}

// exec runs a command in a one-off container of the image of a PHP or
// Node.js version, as the current user, and exits with its exit code. args is
// the command, after the version or the host to use when one is given.
// The server does not need to run.
func (a *app) exec(ctx context.Context, args []string) (err error) {
	dir, err := a.projectDir()
	if err != nil {
		return err
	}
	e, err := a.loadEnv(dir)
	if err != nil {
		return err
	}
	s, err := a.openStore(dir)
	if err != nil {
		return err
	}
	defer closeStore(s, &err)

	command := args
	if bareVersion.MatchString(args[0]) {
		return &validate.Error{Msg: i18n.Tf("Give the PHP version as %s.", phpTargetPrefix+args[0])}
	}
	phpVersion, givenPHP := strings.CutPrefix(args[0], phpTargetPrefix)
	nodeVersion, givenNode := strings.CutPrefix(args[0], nodeTargetPrefix)
	givenHost := false
	if !givenPHP && !givenNode {
		if givenHost, err = isExecHost(s, args[0]); err != nil {
			return err
		}
	}
	given := givenPHP || givenNode || givenHost
	if given {
		if command = args[1:]; len(command) == 0 {
			return errNoExecCommand()
		}
	}
	if !slices.ContainsFunc(command, func(part string) bool { return strings.TrimSpace(part) != "" }) {
		return &validate.Error{Msg: i18n.T("No command given.")}
	}

	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	// The real path, with the symlinks resolved
	cwd = realPath(cwd)
	projectPath, err := stack.ProjectPath(e, s)
	if err != nil {
		return err
	}

	root := realPath(expandHome(projectPath))
	limit := searchLimit(cwd, root)

	var app store.NodeApp
	if givenHost {
		if app, err = nodeAppOf(s, args[0]); err != nil {
			return err
		}
	}

	var image execImage
	switch {
	case givenPHP:
		if err := phpversions.Validate(phpVersion); err != nil {
			return err
		}
		image, err = a.phpImage(ctx, dir, e, []string{phpVersion}, "")
	case givenNode:
		if err := node.Validate(nodeVersion); err != nil {
			return err
		}
		image, err = a.nodeImage(ctx, dir, e, nodeVersion)
	case app.Domain != "":
		image, err = a.nodeImage(ctx, dir, e, app.Version)
	case !given && isNodeCommand(command):
		version, source, resolveErr := a.projectNodeVersion(e, s, cwd, root, limit)
		if resolveErr != nil {
			return resolveErr
		}
		a.execVersion("Node.js", version, source)
		image, err = a.nodeImage(ctx, dir, e, version)
	case givenHost:
		version, resolveErr := resolvePHPVersion(s, args[0])
		if resolveErr != nil {
			return resolveErr
		}
		image, err = a.phpImage(ctx, dir, e, []string{version}, "")
	default:
		versions, source, resolveErr := a.projectPHPVersions(dir, e, s, cwd, root, limit)
		if resolveErr != nil {
			return resolveErr
		}
		image, err = a.phpImage(ctx, dir, e, versions, source)
	}
	if err != nil {
		return err
	}

	return a.runInImage(ctx, e, image, cwd, projectPath, command)
}

// runInImage runs a command in a one-off container of image, in cwd, on the
// terminal. The error of a command that fails is its exit code.
func (a *app) runInImage(ctx context.Context, e *env.Env, image execImage, cwd, projectPath string, command []string) error {
	run := runArgs(image, execUser(runtime.GOOS, e), cwd, execMounts(cwd, projectPath), command, a.deps.TTY())
	code, err := a.deps.Interactive(ctx, "docker", run)
	if err != nil {
		return err
	}
	if code != 0 {
		return exitError(code)
	}
	return nil
}

// execVersion tells the version a project is run with, and what asks it. On a
// terminal only: a script reads the output of its command alone.
func (a *app) execVersion(name, version, source string) {
	if source != "" && a.deps.TTY() {
		fmt.Fprintln(a.errOut, i18n.Tf("%s %s (from %s)", name, version, source))
	}
}

// phpImage returns the image of the first PHP version of versions that is
// built, and what its containers need: the PHP configuration of the version.
func (a *app) phpImage(ctx context.Context, dir string, e *env.Env, versions []string, source string) (execImage, error) {
	d := a.docker(dir)
	built := slices.IndexFunc(versions, func(v string) bool { return d.ImageExists(ctx, phpversions.ImageName(v)) })
	if built < 0 {
		return execImage{}, i18n.Errorf("Image '%s' not found: start the server (or add a host) "+
			"with PHP %s to build it.", phpversions.ImageName(versions[0]), versions[0])
	}
	php := versions[built]
	a.execVersion("PHP", php, source)

	if err := resources.New(dir, a.log).EnsurePHPVersionConfig(php); err != nil {
		return execImage{}, err
	}
	image := execImage{
		name: phpversions.ImageName(php),
		// The host user has no home in the image
		env: []string{"HOME=/tmp", "COMPOSER_CACHE_DIR=/tmp/composer-cache"},
	}
	mount := func(name, target string) {
		ini := filepath.Join(dir, "php", php, name)
		if isFile(ini) {
			image.volumes = append(image.volumes, ini+":"+target+":ro")
		}
	}
	mount("php.ini", "/usr/local/etc/php/php.ini")
	if e.IsProduction() {
		mount("php-prod.ini", "/usr/local/etc/php/conf.d/99-production.ini")
	}
	return image, nil
}

// isFile reports whether p is an existing regular file.
func isFile(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.Mode().IsRegular()
}

// runInteractive runs a program on the terminal and returns its exit code.
// Ctrl-C reaches it through the terminal; this process waits for it
// instead of dying first.
func runInteractive(ctx context.Context, name string, args []string) (int, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt)
	defer signal.Stop(signals)
	err := cmd.Run()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		if code := exitErr.ExitCode(); code >= 0 {
			return code, nil
		}
		return 130, nil // killed by a signal
	}
	if err != nil {
		return 0, i18n.Errorf("Failed to run %s: %w", name, err)
	}
	return 0, nil
}

// stdioIsTTY reports whether stdin and stdout are terminals.
func stdioIsTTY() bool {
	in, out := os.Stdin.Fd(), os.Stdout.Fd()
	return (isatty.IsTerminal(in) || isatty.IsCygwinTerminal(in)) &&
		(isatty.IsTerminal(out) || isatty.IsCygwinTerminal(out))
}
