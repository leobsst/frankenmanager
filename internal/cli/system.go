package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/skip2/go-qrcode"
	"github.com/spf13/cobra"

	"github.com/leobsst/frankenmanager/internal/core/caddyfile"
	"github.com/leobsst/frankenmanager/internal/core/caserver"
	"github.com/leobsst/frankenmanager/internal/core/privilege"
	"github.com/leobsst/frankenmanager/internal/core/resources"
	"github.com/leobsst/frankenmanager/internal/core/ssl"
	"github.com/leobsst/frankenmanager/internal/i18n"
	"github.com/leobsst/frankenmanager/internal/platform"
	"github.com/leobsst/frankenmanager/internal/ui"
)

// yesNo is how the status tables show a boolean.
func yesNo(b bool) string {
	if b {
		return i18n.T("Yes")
	}
	return i18n.T("No")
}

// --- setup -------------------------------------------------------------------

func newSetupCmd(a *app) *cobra.Command {
	var remove, status, installMkcert bool
	cmd := &cobra.Command{
		Use:   "setup",
		Short: i18n.T("Configure FrankenManager for passwordless operation."),
		Long: i18n.T(`Configure FrankenManager for passwordless operation.

This command sets up the system to allow FrankenManager to:
- Modify /etc/hosts without requiring a password each time
- On Linux, serve the LAN DNS server on port 53 without root (setcap)
- Optionally install mkcert for SSL certificate generation

Run with sudo for initial setup:
    sudo frankenmanager setup

To also install mkcert:
    sudo frankenmanager setup --install-mkcert

To check current status:
    frankenmanager setup --status

To remove configuration:
    sudo frankenmanager setup --remove`),
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			switch {
			case status:
				return a.setupStatus(cmd.Context())
			case remove:
				return a.setupRemove(cmd.Context())
			default:
				return a.setup(cmd.Context(), installMkcert)
			}
		},
	}
	f := cmd.Flags()
	f.BoolVarP(&remove, "remove", "r", false, i18n.T("Remove privilege configuration"))
	f.BoolVarP(&status, "status", "s", false, i18n.T("Show current configuration status"))
	f.BoolVarP(&installMkcert, "install-mkcert", "m", false, i18n.T("Install mkcert for SSL certificates"))
	return cmd
}

// setupStatus shows the data directory, privilege and dependency status.
func (a *app) setupStatus(ctx context.Context) error {
	p := a.deps.Privilege(a.log)
	m := a.deps.Mkcert(a.log)
	status := p.Status(ctx)
	dir, err := platform.DataDir()
	if err != nil {
		return err
	}
	_, statErr := os.Stat(filepath.Join(dir, resources.InitializedMarker))

	settings := []ui.Column{{Header: i18n.T("Setting"), Color: ui.Cyan}, {Header: i18n.T("Value"), Color: ui.Green}}
	a.con.PrintTable(ui.Table{Title: i18n.T("Data Directory"), Columns: settings, Rows: [][]string{
		{i18n.T("Location"), dir},
		{i18n.T("Mode"), i18n.T("Production")},
		{i18n.T("Initialized"), yesNo(statErr == nil)},
	}})
	a.con.Println()

	rows := [][]string{
		{i18n.T("Platform"), status.Platform},
		{i18n.T("Running as Admin/Root"), yesNo(status.IsAdmin)},
		{i18n.T("Helper Script Installed"), yesNo(status.HelperInstalled)},
	}
	if status.Platform != "windows" {
		rows = append(rows, []string{i18n.T("Sudoers Configured"), yesNo(status.SudoersConfigured)})
	}
	rows = append(rows, []string{i18n.T("Passwordless Available"), yesNo(status.PasswordlessAvailable)})
	if p.BindPortNeeded() {
		exe, err := platform.Executable()
		rows = append(rows, []string{i18n.T("Port 53 Allowed (LAN DNS)"), yesNo(err == nil && p.CanBindPort(ctx, exe))})
	}
	a.con.PrintTable(ui.Table{Title: i18n.T("Privilege Configuration Status"), Columns: settings, Rows: rows})
	a.con.Println()

	mkcertStatus := i18n.T("Not installed")
	if m.IsInstalled() {
		mkcertStatus = i18n.T("Installed")
	}
	a.con.PrintTable(ui.Table{Title: i18n.T("Dependencies Status"), Columns: []ui.Column{
		{Header: i18n.T("Dependency"), Color: ui.Cyan}, {Header: i18n.T("Status"), Color: ui.Green},
	}, Rows: [][]string{{"mkcert", mkcertStatus}}})

	if !status.Configured || !m.IsInstalled() {
		a.log.Info("")
		a.log.Info(i18n.T("To complete setup, run:"))
		a.log.Info("  sudo frankenmanager setup")
	}
	return nil
}

