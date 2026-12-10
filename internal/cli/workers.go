package cli

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/leobsst/frankenmanager/internal/core/stack"
	"github.com/leobsst/frankenmanager/internal/core/store"
	"github.com/leobsst/frankenmanager/internal/core/workers"
	"github.com/leobsst/frankenmanager/internal/i18n"
	"github.com/leobsst/frankenmanager/internal/ui"
)

func newWorkerCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "worker",
		Short: i18n.T("Manage the workers of the PHP projects (queues, schedulers...)."),
		Long: i18n.T(`Manage the workers of the PHP projects: long-running commands (queue
consumers, schedulers...) that supervisord runs in the PHP container of
their domain, as the user of the container, restarted when they exit.

Turn them on with 'frankenmanager configuration set PHP_WORKERS true', then
restart the server with --build: the PHP images get supervisord. Their
output is in the logs of the dashboard and in caddy/log/workers/.

Examples:
    frankenmanager worker list
    frankenmanager worker add blog.test queue -- php artisan queue:work --tries=3
    frankenmanager worker add blog.test emails --processes 2 --dir blog -- php artisan queue:work --queue=emails
    frankenmanager worker restart blog.test queue
    frankenmanager worker remove blog.test queue`),
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	cmd.AddCommand(newWorkerListCmd(a), newWorkerAddCmd(a), newWorkerRemoveCmd(a))
	for _, action := range workers.Actions {
		short := map[string]string{
			"start":   i18n.T("Start the processes of a worker."),
			"stop":    i18n.T("Stop the processes of a worker."),
			"restart": i18n.T("Restart the processes of a worker."),
		}[action]
		cmd.AddCommand(&cobra.Command{
			Use:   action + " DOMAIN NAME",
			Short: short,
			Args:  cobra.ExactArgs(2),
			RunE: func(cmd *cobra.Command, args []string) error {
				return a.workerAction(cmd.Context(), args[0], args[1], action)
			},
		})
	}
	return cmd
}

func newWorkerListCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: i18n.T("List the workers and their state."),
		Args:  noArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return a.listWorkers(cmd.Context()) },
	}
}

func newWorkerAddCmd(a *app) *cobra.Command {
	var in workers.Input
	var noAutostart, noAutorestart bool
	cmd := &cobra.Command{
		Use:   "add DOMAIN NAME -- COMMAND...",
		Short: i18n.T("Add a worker to a PHP domain."),
		Long: i18n.T(`Add a worker to a PHP domain: COMMAND runs in the directory of the project
(the root of its site without public/), or in --dir, relative to the projects
root. NAME is unique in the domain: lowercase letters, digits, - and _.`),
		Args: cobra.MinimumNArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			in.Domain, in.Name, in.Command = args[0], args[1], strings.Join(args[2:], " ")
			autostart, autorestart := !noAutostart, !noAutorestart
			in.Autostart, in.Autorestart = &autostart, &autorestart
			return a.addWorker(cmd.Context(), in)
		},
	}
	cmd.Flags().StringVar(&in.Directory, "dir", "", i18n.T("Directory the command runs in, relative to the projects root"))
	cmd.Flags().IntVar(&in.Processes, "processes", 1, i18n.T("Number of processes"))
	cmd.Flags().BoolVar(&noAutostart, "no-autostart", false, i18n.T("Do not start it with its PHP container"))
	cmd.Flags().BoolVar(&noAutorestart, "no-autorestart", false, i18n.T("Do not start it again when it exits"))
	return cmd
}

func newWorkerRemoveCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "remove DOMAIN NAME",
		Short: i18n.T("Stop and remove a worker, with its logs."),
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := a.workerID(args[0], args[1])
			if err != nil {
				return err
			}
			dir, _, err := a.prepare()
			if err != nil {
				return err
			}
			return reported(a.runOp(cmd.Context(), dir, http.MethodPost, "/api/v1/workers/delete",
				map[string]any{"ids": []int64{id}}, nil))
		},
	}
}

// workerID returns the id of the worker NAME of DOMAIN.
func (a *app) workerID(domain, name string) (id int64, err error) {
	dir, err := a.projectDir()
	if err != nil {
		return 0, err
	}
	s, err := a.openStore(dir)
	if err != nil {
		return 0, err
	}
	defer closeStore(s, &err)
	list, err := s.Workers()
	if err != nil {
		return 0, err
	}
	for _, w := range list {
		if w.Domain == domain && w.Name == name {
			return w.ID, nil
		}
	}
	return 0, usageError{i18n.Errorf("%s has no worker named %s.", domain, name)}
}

func (a *app) addWorker(ctx context.Context, in workers.Input) error {
	dir, _, err := a.prepare()
	if err != nil {
		return err
	}
	return reported(a.runOp(ctx, dir, http.MethodPost, "/api/v1/workers", in, nil))
}

func (a *app) workerAction(ctx context.Context, domain, name, action string) error {
	id, err := a.workerID(domain, name)
	if err != nil {
		return err
	}
	dir, _, err := a.prepare()
	if err != nil {
		return err
	}
	return reported(a.runOp(ctx, dir, http.MethodPost, "/api/v1/workers/"+strconv.FormatInt(id, 10)+"/"+action, struct{}{}, nil))
}

func (a *app) listWorkers(ctx context.Context) (err error) {
	dir, e, err := a.prepare()
	if err != nil {
		return err
	}
	s, err := a.openStore(dir)
	if err != nil {
		return err
	}
	defer closeStore(s, &err)
	customPath, err := stack.ProjectPath(e, s)
	if err != nil {
		return err
	}
	svc := &workers.Service{Dir: dir, Env: e, Store: s, Docker: a.docker(dir), ProjectPath: customPath, Log: a.events()}
	list, err := svc.List(ctx)
	if err != nil {
		return err
	}
	if !list.Enabled {
		a.log.Warning(i18n.T("The workers are off: turn them on with 'frankenmanager configuration set PHP_WORKERS true', then restart with --build."))
	}
	if len(list.Workers) == 0 {
		a.log.Info(i18n.T("No worker. Add one with: frankenmanager worker add <domain> <name> -- <command>"))
		return nil
	}
	t := ui.Table{Title: i18n.T("Workers"), Columns: []ui.Column{
		{Header: i18n.T("Domain"), Color: ui.Cyan}, {Header: i18n.T("Name")}, {Header: i18n.T("State")},
		{Header: i18n.T("Processes")}, {Header: i18n.T("Directory")}, {Header: i18n.T("Command"), Faint: true},
	}}
	for _, w := range list.Workers {
		running := 0
		for _, p := range w.Processes {
			if p.State == "RUNNING" {
				running++
			}
		}
		t.Rows = append(t.Rows, []string{w.Domain, w.Name, w.State,
			strconv.Itoa(running) + "/" + strconv.Itoa(w.Worker.Processes), directoryOf(w.Worker), w.Command})
	}
	a.con.PrintTable(t)
	return nil
}

// directoryOf shows the directory of a worker, "." for the projects root.
func directoryOf(w store.Worker) string {
	if w.Directory == "" {
		return "."
	}
	return w.Directory
}
