package cli

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/leobsst/frankenmanager/internal/core/dashboard"
	"github.com/leobsst/frankenmanager/internal/core/env"
	"github.com/leobsst/frankenmanager/internal/i18n"
	"github.com/leobsst/frankenmanager/internal/platform"
)

func newDashboardCmd(a *app) *cobra.Command {
	var printOnly bool
	cmd := &cobra.Command{
		Use:   "dashboard",
		Short: i18n.T("Open the dashboard in the browser."),
		Long: i18n.T(`Open the dashboard in the browser.

The dashboard answers at https://frankenmanager.test, and at
https://<CLI_ALIAS>.test (https://fkm.test by default), on this machine
only: these names are not given to the LAN DNS server, and the page signs in
by calling the daemon on 127.0.0.1, which no other device reaches. This
command opens it signed in, with a one-time launch code valid for a minute.
Opened otherwise (a bookmark, a typed address), the page signs in once you
allow it in a window of this machine, or with the password. The session then
lasts up to a year without use.

Before the stack runs, the dashboard answers at
https://127.0.0.1:DASHBOARD_HTTPS_PORT. From another device, use the remote
access (DASHBOARD_ACCESS), with the password.

Examples:
    frankenmanager dashboard           # Open it
    frankenmanager dashboard --print   # Print its address, with a launch code`),
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return a.openDashboard(cmd.Context(), printOnly) },
	}
	cmd.Flags().BoolVar(&printOnly, "print", false, i18n.T("Print the address without opening the browser"))
	return cmd
}

func (a *app) openDashboard(ctx context.Context, printOnly bool) error {
	dir, err := a.projectDir()
	if err != nil {
		return err
	}
	e, err := a.loadEnv(dir)
	if err != nil {
		return err
	}
	if !dashboard.Enabled(e) {
		return i18n.Errorf("The dashboard is turned off: turn it on with 'frankenmanager configuration set %s true'.", env.DashboardEnabledKey)
	}
	// The daemon serves the dashboard: started if it does not run
	c, _, err := a.ensureDaemon(ctx, dir)
	if err != nil {
		return err
	}
	url := a.dashboardURL(e, dir)
	// The page signs in with a one-time code, made over the socket and
	// passed in the fragment of its URL, which no server receives
	launch := url
	if code, err := c.LaunchCode(ctx); err != nil {
		a.log.Warning(i18n.Tf("No launch code (%v): the dashboard will not sign in by itself.", err))
	} else {
		launch = url + "#launch=" + code
	}
	if printOnly {
		a.log.Success(i18n.Tf("Dashboard: %s", launch))
		if launch != url {
			a.log.Info(i18n.T("This address signs in once, within a minute."))
		}
		return nil
	}
	a.log.Success(i18n.Tf("Dashboard: %s", url))
	cmd := platform.OpenURLCommand(launch)
	platform.AsRealUser(cmd)
	if err := cmd.Start(); err != nil {
		a.log.Warning(i18n.Tf("Could not open the browser (%v): open this address within a minute: %s", err, launch))
		return nil
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// dashboardURL is the first dashboard name the reverse proxy serves (the
// stack runs, started by a release that made its certificate, and no
// registered host takes it), the HTTPS listener of the daemon otherwise.
func (a *app) dashboardURL(e *env.Env, dir string) string {
	names := dashboard.Domains(e)
	if st, err := a.openStore(dir); err == nil {
		if available, err := dashboard.Available(e, st); err == nil {
			names = available
		}
		_ = st.Close()
	}
	webPort := e.Get("WEB_HTTPS_PORT")
	up := false
	if conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", webPort), 300*time.Millisecond); err == nil {
		_ = conn.Close()
		up = true
	}
	for _, name := range names {
		if _, err := os.Stat(filepath.Join(e.CertsDir(dir), name+".pem")); err != nil || !up {
			continue
		}
		if webPort == "" || webPort == "443" {
			return "https://" + name + "/"
		}
		return "https://" + net.JoinHostPort(name, webPort) + "/"
	}
	return "https://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(dashboard.HTTPSPort(e))) + "/"
}
