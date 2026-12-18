package cli

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/leobsst/frankenmanager/internal/client"
	"github.com/leobsst/frankenmanager/internal/core/access"
	"github.com/leobsst/frankenmanager/internal/core/buckets"
	"github.com/leobsst/frankenmanager/internal/core/caserver"
	"github.com/leobsst/frankenmanager/internal/core/cron"
	"github.com/leobsst/frankenmanager/internal/core/dashboard"
	"github.com/leobsst/frankenmanager/internal/core/desktop"
	"github.com/leobsst/frankenmanager/internal/core/dns"
	"github.com/leobsst/frankenmanager/internal/core/dnswatcher"
	"github.com/leobsst/frankenmanager/internal/core/docker"
	"github.com/leobsst/frankenmanager/internal/core/domains"
	"github.com/leobsst/frankenmanager/internal/core/env"
	"github.com/leobsst/frankenmanager/internal/core/events"
	"github.com/leobsst/frankenmanager/internal/core/mail"
	"github.com/leobsst/frankenmanager/internal/core/ssl"
	"github.com/leobsst/frankenmanager/internal/core/stack"
	"github.com/leobsst/frankenmanager/internal/core/store"
	"github.com/leobsst/frankenmanager/internal/core/workers"
	"github.com/leobsst/frankenmanager/internal/daemon"
	"github.com/leobsst/frankenmanager/internal/i18n"
	"github.com/leobsst/frankenmanager/internal/platform"
	"github.com/leobsst/frankenmanager/internal/version"
	"github.com/leobsst/frankenmanager/web"
)

func newDaemonCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "daemon",
		Short: i18n.T("Run, start, stop or check the API of the dashboard."),
		Long: i18n.T(`Run, start, stop or check the API of the dashboard.

The daemon serves it on a Unix socket of the data directory (daemon.sock, for
this user only) and on 127.0.0.1:DASHBOARD_PORT, where the access token of
daemon.token is required. The actions run one at a time.

Examples:
    frankenmanager daemon start    # Start it in the background
    frankenmanager daemon status   # Check whether it runs, and its version
    frankenmanager daemon stop
    frankenmanager daemon run      # Run it in the foreground (services)`),
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	run := &cobra.Command{
		Use:   "run",
		Short: i18n.T("Run the daemon in the foreground, until interrupted."),
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return a.runDaemon(ctx)
		},
	}
	start := &cobra.Command{
		Use:   "start",
		Short: i18n.T("Start the daemon in the background, or replace one of another version."),
		Args:  noArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return a.daemonStart(cmd.Context()) },
	}
	stop := &cobra.Command{
		Use:   "stop",
		Short: i18n.T("Stop the daemon."),
		Args:  noArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return a.daemonStop(cmd.Context()) },
	}
	status := &cobra.Command{
		Use:   "status",
		Short: i18n.T("Show whether the daemon runs, and its version."),
		Args:  noArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return a.daemonStatus(cmd.Context()) },
	}
	password := &cobra.Command{
		Use:   "password",
		Short: i18n.T("Set the password of the dashboard (required for the remote access)."),
		Args:  noArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return a.dashboardPassword(cmd.Context()) },
	}
	cmd.AddCommand(run, start, stop, status, password)
	return cmd
}

// ensureDaemon returns the client of the daemon of this release, starting
// or replacing it when needed.
func (a *app) ensureDaemon(ctx context.Context, dir string) (*client.Client, client.Started, error) {
	return client.Ensure(ctx, dir, version.Version, a.deps.StartDaemon)
}

func (a *app) daemonStart(ctx context.Context) error {
	dir, err := a.projectDir()
	if err != nil {
		return err
	}
	e, err := a.loadEnv(dir)
	if err != nil {
		return err
	}
	_, what, err := a.ensureDaemon(ctx, dir)
	if err != nil {
		return err
	}
	url := "http://127.0.0.1:" + e.Get(env.DashboardPortKey)
	if !dashboard.Enabled(e) {
		url = i18n.T("dashboard turned off")
	}
	switch what {
	case client.AlreadyRunning:
		a.log.Info(i18n.Tf("The daemon is already running: %s", url))
	case client.Replaced:
		a.log.Success(i18n.Tf("Daemon replaced by version %s: %s", version.Version, url))
	default:
		a.log.Success(i18n.Tf("Daemon started: %s", url))
	}
	return nil
}

