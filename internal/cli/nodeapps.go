package cli

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/leobsst/frankenmanager/internal/core/domains"
	"github.com/leobsst/frankenmanager/internal/core/node"
	"github.com/leobsst/frankenmanager/internal/core/store"
	"github.com/leobsst/frankenmanager/internal/i18n"
)

// nodeFlags adds the options of a Node.js app, but its directory.
func nodeFlags(f *pflag.FlagSet, app *domains.NodeInput) {
	f.StringVar(&app.Version, "node-version", "", i18n.Tf("Node.js version of the app (%s)", strings.Join(node.Supported, ", ")))
	f.StringVar(&app.Command, "command", "", i18n.T("Command that starts the Node.js app"))
	f.IntVar(&app.Port, "port", 0, i18n.T("Port the Node.js app listens on, handed as PORT (default: a free one)"))
}

// addNodeApp adds a domain served by a Node.js project.
func (a *app) addNodeApp(ctx context.Context, names []string, in domains.NodeInput, forceSSL bool) error {
	dir, _, err := a.prepare()
	if err != nil {
		return err
	}
	var res domains.NodeResult
	err = a.runOp(ctx, dir, http.MethodPost, "/api/v1/hosts", addHostRequest{Domains: names, Node: &in, ForceSSL: forceSSL}, &res)
	if err != nil || res.App == nil {
		return reported(err)
	}
	a.con.Println()
	a.log.Success(i18n.T("Node.js app added successfully!"))
	a.nodeAppInfo(*res.App)
	return nil
}

// nodeAppInfo prints how an app runs, and where to read what it says: its
// first start installs its dependencies.
func (a *app) nodeAppInfo(app store.NodeApp) {
	a.log.Info(fmt.Sprintf("  - https://%s -> %s (Node.js %s, PORT=%d)", app.Domain, app.Directory, app.Version, app.Port))
	a.log.Info("    " + app.Command)
	a.log.Info(i18n.Tf("Logs: docker logs -f %s", node.ContainerName(app.Domain)))
}

func newSetNodeCmd(a *app) *cobra.Command {
	var in domains.NodeInput
	cmd := &cobra.Command{
		Use:   "set-node DOMAIN",
		Short: i18n.T("Change how a Node.js app runs: its version, command, directory or port."),
		Long: i18n.T(`Change how a Node.js app runs: its version, command, directory or port.

The options left out are unchanged. The container of the app is recreated.

Examples:
    frankenmanager set-node "nuxt.test" --node-version 24
    frankenmanager set-node "api.test" --command "npm run start:dev"`),
		Args: rangeArgs(1, "DOMAIN"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if in == (domains.NodeInput{}) {
				return usageError{i18n.Errorf("Missing option '%s'.", "--node-version, --command, --root, --port")}
			}
			dir, _, err := a.prepare()
			if err != nil {
				return err
			}
			var res domains.NodeResult
			err = a.runOp(cmd.Context(), dir, http.MethodPut, "/api/v1/hosts/"+url.PathEscape(args[0])+"/node", in, &res)
			if err != nil || res.App == nil {
				return reported(err)
			}
			a.con.Println()
			a.log.Success(i18n.T("Node.js app updated successfully!"))
			a.nodeAppInfo(*res.App)
			return nil
		},
	}
	nodeFlags(cmd.Flags(), &in)
	cmd.Flags().StringVar(&in.Directory, "root", "", i18n.T("Directory of the project, relative to the project path"))
	return cmd
}
