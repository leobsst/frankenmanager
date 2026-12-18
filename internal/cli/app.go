package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/leobsst/frankenmanager/internal/client"
	"github.com/leobsst/frankenmanager/internal/command"
	"github.com/leobsst/frankenmanager/internal/core/alias"
	"github.com/leobsst/frankenmanager/internal/core/background"
	"github.com/leobsst/frankenmanager/internal/core/caserver"
	"github.com/leobsst/frankenmanager/internal/core/dnswatcher"
	"github.com/leobsst/frankenmanager/internal/core/docker"
	"github.com/leobsst/frankenmanager/internal/core/env"
	"github.com/leobsst/frankenmanager/internal/core/hosts"
	"github.com/leobsst/frankenmanager/internal/core/mkcert"
	"github.com/leobsst/frankenmanager/internal/core/privilege"
	"github.com/leobsst/frankenmanager/internal/core/resources"
	"github.com/leobsst/frankenmanager/internal/core/ssl"
	"github.com/leobsst/frankenmanager/internal/core/stack"
	"github.com/leobsst/frankenmanager/internal/core/store"
	"github.com/leobsst/frankenmanager/internal/core/updater"
	"github.com/leobsst/frankenmanager/internal/i18n"
	"github.com/leobsst/frankenmanager/internal/platform"
	"github.com/leobsst/frankenmanager/internal/ui"
)

// Deps are the outside world of the commands, replaced in tests. A nil
// field takes the real implementation.
type Deps struct {
	// Docker runs the docker command.
	Docker docker.Runner
	// Notify announces a newer release before a command.
	Notify func(dataDir string, log updater.Logger)
	// Command runs the other programs: mkcert, sudo, launchctl, systemctl.
	Command command.Runner
	// Hosts returns the hosts file manager.
	Hosts func(log hosts.Logger) *hosts.Manager
	// Watcher returns the DNS watcher of a data directory.
	Watcher func(dataDir string) (*dnswatcher.Watcher, error)
	// Interactive runs a program on the terminal (exec) and returns its
	// exit code.
	Interactive func(ctx context.Context, name string, args []string) (int, error)
	// TTY reports whether stdin and stdout are terminals.
	TTY func() bool
	// Privilege and Mkcert return the hosts privilege and mkcert managers.
	Privilege func(log privilege.Logger) *privilege.Manager
	Mkcert    func(log mkcert.Logger) *mkcert.Installer
	// ShareCA starts sharing the root CA (in the daemon), StopCA stops it,
	// CAState reports it.
	ShareCA func(dataDir, certFile string, port int) error
	StopCA  func(dataDir string) bool
	CAState func(dataDir string) (pid, port int, ok bool)
	// LANIP is the address shown to the other devices.
	LANIP func() string
	// Updater checks for and installs releases.
	Updater func(dataDir string, log updater.Logger) *updater.Updater
	// Stdin answers the prompts.
	Stdin io.Reader
	// Alias returns the installer of the CLI alias, next to the command.
	Alias func() (*alias.Installer, error)
	// ServeCA, WatchDNS and Refresh are the work of the hidden commands:
	// serve the root CA, follow the LAN IP, ask GitHub for a release.
	ServeCA  func(ctx context.Context, certFile string, port int) error
	WatchDNS func(ctx context.Context, dataDir string, stderr io.Writer) error
	Refresh  func(ctx context.Context, dataDir string, log updater.Logger) error
	// StartDaemon starts the daemon of a data directory in the background.
	StartDaemon client.Starter
	// DaemonService returns the background service of the daemon.
	DaemonService func(dataDir string) (*background.Service, error)
	// DNS returns the LAN DNS server of a data directory; nil: the one of
	// the daemon.
	DNS func(dataDir string) stack.DNS
	// DaemonInProcess runs the operations in the command's own process
	// rather than the daemon (tests).
	DaemonInProcess bool
	// Language returns the system language (a locale name, "fr_FR.UTF-8"),
	// for the CLI_LANGUAGE "auto" setting.
	Language func() string
	// ReadPassword reads a password without showing it.
	ReadPassword func() (string, error)
}