func (a *app) daemonStop(ctx context.Context) error {
	dir, err := a.projectDir()
	if err != nil {
		return err
	}
	// A daemon handed to the service manager would be relaunched: the
	// service goes, until the next command that needs the daemon
	stopped := false
	if svc, err := a.deps.DaemonService(dir); err == nil {
		stopped = svc.Stop(ctx)
	}
	if err := client.New(dir).Stop(ctx); err != nil && (!stopped || !errors.Is(err, client.ErrNotRunning)) {
		return err
	}
	a.log.Success(i18n.T("Daemon stopped."))
	return nil
}

func (a *app) daemonStatus(ctx context.Context) error {
	dir, err := a.projectDir()
	if err != nil {
		return err
	}
	v, err := client.New(dir).Version(ctx)
	if err != nil {
		a.log.Info(i18n.T("The daemon is not running."))
		return nil
	}
	a.log.Info(i18n.Tf("The daemon is running (version %s).", v))
	if v != version.Version {
		a.log.Warning(i18n.Tf("This CLI is version %s: run 'frankenmanager daemon start' to replace it.", version.Version))
	}
	return nil
}

// runDaemon serves the API until ctx is done.
func (a *app) runDaemon(ctx context.Context) error {
	// Started by the service manager or from sudo, the PATH may lack mkcert
	// and docker
	_ = os.Setenv("PATH", platform.ToolPath(os.Getenv("PATH")))
	dir, err := a.projectDir()
	if err != nil {
		return err
	}
	e, err := a.loadEnv(dir)
	if err != nil {
		return err
	}
	port, err := strconv.Atoi(e.Get(env.DashboardPortKey))
	if err != nil {
		return err
	}
	token, err := daemon.LoadToken(dir)
	if err != nil {
		return err
	}
	// The socket first: it tells a daemon already running
	socketPath := filepath.Join(dir, daemon.SocketFile)
	socket, err := listenSocket(socketPath)
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(socketPath) }()
	httpsPort := dashboard.HTTPSPort(e)
	openLocal := func() (local, dash net.Listener, err error) {
		local, err = net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err != nil {
			return nil, nil, err
		}
		a.log.Success(i18n.Tf("Dashboard API listening on http://%s (token: %s)", local.Addr(), filepath.Join(dir, daemon.TokenFile)))
		// The dashboard behind https://frankenmanager.test: HTTPS on 127.0.0.1,
		// which a page served over HTTPS may call
		dash, err = a.listenDashboard(ctx, dir, httpsPort)
		if err != nil {
			a.log.Warning(i18n.Tf("Dashboard HTTPS on 127.0.0.1 is off: %v", err))
			return local, nil, nil
		}
		a.log.Success(i18n.Tf("Dashboard listening on https://%s", dash.Addr()))
		return local, dash, nil
	}
	var local, dash net.Listener
	if !dashboard.Enabled(e) {
		a.log.Info(i18n.T("The dashboard is turned off (DASHBOARD_ENABLED): only the CLI reaches the daemon."))
	} else if local, dash, err = openLocal(); err != nil {
		_ = socket.Close()
		return err
	}
	a.log.Info(i18n.Tf("CLI socket: %s", socketPath))
	// The background processes of earlier releases: the daemon serves the
	// LAN DNS server and shares the root CA itself now
	if w, err := a.deps.Watcher(dir); err == nil {
		w.Stop(ctx)
	}
	caserver.StopSharing(dir)
	h := &daemonHosts{dns: &dnswatcher.Host{DataDir: dir, Log: a.errOut}, ca: &caserver.Host{},
		mail: &mail.Host{Log: a.errOut},
		cron: &cron.Host{DataDir: dir, Log: a.errOut, OpenStore: func() (*store.Store, error) { return a.openStore(dir) }}}
	defer h.dns.Stop()
	defer h.ca.Stop()
	defer h.mail.Stop()
	defer h.cron.Stop()
	if h.dns.Apply(e) {
		a.log.Info(i18n.T("LAN DNS server started."))
	}

	dnsServer := &inProcessDNS{host: h.dns, dir: dir}
	mailServer := &inProcessMail{host: h.mail, dir: dir}
	srv := daemon.New(func(log events.Log) (*daemon.Workspace, error) {
		return a.workspace(dir, dnsServer, mailServer, h.ca, h.cron, log)
	}, token, port, version.Version)
	// The dashboards show a message as soon as it is kept
	h.mail.Saved = func(m mail.Summary) { srv.Bus.Publish("mail", map[string]string{"id": m.ID}) }
	// And as soon as a mail client reads or deletes one
	h.mail.Changed = func() { srv.Bus.Publish("mail", map[string]string{}) }
	srv.MailError = h.mail.Err
	// As soon as a scheduled task starts or ends
	h.cron.Changed = func(task int64) { srv.Bus.Publish("cron", map[string]int64{"id": task}) }
	h.cron.Start()
	if settings, err := mailSettings(dir); err != nil {
		a.log.Warning(i18n.Tf("Mail server is off: %v", err))
	} else if h.mail.Apply(settings) {
		a.log.Info(i18n.Tf("Mail server started on %s.", settings.Addr))
		if settings.IMAPAddr != "" {
			a.log.Info(i18n.Tf("IMAP server started on %s.", settings.IMAPAddr))
		}
	}
	srv.OpenStore = func() (*store.Store, error) { return a.openStore(dir) }
	srv.LoadAccess = func() (daemon.AccessConfig, error) { return loadAccess(dir) }
	srv.RemoteCert = func(cfg daemon.AccessConfig) (string, string, error) { return a.remoteCert(ctx, dir, cfg) }
	srv.OpenLocal = openLocal
	srv.ReloadLanguage = followLanguage(a.deps.Language)
	srv.LANIP = a.deps.LANIP
	srv.InterfaceIPs = func() []string {
		var ips []string
		for _, addr := range dns.InterfaceIPs() {
			ips = append(ips, addr.IP)
		}
		return ips
	}
	srv.RootCAPath = func(ctx context.Context) (string, error) { return ssl.RootCAPath(ctx, a.deps.Command) }
	srv.Ask, srv.CanAsk = desktop.Ask, desktop.Available
	srv.Logf = func(format string, args ...any) { fmt.Fprintf(a.errOut, format+"\n", args...) }
	srv.UI = web.Dashboard()
	srv.HTTPSPort = httpsPort
	srv.Updater = a.deps.Updater(dir, a.log)
	srv.CanInstallUpdate = desktop.CanRunAsAdmin
	srv.InstallUpdate = func(version string) error { return installUpdate(dir, version) }
	err = srv.Serve(ctx, socket, local, dash)
	a.log.Info(i18n.T("Dashboard API stopped."))
	return err
}