// setup installs the privilege configuration (replacing an outdated
// helper script) and mkcert's CA, installing mkcert when asked.
func (a *app) setup(ctx context.Context, installMkcert bool) error {
	p := a.deps.Privilege(a.log)
	m := a.deps.Mkcert(a.log)
	a.log.Info(i18n.T("Setting up FrankenManager..."))
	a.log.Info("")

	install := !p.Configured()
	if !install && !p.UpToDate() {
		// A helper installed by an earlier release cannot remove entries on
		// Linux
		a.log.Info(i18n.T("Updating the hosts helper script..."))
		install = true
	}
	if install {
		if err := p.Setup(ctx); err != nil {
			a.log.Error(err.Error())
			return exitError(1)
		}
	} else {
		a.log.Info(i18n.T("Privilege escalation is already configured."))
	}
	a.grantBindPort(ctx, p)
	a.log.Info("")

	switch {
	case m.IsInstalled():
		a.log.Info(i18n.T("mkcert is already installed."))
		m.SetupCA(ctx)
	case installMkcert:
		a.log.Info(i18n.T("Installing mkcert..."))
		if m.Install(ctx) {
			m.SetupCA(ctx)
		} else {
			a.log.Warning(i18n.T("mkcert installation failed. You can install it manually:"))
			a.log.Info(m.Instructions())
		}
	default:
		a.log.Info(i18n.T("mkcert is not installed."))
		a.log.Info(i18n.T("To install mkcert automatically, run:"))
		a.log.Info("  sudo frankenmanager setup --install-mkcert")
		a.log.Info("")
		a.log.Info(i18n.T("Or install manually:"))
		a.log.Info(m.Instructions())
	}
	a.ensureAlias()
	a.log.Info("")
	a.log.Success(i18n.T("Setup complete!"))
	return nil
}

// grantBindPort lets the binary bind port 53 for the LAN DNS server
// (Linux); a failure is only a warning, the rest of the setup still works.
func (a *app) grantBindPort(ctx context.Context, p *privilege.Manager) {
	if !p.BindPortNeeded() {
		return
	}
	exe, err := platform.Executable()
	if err == nil {
		err = p.GrantBindPort(ctx, exe)
	}
	if err != nil {
		a.log.Warning(i18n.Tf("The LAN DNS server will not be able to use port 53: %s", err.Error()))
		return
	}
	a.log.Success(i18n.T("The LAN DNS server may use port 53."))
}

// setupRemove removes the privilege configuration.
func (a *app) setupRemove(ctx context.Context) error {
	p := a.deps.Privilege(a.log)
	a.log.Info(i18n.T("Removing privilege escalation configuration..."))
	a.log.Info("")
	if exe, err := platform.Executable(); err == nil && p.RevokeBindPort(ctx, exe) {
		a.log.Success(i18n.T("Port 53 permission removed"))
	}
	if !p.Configured() {
		a.log.Info(i18n.T("Privilege escalation is not configured. Nothing to remove."))
		return nil
	}
	if err := p.Remove(); err != nil {
		a.log.Error(err.Error())
		return exitError(1)
	}
	return nil
}

// --- trust-ca ----------------------------------------------------------------

func newTrustCACmd(a *app) *cobra.Command {
	var port int
	cmd := &cobra.Command{
		Use:   "trust-ca ACTION",
		Short: i18n.T("Serve the local mkcert root CA over the LAN so other devices can trust it."),
		Long: i18n.T(`Serve the local mkcert root CA over the LAN so other devices can trust it.

Off by default. Turn it on temporarily when you need another device on
your network to trust your local .test domains, then turn it off again.
Only the public root CA is served - never its private key.

ACTION: on, off, or status.

Examples:
    frankenmanager trust-ca on              # Start sharing on the default port
    frankenmanager trust-ca on --port 9443   # Start sharing on a custom port
    frankenmanager trust-ca status           # Check whether sharing is active
    frankenmanager trust-ca off              # Stop sharing`),
		Args: rangeArgs(1, "ACTION"),
		RunE: func(cmd *cobra.Command, args []string) error {
			switch args[0] {
			case "on":
				return a.trustCAOn(cmd.Context(), port)
			case "off":
				return a.trustCAOff()
			case "status":
				return a.trustCAStatus()
			}
			a.con.Println(a.con.Color(ui.Red, i18n.Tf("Unknown action '%s'. Use on, off, or status.", args[0])))
			return exitError(1)
		},
	}
	cmd.Flags().IntVarP(&port, "port", "p", caserver.DefaultPort, i18n.T("Port to serve the root CA on (default 9080)"))
	return cmd
}

