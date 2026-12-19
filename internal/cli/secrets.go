package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"

	"github.com/leobsst/frankenmanager/internal/command"
	"github.com/leobsst/frankenmanager/internal/core/clones"
	"github.com/leobsst/frankenmanager/internal/core/env"
	"github.com/leobsst/frankenmanager/internal/core/safefile"
	"github.com/leobsst/frankenmanager/internal/core/secrets"
	"github.com/leobsst/frankenmanager/internal/core/store"
	"github.com/leobsst/frankenmanager/internal/i18n"
	"github.com/leobsst/frankenmanager/internal/platform"
	"github.com/leobsst/frankenmanager/internal/ui"
)

// envFileName is the file the applications read, and its template the one
// that names the secrets.
const (
	envFileName     = ".env"
	envTemplateName = envFileName + secrets.TemplateSuffix
)

func newSecretsCmd(a *app) *cobra.Command {
	var project string
	var cloneOnly bool
	cmd := &cobra.Command{
		Use:     "secrets",
		Aliases: []string{"secret"},
		Short:   i18n.T("Keep the secrets of the projects and write their .env files."),
		Long: i18n.T(`Keep the secrets of the projects and write their .env files.

The secrets are encrypted in db.sqlite. A project has a template, .env.fkm,
that names them instead of holding them: it can be committed, and 'secrets
pull' writes the .env file from it.

    APP_NAME=Blog
    APP_KEY=fkm://blog/APP_KEY
    STRIPE_SECRET=fkm://shared/STRIPE_SECRET

The secrets of the project 'shared' are for those several projects use. Without
--project, the project is the one the template names, or the directory.

A clone has the secrets of its source, and 'secrets pull' adapts its .env file
as its creation did. 'secrets set --clone' replaces one for this clone only.

Examples:
    frankenmanager secrets import                         # From the .env of the project
    frankenmanager secrets pull                           # Write .env
    frankenmanager secrets set APP_KEY                    # Asks for the value
    frankenmanager secrets set STRIPE_SECRET --project shared
    frankenmanager secrets set PRIVATE_KEY < key.pem
    frankenmanager secrets list`),
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	withProject := func(c *cobra.Command) *cobra.Command {
		c.Flags().StringVarP(&project, "project", "p", "", i18n.T("Project of the secrets, 'shared' for those several projects use (default: the one of this directory)"))
		_ = c.RegisterFlagCompletionFunc("project", a.completeSecretProjects)
		return c
	}

	withClone := func(c *cobra.Command) *cobra.Command {
		c.Flags().BoolVar(&cloneOnly, "clone", false, i18n.T("Only for the clone of this directory, instead of the one of its source"))
		return c
	}

	set := withClone(withProject(&cobra.Command{
		Use:   "set NAME",
		Short: i18n.T("Store a secret, asking for its value."),
		Long: i18n.T(`Store a secret, asking for its value: given as an argument, it would stay in
the history of the shell. It can also come from another command or from a file,
on several lines: frankenmanager secrets set PRIVATE_KEY < key.pem`),
		Args: rangeArgs(1, "NAME"),
		RunE: func(_ *cobra.Command, args []string) error { return a.secretsSet(project, args[0], cloneOnly) },
	}))
	show := withProject(&cobra.Command{
		Use:   "show NAME",
		Short: i18n.T("Print the value of a secret."),
		Args:  rangeArgs(1, "NAME"),
		RunE:  func(_ *cobra.Command, args []string) error { return a.secretsShow(project, args[0]) },
	})
	list := withProject(&cobra.Command{
		Use:   "list",
		Short: i18n.T("List the secrets of every project, without their values."),
		Args:  noArgs,
		RunE:  func(*cobra.Command, []string) error { return a.secretsList(project) },
	})

	var yes bool
	withYes := func(c *cobra.Command) *cobra.Command {
		c.Flags().BoolVarP(&yes, "yes", "y", false, i18n.T("Do not ask for confirmation"))
		return c
	}
	remove := withYes(withClone(withProject(&cobra.Command{
		Use:   "remove NAME...",
		Short: i18n.T("Delete secrets."),
		Args:  cobra.MinimumNArgs(1),
		RunE:  func(_ *cobra.Command, args []string) error { return a.secretsRemove(project, args, yes, cloneOnly) },
	})))
	for _, c := range []*cobra.Command{set, show, remove} {
		c.ValidArgsFunction = a.completeSecretNames(&project)
	}

	pull := withYes(&cobra.Command{
		Use:   "pull [TEMPLATE]",
		Short: i18n.T("Write the .env file of a project from its template."),
		Long: i18n.T(`Write the .env file of a project from its template, .env.fkm by default:
.env.testing.fkm gives .env.testing. What changes in an existing file is shown
first. Refused when a secret is missing, or when Git tracks the file.`),
		Args: maxArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error { return a.secretsPull(cmd.Context(), first(args), yes) },
	})
	var file string
	imp := withYes(withProject(&cobra.Command{
		Use:   "import [NAME...]",
		Short: i18n.T("Store the secrets of an existing .env file and write its template."),
		Long: i18n.T(`Store the secrets of an existing .env file and write its template, .env.fkm.
The .env file is not changed.

Without NAME, they are the variables whose name is usually the one of a secret
(PASSWORD, SECRET, TOKEN, _KEY...) and the addresses with a password. The
template keeps the other values as they are: read it before you commit it.`),
		Args: cobra.ArbitraryArgs,
		RunE: func(_ *cobra.Command, args []string) error { return a.secretsImport(project, file, args, yes) },
	}))
	imp.Flags().StringVar(&file, "file", "", i18n.T("File to import (default: .env)"))

	cmd.AddCommand(set, show, list, remove, pull, imp)
	return cmd
}

func first(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return args[0]
}

// secretsEnv is what the secrets commands work with.
type secretsEnv struct {
	*secrets.Service
	env *env.Env
	// clone is the one that holds the directory, nil for none
	clone *store.Clone
}

// withSecrets runs fn on the secrets, as seen from dir: the current directory
// when "".
func (a *app) withSecrets(dir string, fn func(s secretsEnv) error) (err error) {
	if platform.UnderSudo() {
		return i18n.NewError("Run this command as your user, without sudo.")
	}
	data, e, err := a.prepare()
	if err != nil {
		return err
	}
	s, err := a.openStore(data)
	if err != nil {
		return err
	}
	defer closeStore(s, &err)
	out := secretsEnv{Service: secrets.Of(s), env: e}
	if out.clone, err = cloneOf(s, dir); err != nil {
		return err
	}
	if out.clone != nil {
		out.Clone = out.clone.Host
	}
	return fn(out)
}

// cloneOf returns the clone that holds dir, the current directory when "", nil
// when it is in none.
func cloneOf(s *store.Store, dir string) (*store.Clone, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	list, err := s.Clones()
	if err != nil {
		return nil, err
	}
	for _, c := range list {
		if c.Path != "" && isUnder(realPath(dir), realPath(c.Path)) {
			return &c, nil
		}
	}
	return nil, nil
}

// errNotClone refuses --clone outside a clone.
func (s secretsEnv) errNotClone(cloneOnly bool) error {
	if cloneOnly && s.clone == nil {
		return i18n.NewError("This directory is not in a clone: see 'frankenmanager clone list'.")
	}
	return nil
}

// findUp returns name in the current directory or the nearest one above it,
// up to the top of its Git repository; in the current one when there is none.
func findUp(name string) (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for dir := cwd; ; dir = filepath.Dir(dir) {
		if p := filepath.Join(dir, name); isRegular(p) {
			return p, nil
		}
		if pathExists(filepath.Join(dir, ".git")) || dir == filepath.Dir(dir) {
			return filepath.Join(cwd, name), nil
		}
	}
}

// pathOr returns given, or name found by findUp when "", absolute.
func pathOr(given, name string) (string, error) {
	if given != "" {
		return filepath.Abs(given)
	}
	return findUp(name)
}

func isRegular(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.Mode().IsRegular()
}

// secretsProject returns the project given, or the one of template: the only
// one it names, or its directory.
func (s secretsEnv) secretsProject(given, template string) (string, error) {
	if given != "" {
		return given, secrets.CheckProject(given)
	}
	content, err := os.ReadFile(template)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	refs, err := secrets.References(string(content))
	if err != nil {
		return "", err
	}
	var named []string
	for _, r := range refs {
		if r.Project != secrets.Shared && !slices.Contains(named, r.Project) {
			named = append(named, r.Project)
		}
	}
	switch len(named) {
	case 0:
		dir := filepath.Dir(template)
		if s.clone != nil && s.clone.OriginTop != "" {
			// The secrets are those of the project it comes from
			if rel, err := filepath.Rel(realPath(s.clone.Path), realPath(dir)); err == nil {
				dir = filepath.Join(s.clone.OriginTop, rel)
			}
		}
		name := secrets.ProjectName(filepath.Base(dir))
		if name == "" || name == secrets.Shared {
			return "", i18n.NewError("No project name can be made from this directory: give one with --project.")
		}
		return name, nil
	case 1:
		return named[0], nil
	}
	return "", i18n.Errorf("The template names several projects (%s): choose one with --project.", strings.Join(named, ", "))
}

// currentProject is secretsProject for the current directory.
func (s secretsEnv) currentProject(given string) (string, error) {
	template, err := findUp(envTemplateName)
	if err != nil {
		return "", err
	}
	return s.secretsProject(given, template)
}

// readSecret asks for a value, or reads all of stdin when it is not a
// terminal.
func (a *app) readSecret(ref secrets.Ref) (string, error) {
	if f, ok := a.deps.Stdin.(*os.File); ok && (isatty.IsTerminal(f.Fd()) || isatty.IsCygwinTerminal(f.Fd())) {
		fmt.Fprint(a.errOut, i18n.Tf("Value of %s (not shown): ", ref))
		value, err := a.deps.ReadPassword()
		fmt.Fprintln(a.errOut)
		return value, err
	}
	const maxSize = 1 << 20
	data, err := io.ReadAll(io.LimitReader(a.deps.Stdin, maxSize+1))
	if len(data) > maxSize {
		return "", i18n.NewError("The value is too large.")
	}
	return strings.TrimSuffix(strings.TrimSuffix(string(data), "\n"), "\r"), err
}

func (a *app) secretsSet(project, name string, cloneOnly bool) error {
	return a.withSecrets("", func(s secretsEnv) error {
		if err := s.errNotClone(cloneOnly); err != nil {
			return err
		}
		project, err := s.currentProject(project)
		if err != nil {
			return err
		}
		ref := secrets.Ref{Project: project, Name: name}
		if err := ref.Check(); err != nil {
			return err
		}
		value, err := a.readSecret(ref)
		if err != nil {
			return err
		}
		if value == "" {
			return i18n.NewError("The value is empty: nothing is stored.")
		}
		if err := s.Set(map[secrets.Ref]string{ref: value}, cloneOnly); err != nil {
			return err
		}
		if cloneOnly {
			a.log.Success(i18n.Tf("Secret stored for the clone %s only: %s", s.Clone, ref))
			return nil
		}
		a.log.Success(i18n.Tf("Secret stored: %s", ref))
		return nil
	})
}

func (a *app) secretsShow(project, name string) error {
	return a.withSecrets("", func(s secretsEnv) error {
		project, err := s.currentProject(project)
		if err != nil {
			return err
		}
		ref := secrets.Ref{Project: project, Name: name}
		values, missing, err := s.Get([]secrets.Ref{ref})
		if err != nil {
			return err
		}
		if len(missing) > 0 {
			return i18n.Errorf("There is no secret %s: see 'frankenmanager secrets list'.", ref)
		}
		fmt.Fprintln(a.out, values[ref])
		return nil
	})
}

func (a *app) secretsList(project string) error {
	return a.withSecrets("", func(s secretsEnv) error {
		list, err := s.Store.Secrets()
		if err != nil {
			return err
		}
		if project != "" {
			list = slices.DeleteFunc(list, func(v store.Secret) bool { owner, _ := secrets.Owner(v); return owner != project })
		}
		if len(list) == 0 {
			a.log.Info(i18n.T("No secret. Import those of a project with: frankenmanager secrets import"))
			return nil
		}
		t := ui.Table{Title: i18n.T("Secrets of the projects"), Columns: []ui.Column{
			{Header: i18n.T("Project"), Color: ui.Cyan}, {Header: i18n.T("Name"), Color: ui.Green}, {Header: i18n.T("Clone")}, {Header: i18n.T("Updated"), Faint: true},
		}}
		for _, v := range list {
			owner, clone := secrets.Owner(v)
			t.Rows = append(t.Rows, []string{owner, v.Name, clone, v.Updated.Format("2006-01-02 15:04")})
		}
		a.con.PrintTable(t)
		return nil
	})
}

// proceed asks for a confirmation unless yes; a refusal is an error already
// reported.
func (a *app) proceed(yes bool) error {
	if yes {
		return nil
	}
	ok, err := a.confirm(i18n.T("Do you want to proceed?"))
	if err != nil && !errors.Is(err, errAborted) {
		return err
	}
	if !ok {
		a.log.Info(i18n.T("Aborted!"))
		return exitError(1)
	}
	return nil
}

func (a *app) secretsRemove(project string, names []string, yes, cloneOnly bool) error {
	return a.withSecrets("", func(s secretsEnv) error {
		if err := s.errNotClone(cloneOnly); err != nil {
			return err
		}
		project, err := s.currentProject(project)
		if err != nil {
			return err
		}
		a.log.Warning(i18n.Tf("Deleted from %s: %s", project, strings.Join(names, ", ")))
		if err := a.proceed(yes); err != nil {
			return err
		}
		if err := s.Remove(project, names, cloneOnly); err != nil {
			return err
		}
		a.log.Success(i18n.T("Secrets deleted."))
		return nil
	})
}

// gitAnswers runs Git on a file and reports whether it succeeds: not without
// Git, nor outside a repository.
func (a *app) gitAnswers(ctx context.Context, file string, args ...string) bool {
	res, err := a.deps.Command.Run(ctx, command.Cmd{Name: "git",
		Args: append(append([]string{"-C", filepath.Dir(file)}, args...), "--", filepath.Base(file))})
	return err == nil && res.OK()
}

func (a *app) secretsPull(ctx context.Context, template string, yes bool) error {
	template, err := pathOr(template, envTemplateName)
	if err != nil {
		return err
	}
	return a.withSecrets(filepath.Dir(template), func(s secretsEnv) error {
		target, ok := strings.CutSuffix(template, secrets.TemplateSuffix)
		if !ok || filepath.Base(target) == "." {
			return i18n.Errorf("The name of a template ends with %s: %s", secrets.TemplateSuffix, template)
		}
		content, err := os.ReadFile(template)
		if errors.Is(err, fs.ErrNotExist) {
			return i18n.Errorf("There is no template %s: create it with 'frankenmanager secrets import'.", template)
		}
		if err != nil {
			return err
		}
		now, count, err := s.Render(string(content))
		var missing *secrets.MissingError
		if errors.As(err, &missing) {
			for _, ref := range missing.Refs {
				a.log.Error(i18n.Tf("Missing secret: %s (frankenmanager secrets set %s --project %s)", ref, ref.Name, ref.Project))
			}
			return i18n.Errorf("%s was not written.", target)
		}
		if err != nil {
			return err
		}
		if s.clone != nil {
			if now, err = a.adaptToClone(s, target, now); err != nil {
				return err
			}
		}
		if a.gitAnswers(ctx, target, "ls-files", "--error-unmatch") {
			return i18n.Errorf("Git tracks %s: the secrets would be committed. Run 'git rm --cached' on it and ignore it first.", target)
		}

		old, err := os.ReadFile(target)
		exists := err == nil
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if info, err := os.Lstat(target); err == nil && !info.Mode().IsRegular() {
			return i18n.Errorf("%s is not a regular file: it is left alone.", target)
		}
		if exists && string(old) == now {
			a.log.Info(i18n.Tf("%s is up to date.", target))
			return os.Chmod(target, 0o600)
		}
		if exists {
			c := secrets.Compare(string(old), now)
			a.log.Info(i18n.Tf("What changes in %s:", target))
			if len(c.Added) > 0 {
				a.log.Info(i18n.Tf("Added: %s", strings.Join(c.Added, ", ")))
			}
			if len(c.Changed) > 0 {
				a.log.Info(i18n.Tf("Changed: %s", strings.Join(c.Changed, ", ")))
			}
			if len(c.Removed) > 0 {
				a.log.Info(i18n.Tf("Removed: %s", strings.Join(c.Removed, ", ")))
			}
			if c.None() {
				a.log.Info(i18n.T("Only the comments or the layout."))
			}
			if err := a.proceed(yes); err != nil {
				return err
			}
		}
		if err := safefile.WriteFile(target, []byte(now), 0o600); err != nil {
			return err
		}
		a.log.Success(i18n.Tf("%s written, with %d secret(s).", target, count))
		if a.gitAnswers(ctx, target, "rev-parse") && !a.gitAnswers(ctx, target, "check-ignore", "-q") {
			a.log.Warning(i18n.Tf("Git does not ignore %s: add it to .gitignore.", target))
		}
		return nil
	})
}

// adaptToClone returns the .env file target as its clone needs it.
func (a *app) adaptToClone(s secretsEnv, target, content string) (string, error) {
	rel, err := filepath.Rel(realPath(s.clone.Path), filepath.Join(realPath(filepath.Dir(target)), filepath.Base(target)))
	if err != nil {
		return "", err
	}
	svc := &clones.Service{Env: s.env, Store: s.Store}
	content, absent, err := svc.Adapt(*s.clone, filepath.ToSlash(rel), content)
	if len(absent) > 0 {
		a.log.Warning(i18n.Tf("Not created for this clone, check that it exists: the database %s", strings.Join(absent, ", ")))
	}
	return content, err
}

func (a *app) secretsImport(project, file string, names []string, yes bool) error {
	file, err := pathOr(file, envFileName)
	if err != nil {
		return err
	}
	return a.withSecrets(filepath.Dir(file), func(s secretsEnv) error {
		if s.clone != nil {
			// Its .env file names its own host and databases
			return i18n.Errorf("This is the clone '%s': import the .env file of its source, '%s'.", s.clone.Host, s.clone.Source)
		}
		content, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		template := file + secrets.TemplateSuffix
		if project, err = s.secretsProject(project, template); err != nil {
			return err
		}
		base, err := os.ReadFile(template)
		hasTemplate := err == nil
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if !hasTemplate {
			base = content
		}

		found := secrets.Candidates(string(content))
		if len(names) > 0 {
			var missing []string
			if found, missing = secrets.Pick(string(content), names); len(missing) > 0 {
				return i18n.Errorf("No value to import for: %s", strings.Join(missing, ", "))
			}
		}
		// Those the template already takes from a secret, maybe a shared one
		if hasTemplate {
			known := secrets.Named(string(base))
			found = slices.DeleteFunc(found, func(c secrets.Candidate) bool { return slices.Contains(known, c.Name) })
		}
		if len(found) == 0 {
			a.log.Info(i18n.T("Nothing to import: no other variable looks like a secret. Name those to import."))
			return nil
		}

		values, keys, clear := map[secrets.Ref]string{}, []string{}, []string{}
		var refs []secrets.Ref
		for _, c := range found {
			ref := secrets.Ref{Project: project, Name: c.Name}
			refs, values[ref] = append(refs, ref), c.Value
			keys, clear = append(keys, c.Name), append(clear, c.Value)
		}
		stored, _, err := s.Get(refs)
		if err != nil {
			return err
		}
		a.log.Info(i18n.Tf("To store in the project %s: %s", project, strings.Join(keys, ", ")))
		var replaced []string
		for _, ref := range refs {
			if old, ok := stored[ref]; ok && old != values[ref] {
				replaced = append(replaced, ref.Name)
			}
		}
		if len(replaced) > 0 {
			a.log.Warning(i18n.Tf("Already stored with another value, replaced: %s", strings.Join(replaced, ", ")))
		}
		if err := a.proceed(yes); err != nil {
			return err
		}
		if err := s.Set(values, false); err != nil {
			return err
		}
		now := secrets.Template(string(base), project, keys)
		if err := safefile.WriteFile(template, []byte(now), 0o644); err != nil {
			return err
		}
		a.log.Success(i18n.Tf("%d secret(s) stored, named in %s.", len(keys), template))
		if lines := secrets.Leaks(now, clear); len(lines) > 0 {
			a.log.Warning(i18n.Tf("The template still holds one of these values in clear, line(s) %s: fix it before you commit it.",
				strings.Trim(fmt.Sprint(lines), "[]")))
		} else {
			a.log.Info(i18n.T("Read the template before you commit it: the other values are in it as they are."))
		}
		return nil
	})
}

// --- Completion --------------------------------------------------------------

// completeSecrets runs fn on the secrets for the completion, silently: nothing
// is proposed on an error.
func (a *app) completeSecrets(fn func(s secretsEnv, list []store.Secret)) {
	dir, err := platform.DataDir()
	if err != nil || !isRegular(filepath.Join(dir, "db.sqlite")) {
		return
	}
	s, err := a.openStore(dir)
	if err != nil {
		return
	}
	defer func() { _ = s.Close() }()
	if list, err := s.Secrets(); err == nil {
		clone, _ := cloneOf(s, "")
		fn(secretsEnv{Service: secrets.Of(s), clone: clone}, list)
	}
}

func (a *app) completeSecretProjects(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	names := []string{secrets.Shared}
	a.completeSecrets(func(_ secretsEnv, list []store.Secret) {
		for _, v := range list {
			if owner, _ := secrets.Owner(v); !slices.Contains(names, owner) {
				names = append(names, owner)
			}
		}
	})
	return names, cobra.ShellCompDirectiveNoFileComp
}

func (a *app) completeSecretNames(project *string) cobra.CompletionFunc {
	return func(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
		names := slices.Clone(args)
		a.completeSecrets(func(s secretsEnv, list []store.Secret) {
			current, err := s.currentProject(*project)
			if err != nil {
				return
			}
			for _, v := range list {
				if owner, _ := secrets.Owner(v); owner == current && !slices.Contains(names, v.Name) {
					names = append(names, v.Name)
				}
			}
		})
		return names[len(args):], cobra.ShellCompDirectiveNoFileComp
	}
}
