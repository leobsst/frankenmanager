package cli

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/leobsst/frankenmanager/internal/client"
	"github.com/leobsst/frankenmanager/internal/core/cron"
	"github.com/leobsst/frankenmanager/internal/core/store"
	"github.com/leobsst/frankenmanager/internal/daemon"
	"github.com/leobsst/frankenmanager/internal/i18n"
	"github.com/leobsst/frankenmanager/internal/ui"
)

func newCronCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "cron",
		Short: i18n.T("Manage the scheduled tasks of this machine."),
		Long: i18n.T(`Manage the scheduled tasks of this machine: commands the daemon runs here, as
your user, at the times of a cron expression. They need neither Docker nor the
server, only the daemon, which starts at login. For the commands of a PHP
project, see 'frankenmanager worker'.

SCHEDULE has five fields, minute hour day month weekday, in the time zone of
this machine, or is one of @hourly, @daily, @weekly, @monthly, @yearly. Quote it.

Examples:
    frankenmanager cron list
    frankenmanager cron add backup "0 3 * * *" --catch-up -- ~/bin/backup.sh
    frankenmanager cron add sync "*/15 * * * 1-5" --dir ~/Sites/blog --timeout 10m -- git fetch --all
    frankenmanager cron run backup
    frankenmanager cron logs backup`),
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	cmd.AddCommand(
		&cobra.Command{
			Use:   "list",
			Short: i18n.T("List the scheduled tasks, their next and last runs."),
			Args:  noArgs,
			RunE:  func(cmd *cobra.Command, _ []string) error { return a.listCron(cmd.Context()) },
		},
		newCronAddCmd(a),
		newCronTaskCmd(a, "remove", i18n.T("Stop and remove a task, with its history and logs."),
			func(id int64) (string, string, any) {
				return http.MethodPost, "/api/v1/cron/delete", map[string]any{"ids": []int64{id}}
			}),
		newCronTaskCmd(a, "enable", i18n.T("Run a task on its schedule."), cronEnabled(true)),
		newCronTaskCmd(a, "disable", i18n.T("Stop running a task on its schedule, without removing it."), cronEnabled(false)),
		newCronTaskCmd(a, "run", i18n.T("Run a task now, in the background."), cronAction("run")),
		newCronTaskCmd(a, "stop", i18n.T("Stop the run in progress of a task."), cronAction("stop")),
		&cobra.Command{
			Use:   "logs NAME",
			Short: i18n.T("Show the output of the last run of a task."),
			Args:  cobra.ExactArgs(1),
			RunE:  func(_ *cobra.Command, args []string) error { return a.cronLogs(args[0]) },
		},
	)
	return cmd
}

func newCronAddCmd(a *app) *cobra.Command {
	var in cron.Input
	var disabled bool
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:   "add NAME SCHEDULE -- COMMAND...",
		Short: i18n.T("Add a scheduled task."),
		Long: i18n.T(`Add a scheduled task: COMMAND, a shell command line, runs in your home
directory, or in --dir. NAME is unique: lowercase letters, digits, - and _. A
task never runs twice at once: an occurrence that comes while it still runs is
skipped.`),
		Args: cobra.MinimumNArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			in.Name, in.Schedule, in.Command = args[0], args[1], strings.Join(args[2:], " ")
			enabled := !disabled
			in.Enabled, in.Timeout = &enabled, int(timeout/time.Second)
			return a.runCronOp(cmd.Context(), http.MethodPost, "/api/v1/cron", in)
		},
	}
	cmd.Flags().StringVar(&in.Directory, "dir", "", i18n.T("Directory the command runs in (default: your home directory)"))
	cmd.Flags().BoolVar(&in.CatchUp, "catch-up", false, i18n.T("Run it once as soon as possible when runs were missed (machine asleep or off)"))
	cmd.Flags().DurationVar(&timeout, "timeout", 0, i18n.T("Stop it when it runs longer, e.g. 30s, 10m, 2h (default: no limit)"))
	cmd.Flags().BoolVar(&disabled, "disabled", false, i18n.T("Add it without running it on its schedule yet"))
	return cmd
}

// newCronTaskCmd returns the command `use NAME`, which sends the request
// returned for the id of the task.
func newCronTaskCmd(a *app, use, short string, request func(id int64) (method, path string, body any)) *cobra.Command {
	return &cobra.Command{
		Use:   use + " NAME",
		Short: short,
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			t, err := a.cronTask(args[0])
			if err != nil {
				return err
			}
			method, path, body := request(t.ID)
			return a.runCronOp(cmd.Context(), method, path, body)
		},
	}
}

