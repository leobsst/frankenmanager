// Package cli wires the cobra commands. Commands stay thin: they parse the
// arguments and call internal/core, which the future web UI shares.
package cli

import (
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/leobsst/frankenmanager/internal/i18n"
	"github.com/leobsst/frankenmanager/internal/ui"
	"github.com/leobsst/frankenmanager/internal/version"
)

// Exit codes of the CLI, kept stable for the scripts that rely on them.
const (
	ExitOK    = 0
	ExitError = 1 // business error, reported as "ERROR: <msg>"
	ExitUsage = 2 // missing or extra argument, invalid option or value
)

// usageError marks a command line the CLI cannot interpret (exit code 2),
// as opposed to a command that ran and failed (exit code 1).
type usageError struct{ err error }

func (e usageError) Error() string { return e.err.Error() }
func (e usageError) Unwrap() error { return e.err }

// NewRootCmd builds the frankenmanager command, writing to out, with deps
// (nil fields: the real ones).
func NewRootCmd(out, errOut io.Writer, deps Deps) *cobra.Command {
	a := &app{deps: deps.withDefaults(), out: out, errOut: errOut, log: ui.NewLogger(out), con: ui.NewConsole(out)}
	root := &cobra.Command{
		Use:   "frankenmanager",
		Short: i18n.T("FrankenPHP Docker development environment manager"),
		Long: i18n.T("FrankenPHP Docker development environment manager.\n\n" +
			"Also available under its short alias, fkm by default (CLI_ALIAS setting)."),
		Version: version.Version,
		// Errors are printed by Execute, in its own format
		SilenceErrors: true,
		SilenceUsage:  true,
		// Arguments that match no subcommand reach the root: reject them
		// with a usage error, rather than letting cobra run the root.
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) > 0 {
				return usageError{i18n.Errorf("No such command '%s'.", args[0])}
			}
			return nil
		},
		// The startup update notice, before every command but a few
		PersistentPreRun: func(cmd *cobra.Command, args []string) {
			a.verbose, _ = cmd.Flags().GetBool("verbose")
			if cmd.HasParent() {
				a.notify(cmd, args)
			}
		},
		RunE: func(_ *cobra.Command, _ []string) error {
			return usageError{i18n.NewError("Missing command.")}
		},
	}
	// Our own completion command, which also completes the alias
	root.CompletionOptions.DisableDefaultCmd = true
	root.SetOut(out)
	root.SetErr(errOut)
	// Same output as earlier releases, for --version and -v
	root.SetVersionTemplate("FrankenManager version {{.Version}}\n")
	root.Flags().BoolP("version", "v", false, i18n.T("Show version and exit"))

	// Hidden global option used by the processes the CLI spawns itself. It
	// must precede the subcommand: `frankenmanager --no-update-check <cmd>`.
	root.PersistentFlags().Bool("no-update-check", false, i18n.T("Skip checking for updates on startup"))
	_ = root.PersistentFlags().MarkHidden("no-update-check")
	// Before or after the subcommand: `frankenmanager start --verbose`
	root.PersistentFlags().Bool("verbose", false, i18n.T("Show the logs of the Docker image builds"))

	root.AddCommand(newStartCmd(a), newStopCmd(a), newRestartCmd(a),
		newAddHostCmd(a), newAddAliasCmd(a), newRemoveHostCmd(a), newRestoreHostCmd(a), newSwitchPHPCmd(a), newSetNodeCmd(a), newCloneCmd(a),
		newExecCmd(a), newListCmd(a), newDNSClientsCmd(a), newStatusCmd(a), newTrustCACmd(a), newSetupCmd(a), newResetCmd(a), newUpdateCmd(a),
		newConfigurationCmd(a), newEncryptionCmd(a), newSecretsCmd(a), newCertificateCmd(a), newServiceCmd(a), newS3Cmd(a), newWorkerCmd(a), newCronCmd(a), newDaemonCmd(a), newDashboardCmd(a), newCompletionCmd(a))

	root.AddCommand(newInternalCmds(a)...)

	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return usageError{err}
	})
	translateHelp(root)
	return root
}

// Execute runs the CLI with the real dependencies; see ExecuteWith.
func Execute(args []string, out, errOut io.Writer) int {
	return ExecuteWith(args, out, errOut, Deps{})
}

// ExecuteWith runs the CLI with args (without the program name) and returns the
// process exit code. Logs and errors go to out, and usage errors to errOut.
func ExecuteWith(args []string, out, errOut io.Writer, deps Deps) int {
	selectLanguage(deps.withDefaults().Language)
	root := NewRootCmd(out, errOut, deps)
	root.SetArgs(args)

	err := root.Execute()
	if err == nil {
		return ExitOK
	}

	var exit exitError
	if errors.As(err, &exit) {
		return int(exit)
	}

	var usage usageError
	if errors.As(err, &usage) {
		cmd, _, findErr := root.Find(args)
		if findErr != nil || cmd == nil {
			cmd = root
		}
		fmt.Fprint(errOut, i18n.Tf("Usage: %s\nTry '%s --help' for help.\n\nError: %s\n",
			cmd.UseLine(), cmd.CommandPath(), usage.err))
		return ExitUsage
	}

	ui.NewLogger(out).Error(err.Error())
	return ExitError
}