// caSharing returns the root CA sharing of dir.
func (a *app) caSharing(dir string) caserver.Sharing {
	return caserver.Sharing{
		Dir:    dir,
		RootCA: func(ctx context.Context) (string, error) { return ssl.RootCAPath(ctx, a.deps.Command) },
		Start:  a.deps.ShareCA, Stop: a.deps.StopCA, State: a.deps.CAState, LANIP: a.deps.LANIP,
	}
}

// qrASCII renders data as a QR code in cp437 characters (no-break space,
// upper and lower half, full block), with a 1-module border.
func qrASCII(data string) (string, error) {
	q, err := qrcode.New(data, qrcode.Medium)
	if err != nil {
		return "", err
	}
	q.DisableBorder = true
	bitmap := q.Bitmap()
	n := len(bitmap)
	const border = 1
	dark := func(r, c int) int {
		if r < 0 || c < 0 || r >= n || c >= n || !bitmap[r][c] {
			return 0
		}
		return 1
	}
	codes := []string{"\u00a0", "▀", "▄", "█"}
	var b strings.Builder
	for r := -border; r < n+border; r += 2 {
		for c := -border; c < n+border; c++ {
			b.WriteString(codes[dark(r, c)+dark(r+1, c)<<1])
		}
		b.WriteByte('\n')
	}
	return b.String(), nil
}

func (a *app) trustCAOn(ctx context.Context, port int) error {
	dir, err := a.projectDir()
	if err != nil {
		return err
	}
	url, err := a.caSharing(dir).On(ctx, port)
	if err != nil {
		return err
	}
	a.log.Success(i18n.Tf("Root CA is now shared at %s", url))
	qr, err := qrASCII(url)
	if err != nil {
		return err
	}
	a.con.Println(qr)
	a.log.Info(i18n.T("Scan the QR code (or open that URL in a browser) on the other device " +
		"to download rootCA.pem."))
	a.log.Info(i18n.T(`iOS: install the profile even though it shows "Not Verified" (normal for any ` +
		"manually-installed CA) - then you MUST also go to Settings > General > About > " +
		`Certificate Trust Settings and enable full trust for "FrankenManager Local ` +
		`Development CA". Without that last toggle, HTTPS warnings keep appearing.`))
	a.log.Info(i18n.T("Android: trust is granted automatically as soon as the certificate is installed."))
	a.log.Warning(i18n.T("Anyone on your network can reach this port while sharing is on. " +
		"Run `frankenmanager trust-ca off` once other devices have installed it."))
	return nil
}

func (a *app) trustCAOff() error {
	dir, err := a.projectDir()
	if err != nil {
		return err
	}
	if err := a.caSharing(dir).Off(); err != nil {
		return err
	}
	a.log.Success(i18n.T("Root CA sharing stopped."))
	return nil
}

func (a *app) trustCAStatus() error {
	dir, err := a.projectDir()
	if err != nil {
		return err
	}
	url, ok := a.caSharing(dir).Status()
	if !ok {
		a.log.Info(i18n.T("Root CA sharing is currently OFF."))
		return nil
	}
	a.log.Info(i18n.Tf("Root CA sharing is ON at %s", url))
	return nil
}

// --- reset -------------------------------------------------------------------

func newResetCmd(a *app) *cobra.Command {
	var db, caddyfiles bool
	cmd := &cobra.Command{
		Use:   "reset",
		Short: i18n.T("Reset FrankenManager configuration and/or custom Caddyfiles."),
		Long: i18n.T(`Reset FrankenManager configuration and/or custom Caddyfiles.

This command allows you to reset specific components of FrankenManager.
The server must be stopped before running this command.

NOTE: This does NOT affect your MariaDB database data.

Examples:
    frankenmanager reset --db                 # Reset domain list configuration
    frankenmanager reset --caddyfiles         # Reset only custom Caddyfiles
    frankenmanager reset --db --caddyfiles    # Reset both`),
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return a.reset(cmd.Context(), db, caddyfiles) },
	}
	f := cmd.Flags()
	f.BoolVar(&db, "db", false, i18n.T("Reset FrankenManager configuration (domain list) (alias: --database)"))
	f.BoolVar(&db, "database", false, i18n.T("Reset FrankenManager configuration (domain list)"))
	_ = f.MarkHidden("database")
	f.BoolVar(&caddyfiles, "caddyfiles", false, i18n.T("Reset custom Caddyfiles (alias: --caddy)"))
	f.BoolVar(&caddyfiles, "caddy", false, i18n.T("Reset custom Caddyfiles"))
	_ = f.MarkHidden("caddy")
	return cmd
}