// listenDashboard listens in HTTPS on 127.0.0.1:port with the certificate
// of the remote access, generated with mkcert for 127.0.0.1 and localhost
// among others (an own DASHBOARD_TLS_CERT may not name them: not used here).
func (a *app) listenDashboard(ctx context.Context, dir string, port int) (net.Listener, error) {
	certFile, keyFile, err := a.remoteCert(ctx, dir, daemon.AccessConfig{})
	if err != nil {
		return nil, err
	}
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, err
	}
	return tls.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)),
		&tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}})
}

// listenSocket listens on the Unix socket path, readable by the user only.
// A socket left by a daemon that did not stop cleanly is replaced; one that
// answers means a daemon already runs.
func listenSocket(path string) (net.Listener, error) {
	if conn, err := net.Dial("unix", path); err == nil {
		_ = conn.Close()
		return nil, i18n.Errorf("A daemon is already running (%s).", path)
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = ln.Close()
		return nil, err
	}
	return ln, nil
}

// daemonHosts are what the daemon runs in its own process.
type daemonHosts struct {
	dns  *dnswatcher.Host
	ca   *caserver.Host
	mail *mail.Host
	cron *cron.Host
}

// workspace opens the configuration, the database and the services of dir
// for the daemon, reporting to log, with the dependencies of the commands:
// dnsServer is its LAN DNS server, mailServer its mail server, ca shares
// the root CA, cronHost runs the scheduled tasks (nil outside the daemon).
func (a *app) workspace(dir string, dnsServer stack.DNS, mailServer stack.Mail, ca *caserver.Host,
	cronHost *cron.Host, log events.Log) (*daemon.Workspace, error) {
	e, _, err := env.Open(dir)
	if err != nil {
		return nil, err
	}
	s, err := a.openStore(dir)
	if err != nil {
		return nil, err
	}
	d := docker.New(dir, log)
	d.Runner = a.deps.Docker
	hostsFile := a.deps.Hosts(log)
	certs := func(certsDir string) (stack.Certs, error) {
		m, err := ssl.New(certsDir, log)
		if err != nil {
			return nil, err
		}
		m.Run = a.deps.Command
		m.Provided = stack.ProvidedCertificates(s)
		return m, nil
	}
	st := &stack.Service{Dir: dir, Env: e, Store: s, Docker: d, Hosts: hostsFile, Certs: certs,
		DNS: dnsServer, Mail: mailServer, Log: log}
	caddyDir := e.ResolveDir("CADDY_DIR", "./caddy", dir)
	return &daemon.Workspace{
		Dir: dir, Env: e, Store: s, Stack: st,
		Domains: func() *domains.Service {
			return &domains.Service{Dir: dir, CaddyDir: caddyDir, Env: e, Store: s, Docker: d, Hosts: hostsFile,
				Certs: func() (domains.Certs, error) { return certs(e.CertsDir(dir)) }, Log: log}
		},
		Buckets: func(ctx context.Context) (*buckets.Service, error) {
			g, err := buckets.Open(ctx, e)
			if err != nil {
				return nil, err
			}
			return &buckets.Service{Dir: dir, Env: e, Store: s, Hosts: hostsFile, Garage: g, Log: log}, nil
		},
		Workers: func() (*workers.Service, error) {
			customPath, err := stack.ProjectPath(e, s)
			if err != nil {
				return nil, err
			}
			return &workers.Service{Dir: dir, Env: e, Store: s, Docker: d, ProjectPath: customPath, Log: log}, nil
		},
		Cron:     &cron.Service{Dir: dir, Store: s, Host: cronHost, Log: log},
		OpenMail: func() (*mail.Store, error) { return mail.Open(e.ResolveDir(mail.DirKey, mail.DefaultDir, dir)) },
		CA: ca.Sharing(dir, func(ctx context.Context) (string, error) {
			return ssl.RootCAPath(ctx, a.deps.Command)
		}, a.deps.LANIP),
		Close: s.Close,
	}, nil
}

// dashboardPassword asks the new password of the dashboard twice, without
// showing it, then stores its hash: every device is signed out.
func (a *app) dashboardPassword(ctx context.Context) error {
	fmt.Fprint(a.errOut, i18n.T("New dashboard password: "))
	pw, err := a.deps.ReadPassword()
	fmt.Fprintln(a.errOut)
	if err != nil {
		return err
	}
	fmt.Fprint(a.errOut, i18n.T("Confirm the password: "))
	again, err := a.deps.ReadPassword()
	fmt.Fprintln(a.errOut)
	if err != nil {
		return err
	}
	if pw != again {
		return i18n.NewError("The passwords differ.")
	}
	if len([]rune(pw)) < access.MinPasswordLength {
		return i18n.Errorf("The password needs at least %d characters.", access.MinPasswordLength)
	}
	return a.configSet(ctx, env.DashboardPasswordKey, &pw)
}