func (d Deps) withDefaults() Deps {
	if d.Docker == nil {
		d.Docker = docker.ExecRunner{}
	}
	if d.Command == nil {
		d.Command = command.Exec{}
	}
	if d.Hosts == nil {
		d.Hosts = hosts.New
	}
	if d.Interactive == nil {
		d.Interactive = runInteractive
	}
	if d.TTY == nil {
		d.TTY = stdioIsTTY
	}
	if d.Privilege == nil {
		d.Privilege = privilege.New
	}
	if d.Mkcert == nil {
		d.Mkcert = mkcert.New
	}
	if d.LANIP == nil {
		d.LANIP = platform.LANIP
	}
	if d.ServeCA == nil {
		d.ServeCA = caserver.Serve
	}
	if d.WatchDNS == nil {
		d.WatchDNS = dnswatcher.Run
	}
	if d.Refresh == nil {
		d.Refresh = refresh
	}
	if d.Updater == nil {
		d.Updater = updater.New
	}
	if d.Stdin == nil {
		d.Stdin = os.Stdin
	}
	if d.Watcher == nil {
		d.Watcher = dnswatcher.New
	}
	if d.Alias == nil {
		d.Alias = alias.Locate
	}
	if d.Language == nil {
		d.Language = i18n.System
	}
	if d.ReadPassword == nil {
		d.ReadPassword = platform.ReadPassword
	}
	if d.DaemonService == nil {
		d.DaemonService = daemonService
	}
	if d.StartDaemon == nil {
		d.StartDaemon = serviceStarter(d.DaemonService, startDetached)
	}
	if d.ShareCA == nil {
		d.ShareCA = shareCAVia(d.StartDaemon)
	}
	if d.StopCA == nil {
		d.StopCA = stopCAVia
	}
	if d.CAState == nil {
		d.CAState = caStateVia
	}
	if d.Notify == nil {
		d.Notify = func(dataDir string, log updater.Logger) { updater.New(dataDir, log).Notify() }
	}
	return d
}

// app is what every command shares: output and dependencies.
type app struct {
	deps   Deps
	out    io.Writer
	errOut io.Writer
	log    *ui.Logger
	con    *ui.Console
	// verbose shows the logs of the image builds (--verbose)
	verbose bool
}

// projectDir returns the data directory, prepared for a command: tree
// created, resources extracted or resynced (get_project_dir).
func (a *app) projectDir() (string, error) {
	dir, err := platform.DataDir()
	if err != nil {
		return "", err
	}
	if err := resources.New(dir, a.log).Ensure(); err != nil {
		return "", err
	}
	return dir, nil
}

// loadEnv reads the configuration of dir, migrating its .env file first
// when there is one.
func (a *app) loadEnv(dir string) (*env.Env, error) {
	e, m, err := env.Open(dir)
	a.reportMigration(m)
	return e, err
}

// reportMigration tells what the .env migration did.
func (a *app) reportMigration(m env.Migration) {
	switch {
	case m.Migrated:
		if m.Backup != "" {
			a.log.Info(i18n.Tf("Configuration migrated from .env to db.sqlite (backup: %s). "+
				"Use 'frankenmanager configuration' to view or change it.", m.Backup))
		} else {
			a.log.Info(i18n.T("Configuration migrated from .env to db.sqlite. " +
				"Use 'frankenmanager configuration' to view or change it."))
		}
		if len(m.Unknown) > 0 {
			a.log.Warning(i18n.Tf("Not migrated, unknown keys: %s", strings.Join(m.Unknown, ", ")))
		}
		if len(m.Invalid) > 0 {
			a.log.Warning(i18n.Tf("Not migrated, invalid values (default kept): %s. "+
				"Use 'frankenmanager configuration set <name> <value>'.", strings.Join(m.Invalid, ", ")))
		}
	case m.Ignored:
		a.log.Warning(i18n.T("The .env file is no longer read: the configuration lives in db.sqlite. " +
			"Use 'frankenmanager configuration set <name> <value>', then remove .env."))
	}
	if m.Encrypted {
		a.log.Info(i18n.T("The passwords kept in db.sqlite are now encrypted (see 'frankenmanager encryption status')."))
		a.reportLeftovers(m.Leftovers)
	}
	if m.EncryptErr != nil {
		a.log.Warning(i18n.Tf("The passwords kept in db.sqlite could not be encrypted: %v", m.EncryptErr))
	}
}