// errAborted reports that the input ended at a prompt.
var errAborted = errors.New("aborted")

// confirm asks a yes/no question, no by default. The English answers are
// accepted in every language, the French ones (o, oui, non) too.
func (a *app) confirm(question string) (bool, error) {
	in := bufio.NewReader(a.deps.Stdin)
	for {
		fmt.Fprint(a.out, i18n.Tf("%s [y/N]: ", question))
		line, err := in.ReadString('\n')
		if err != nil && (line == "" || !errors.Is(err, io.EOF)) {
			return false, errAborted
		}
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "y", "yes", "o", "oui":
			return true, nil
		case "", "n", "no", "non":
			return false, nil
		}
		fmt.Fprintln(a.out, i18n.T("Error: invalid input"))
	}
}

// reset clears the domain list and/or the site files, once confirmed.
// Neither the database servers' data nor the settings table are touched.
func (a *app) reset(ctx context.Context, db, caddyfiles bool) (err error) {
	if !db && !caddyfiles {
		a.log.Error(i18n.T("You must specify at least one option: --db or --caddyfiles"))
		return exitError(1)
	}
	dir, err := a.projectDir()
	if err != nil {
		return err
	}
	e, err := a.loadEnv(dir)
	if err != nil {
		return err
	}
	d := a.docker(dir)
	s, err := a.openStore(dir)
	if err != nil {
		return err
	}
	defer closeStore(s, &err)
	if running, err := a.isRunning(ctx, d, s); err != nil {
		return err
	} else if running {
		return i18n.Errorf("The server is currently running. " +
			"Please stop the server first with 'frankenmanager stop'.")
	}

	c := a.con
	sites := filepath.Join(e.ResolveDir("CADDY_DIR", "./caddy", dir), "sites")
	c.Println("\n", c.Bold(c.Color(ui.Yellow, i18n.T("⚠️  Warning: You are about to reset:"))))
	if db {
		c.Println(i18n.T("  • FrankenManager configuration (domain list)"))
	}
	if caddyfiles {
		c.Println(i18n.T("  • custom Caddyfiles"))
	}
	if db {
		c.Println("\n", c.Dim(i18n.T("Configuration reset will clear all registered domains from db.sqlite")))
		c.Println(c.Dim(i18n.T("Note: This does NOT affect your MariaDB database data")))
	}
	if caddyfiles {
		c.Println("\n", c.Dim(i18n.Tf("Caddyfiles reset will delete all files in: %s",
			filepath.Join(sites, "php-*")+", "+filepath.Join(sites, caddyfile.StaticDirName))))
	}
	c.Println("\n", c.Bold(c.Color(ui.Red, i18n.T("This action cannot be undone!"))), "\n")

	ok, err := a.confirm(i18n.T("Do you want to proceed?"))
	if errors.Is(err, errAborted) {
		// A newline, then Aborted!, both on stderr
		fmt.Fprintln(a.errOut)
		fmt.Fprintln(a.errOut, i18n.T("Aborted!"))
		return exitError(1)
	}
	if !ok {
		a.log.Info(i18n.T("Reset cancelled."))
		return nil
	}

	err = func() error {
		if db {
			a.log.Info(i18n.T("Resetting FrankenManager configuration..."))
			if err := s.Reset(); err != nil {
				return err
			}
			a.log.Success(i18n.T("Configuration reset successfully!"))
		}
		if caddyfiles {
			a.log.Info(i18n.T("Resetting custom Caddyfiles..."))
			deleted := 0
			files, err := filepath.Glob(filepath.Join(sites, "php-*", "*_Caddyfile"))
			if err != nil {
				return err
			}
			static, err := filepath.Glob(filepath.Join(sites, caddyfile.StaticDirName, "*_Caddyfile"))
			if err != nil {
				return err
			}
			files = append(files, static...)
			for _, f := range files {
				if err := os.Remove(f); err != nil {
					return err
				}
				deleted++
			}
			if deleted > 0 {
				a.log.Success(i18n.Tf("Deleted %d Caddyfile(s)", deleted))
			} else {
				a.log.Info(i18n.T("No custom Caddyfiles found to delete"))
			}
		}
		return nil
	}()
	if err != nil {
		a.log.Error(i18n.Tf("An error occurred during reset: %v", err))
		return exitError(1)
	}
	c.Println()
	a.log.Success(i18n.T("Reset completed successfully!"))
	return nil
}