func cronEnabled(on bool) func(int64) (string, string, any) {
	return func(id int64) (string, string, any) {
		return http.MethodPut, "/api/v1/cron/" + strconv.FormatInt(id, 10) + "/enabled", map[string]bool{"enabled": on}
	}
}

func cronAction(action string) func(int64) (string, string, any) {
	return func(id int64) (string, string, any) {
		return http.MethodPost, "/api/v1/cron/" + strconv.FormatInt(id, 10) + "/" + action, struct{}{}
	}
}

// runCronOp runs an operation on the tasks in the daemon, started when
// needed: it is the one that runs them, with or without the passwordless
// setup (see opClient).
func (a *app) runCronOp(ctx context.Context, method, path string, body any) error {
	dir, _, err := a.prepare()
	if err != nil {
		return err
	}
	if a.deps.DaemonInProcess {
		return reported(a.runOp(ctx, dir, method, path, body, nil))
	}
	c, _, err := a.ensureDaemon(ctx, dir)
	if err != nil {
		return err
	}
	return reported(c.RunWithEvents(ctx, method, path, body, nil, func(e daemon.Event) { a.log.Emit(e.Core()) }))
}

// withCron runs fn on the tasks, read from the database.
func (a *app) withCron(fn func(svc *cron.Service) error) (err error) {
	dir, _, err := a.prepare()
	if err != nil {
		return err
	}
	s, err := a.openStore(dir)
	if err != nil {
		return err
	}
	defer closeStore(s, &err)
	return fn(&cron.Service{Dir: dir, Store: s, Log: a.events()})
}

// cronTask returns the task NAME.
func (a *app) cronTask(name string) (task store.CronTask, err error) {
	return task, a.withCron(func(svc *cron.Service) error {
		tasks, err := svc.Store.CronTasks()
		if err != nil {
			return err
		}
		for _, t := range tasks {
			if t.Name == name {
				task = t
				return nil
			}
		}
		return usageError{i18n.Errorf("There is no task named %s.", name)}
	})
}

// cronTime is how the times of the runs are shown.
const cronTime = "2006-01-02 15:04"

func (a *app) listCron(ctx context.Context) error {
	return a.withCron(func(svc *cron.Service) error {
		list, err := svc.List()
		if err != nil {
			return err
		}
		if len(list.Tasks) == 0 {
			a.log.Info(i18n.T("No scheduled task. Add one with: frankenmanager cron add <name> \"<schedule>\" -- <command>"))
			return nil
		}
		if !client.New(svc.Dir).Running(ctx) {
			a.log.Warning(i18n.T("The daemon runs the tasks, and it is not running: start it with 'frankenmanager daemon start'."))
		}
		t := ui.Table{Title: i18n.T("Scheduled tasks"), Columns: []ui.Column{
			{Header: i18n.T("Name"), Color: ui.Cyan}, {Header: i18n.T("Schedule")}, {Header: i18n.T("Next run")},
			{Header: i18n.T("Last run")}, {Header: i18n.T("Command"), Faint: true},
		}}
		for _, task := range list.Tasks {
			next, last := i18n.T("disabled"), "-"
			if task.Next != nil {
				next = task.Next.Format(cronTime)
			}
			if task.Last != nil {
				last = task.Last.Started.Format(cronTime) + " " + task.Last.Status
			}
			t.Rows = append(t.Rows, []string{task.Name, task.Schedule, next, last, task.Command})
		}
		a.con.PrintTable(t)
		return nil
	})
}

// cronLogs prints the output of the last run of a task.
func (a *app) cronLogs(name string) error {
	task, err := a.cronTask(name)
	if err != nil {
		return err
	}
	return a.withCron(func(svc *cron.Service) error {
		runs, err := svc.Runs(task.ID)
		if err != nil {
			return err
		}
		if len(runs) == 0 {
			a.log.Info(i18n.Tf("Task %s has not run yet.", name))
			return nil
		}
		run, _, err := svc.Store.CronRun(task.ID, runs[0].ID)
		if err != nil {
			return err
		}
		a.log.Info(i18n.Tf("Run of %s: %s", run.Started.Format(time.DateTime), run.Status))
		if run.Error != "" {
			a.log.Error(run.Error)
		}
		a.con.Println(strings.TrimRight(run.Output, "\n"))
		return nil
	})
}