// openStore opens db.sqlite of dir.
func (a *app) openStore(dir string) (*store.Store, error) {
	return store.Open(filepath.Join(dir, "db.sqlite"))
}

// docker returns the Docker manager of dir.
func (a *app) docker(dir string) *docker.Manager {
	m := docker.New(dir, a.log)
	m.Runner = a.deps.Docker
	if a.verbose {
		m.BuildOutput = a.out
	}
	return m
}

// skipUpdateCheck lists the commands without the startup notice: the
// hidden ones the CLI spawns itself, and `update`, which asks GitHub.
var skipUpdateCheck = map[string]bool{
	"_serve-ca-internal":       true,
	"_watch-dns-internal":      true,
	"_refresh-update-cache":    true,
	"_sync-resources-internal": true,
	"_install-alias-internal":  true,
	"update":                   true,
	// The completion: its output is a script, or the candidates
	"completion":                    true,
	cobra.ShellCompRequestCmd:       true,
	cobra.ShellCompNoDescRequestCmd: true,
}

// notify announces a newer release before cmd, unless --no-update-check.
func (a *app) notify(cmd *cobra.Command, args []string) {
	skip, _ := cmd.Flags().GetBool("no-update-check")
	if cmd.DisableFlagParsing {
		// exec: the root options before it reach its arguments unparsed
		skip, _ = stripRootOptions(args)
	}
	if skip || skipUpdateCheck[cmd.Name()] {
		return
	}
	if dir, err := platform.DataDir(); err == nil {
		a.deps.Notify(dir, a.log)
	}
}

// stripRootOptions removes the root options that cobra leaves, unparsed,
// in front of the arguments of a command without flag parsing (exec):
// `frankenmanager --no-update-check exec php@8.4 php -v`. It reports whether
// --no-update-check was one of them. exec has no option of its own, so
// whatever precedes DOMAIN can only be a root option.
func stripRootOptions(args []string) (noUpdateCheck bool, rest []string) {
	for len(args) > 0 && (args[0] == "--no-update-check" || args[0] == "--no-update-check=true") {
		noUpdateCheck, args = true, args[1:]
	}
	return noUpdateCheck, args
}

// noArgs rejects any argument with a usage error, exit code 2.
func noArgs(_ *cobra.Command, args []string) error {
	switch len(args) {
	case 0:
		return nil
	case 1:
		return usageError{i18n.Errorf("Got unexpected extra argument (%s)", args[0])}
	default:
		return usageError{i18n.Errorf("Got unexpected extra arguments (%s)", strings.Join(args, " "))}
	}
}

// closeStore closes s, keeping the first error.
func closeStore(s *store.Store, err *error) {
	if cerr := s.Close(); *err == nil {
		*err = cerr
	}
}

// exitError ends a command with an exit code, its messages already
// printed.
type exitError int

func (e exitError) Error() string { return fmt.Sprintf("exit status %d", int(e)) }

// ssl returns the certificate manager of certsDir.
func (a *app) ssl(certsDir string) (*ssl.Manager, error) {
	m, err := ssl.New(certsDir, a.log)
	if err != nil {
		return nil, err
	}
	m.Run = a.deps.Command
	return m, nil
}

// startDetached starts the daemon detached, from the running binary.
func startDetached(dir string) (<-chan struct{}, error) {
	exe, err := platform.Executable()
	if err != nil {
		return nil, err
	}
	return client.StartDetached(exe)(dir)
}
