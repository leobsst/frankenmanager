package cli

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/leobsst/frankenmanager/internal/core/clones"
	"github.com/leobsst/frankenmanager/internal/core/databases"
	"github.com/leobsst/frankenmanager/internal/core/domains"
	"github.com/leobsst/frankenmanager/internal/core/env"
	"github.com/leobsst/frankenmanager/internal/core/node"
	"github.com/leobsst/frankenmanager/internal/core/stack"
	"github.com/leobsst/frankenmanager/internal/core/store"
	"github.com/leobsst/frankenmanager/internal/i18n"
	"github.com/leobsst/frankenmanager/internal/platform"
	"github.com/leobsst/frankenmanager/internal/ui"
)

func newCloneCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "clone",
		Short: i18n.T("Run several instances of a project, from one Git repository."),
		Long: i18n.T(`Run several instances of a project, from one Git repository.

A clone is a Git worktree next to the project: the tracked files only, on a
branch of its own, with the history and the remotes of the same repository. It
gets its own host, its .env files adapted to it, an empty database and its
dependencies.

Examples:
    frankenmanager clone add blog.test feature-x
    frankenmanager clone add blog.test fix --branch bugfix/login --from origin/main
    frankenmanager clone list
    frankenmanager clone remove blog-feature-x.test`),
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	cmd.AddCommand(newCloneAddCmd(a), newCloneRemoveCmd(a), &cobra.Command{
		Use:   "list",
		Short: i18n.T("List the clones, their source, branch and directory."),
		Args:  noArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return a.listClones(cmd.Context()) },
	})
	return cmd
}

func newCloneAddCmd(a *app) *cobra.Command {
	var in clones.Input
	var noInstall bool
	cmd := &cobra.Command{
		Use:   "add SOURCE NAME",
		Short: i18n.T("Create a clone of the project a host serves."),
		Long: i18n.T(`Create a clone of the project a host serves: SOURCE is a PHP domain, a
Node.js app or a static host. NAME tells the clone from it: blog.test cloned
as feature-x is served at blog-feature-x.test, from the directory
blog-feature-x. The server must be running.

The .env files Git does not track are written from their template when they
have one (see 'frankenmanager secrets'), copied otherwise. In .env and
.env.local, the host of the source becomes that of the clone, the database is
a new, empty one, and the cache keys of a Laravel project get their own
prefix.

The migrations are not run, and the workers of the source are not copied.`),
		Args: rangeArgs(2, "SOURCE", "NAME"),
		RunE: func(cmd *cobra.Command, args []string) error {
			in.Source, in.Name = args[0], args[1]
			return a.addClone(cmd.Context(), in, !noInstall)
		},
	}
	f := cmd.Flags()
	f.StringVar(&in.Branch, "branch", "", i18n.T("Branch of the clone, created when it does not exist (default: NAME)"))
	f.StringVar(&in.From, "from", "", i18n.T("Commit, branch or tag a new branch starts from (default: the current commit of the source)"))
	f.StringVar(&in.Host, "host", "", i18n.T("Host of the clone (default: the source, with NAME)"))
	f.BoolVar(&in.SameDatabase, "same-database", false, i18n.T("Use the database of the source rather than a new one"))
	f.BoolVar(&noInstall, "no-install", false, i18n.T("Do not install the dependencies"))
	return cmd
}

func newCloneRemoveCmd(a *app) *cobra.Command {
	var yes, dropDatabase bool
	cmd := &cobra.Command{
		Use:   "remove HOST",
		Short: i18n.T("Remove a clone: its host and its directory."),
		Long: i18n.T(`Remove a clone: its host and its directory, with the files Git ignores (.env,
uploads, SQLite databases...). Refused while it has changes that are not
committed. Its branch is kept, and so is its database without
--drop-database.`),
		Args: rangeArgs(1, "HOST"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.removeClone(cmd.Context(), args[0], yes, dropDatabase)
		},
	}
	cmd.Flags().BoolVar(&dropDatabase, "drop-database", false, i18n.T("Also delete the database created for the clone"))
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, i18n.T("Do not ask for confirmation"))
	return cmd
}

// cloneEnv is what the clone commands work with.
type cloneEnv struct {
	dir string
	env *env.Env
	svc *clones.Service
	// projectPath is the projects root as configured: what Docker mounts
	projectPath string
}

// withClones runs fn on the clones.
func (a *app) withClones(fn func(c cloneEnv) error) (err error) {
	dir, e, err := a.prepare()
	if err != nil {
		return err
	}
	s, err := a.openStore(dir)
	if err != nil {
		return err
	}
	defer closeStore(s, &err)
	projectPath, err := stack.ProjectPath(e, s)
	if err != nil {
		return err
	}
	log := a.events()
	return fn(cloneEnv{dir: dir, env: e, projectPath: projectPath, svc: &clones.Service{
		Env: e, Store: s, Run: a.deps.Command, Log: log,
		Databases: &databases.Service{Env: e, Engines: e.DBEngines(), Docker: a.docker(dir), Log: log},
		Sites: &domains.Service{Dir: dir, CaddyDir: e.ResolveDir("CADDY_DIR", "./caddy", dir), Env: e, Store: s,
			Log: log},
		Root: realPath(expandHome(projectPath)),
	}})
}

// errCloneSudo refuses to run as root for another user: the files of the
// clone and of its repository would belong to root.
func errCloneSudo() error {
	if platform.UnderSudo() && platform.IsAdmin() {
		return i18n.NewError("Run this command without sudo: the files of the clone would belong to root.")
	}
	return nil
}

func (a *app) addClone(ctx context.Context, in clones.Input, install bool) error {
	if err := errCloneSudo(); err != nil {
		return err
	}
	return a.withClones(func(c cloneEnv) error {
		if c.projectPath == "" {
			return domains.ErrNoProjectPath
		}
		if running, err := stack.IsRunning(ctx, a.docker(c.dir), c.svc.Store); err != nil {
			return err
		} else if !running {
			return i18n.NewError("The server is not running.")
		}
		plan, err := c.svc.Plan(ctx, in)
		if err != nil {
			return err
		}
		if err := c.svc.Create(ctx, plan); err != nil {
			return err
		}
		if install {
			a.installClone(ctx, c, plan)
		}
		if err := a.serveClone(ctx, c.dir, plan); err != nil {
			c.svc.Undo(ctx, plan)
			return err
		}
		return a.cloneAdded(c, plan)
	})
}

// serveClone adds the host of a clone, served like its source.
func (a *app) serveClone(ctx context.Context, dir string, p *clones.Plan) error {
	req := addHostRequest{Domains: []string{p.Host}}
	var res struct {
		Domains []string           `json:"domains"`
		Hosts   []store.StaticHost `json:"hosts"`
		App     *store.NodeApp     `json:"app"`
	}
	switch p.Kind {
	case clones.Node:
		req.Node = &domains.NodeInput{Directory: p.Serve, Version: p.NodeApp.Version, Command: p.NodeApp.Command}
	case clones.Static:
		req.Root, req.Static, req.SPA = p.Serve, true, p.SPA
	default:
		req.Root, req.PHP = p.Serve, p.PHPVersion
	}
	if err := a.runOp(ctx, dir, http.MethodPost, "/api/v1/hosts", req, &res); err != nil {
		return reported(err)
	}
	if len(res.Domains) == 0 && len(res.Hosts) == 0 && res.App == nil {
		// Registered in the meantime: the operation skipped it
		return i18n.Errorf("Domain '%s' is already configured.", p.Host)
	}
	return nil
}

// cloneAdded tells where the clone is, and what is left to the user.
func (a *app) cloneAdded(c cloneEnv, p *clones.Plan) error {
	a.con.Println()
	a.log.Success(i18n.T("Clone created successfully!"))
	a.log.Info("  - https://" + p.Host + " -> " + p.Path)
	a.log.Info("  - " + i18n.Tf("Branch: %s", p.Branch))
	for _, db := range p.Databases {
		a.log.Info("  - " + i18n.Tf("Database: %s (%s)", db.Name, db.Engine))
	}
	if p.Modified {
		a.log.Warning(i18n.Tf("The Caddyfile of '%s' is not the default one: its clone does not have what was changed.", p.Source))
	}
	list, err := c.svc.Store.Workers()
	if err != nil {
		return err
	}
	for _, w := range list {
		if w.Domain == p.Source {
			a.log.Info(i18n.Tf("The workers of '%s' were not copied: add those the clone needs with 'frankenmanager worker add'.", p.Source))
			break
		}
	}

	var next []string
	if isFile(filepath.Join(p.Project, "artisan")) {
		if p.Separate {
			next = append(next, "frankenmanager exec php artisan migrate")
		}
		if pathExists(filepath.Join(p.SourceProject, "public", "storage")) {
			next = append(next, "frankenmanager exec php artisan storage:link")
		}
	}
	served := filepath.Join(c.svc.Root, filepath.FromSlash(p.Serve))
	if pathExists(filepath.Join(p.SourceProject, "public", "build")) || p.Kind == clones.Static && !pathExists(served) {
		next = append(next, "frankenmanager exec npm run build")
	}
	if len(next) > 0 {
		a.log.Info(i18n.Tf("What the project may still need, in %s:", p.Project))
		for _, command := range next {
			a.log.Info("    " + command)
		}
	}
	return nil
}

// installClone installs the dependencies the source has. A Node.js app is
// left out: its container installs its own. The clone stays when it fails.
func (a *app) installClone(ctx context.Context, c cloneEnv, p *clones.Plan) {
	if p.Kind == clones.Node {
		return
	}
	run := func(dir string, image execImage, err error, command ...string) {
		if err == nil {
			a.log.Info(i18n.Tf("Installing the dependencies of %s: %s", dir, strings.Join(command, " ")))
			// Docker mounts the projects root as configured, a symbolic link
			// included: the directory is given in it
			cwd := dir
			if rel, relErr := filepath.Rel(c.svc.Root, dir); relErr == nil {
				cwd = filepath.Join(expandHome(c.projectPath), rel)
			}
			err = a.runInImage(ctx, c.env, image, cwd, c.projectPath, command)
		}
		if err != nil {
			a.log.Warning(i18n.Tf("The dependencies were not installed (%v). Run in %s: frankenmanager exec %s",
				err, dir, strings.Join(command, " ")))
		}
	}
	// The top of the repository holds the dependencies of a workspace
	dirs := [][2]string{{p.SourceTop, p.Path}}
	if p.Project != p.Path {
		dirs = append(dirs, [2]string{p.SourceProject, p.Project})
	}
	workspace := false
	for _, d := range dirs {
		source, dir := d[0], d[1]
		if p.Kind == clones.PHP && pathExists(filepath.Join(source, "vendor")) && isFile(filepath.Join(dir, "composer.json")) {
			image, err := a.phpImage(ctx, c.dir, c.env, []string{p.PHPVersion}, "")
			run(dir, image, err, "composer", "install")
		}
		if !pathExists(filepath.Join(source, "node_modules")) || !isFile(filepath.Join(dir, "package.json")) {
			continue
		}
		command, locked := node.InstallCommand(dir)
		if workspace && !locked {
			continue // installed with the top of the repository
		}
		workspace = locked
		version, _, err := a.projectNodeVersion(c.env, c.svc.Store, dir, c.svc.Root, c.svc.Root)
		var image execImage
		if err == nil {
			image, err = a.nodeImage(ctx, c.dir, c.env, version)
		}
		run(dir, image, err, command...)
	}
}

// pathExists reports whether there is something at p, a broken link included.
func pathExists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func (a *app) listClones(ctx context.Context) error {
	return a.withClones(func(c cloneEnv) error {
		list, err := c.svc.Store.Clones()
		if err != nil {
			return err
		}
		if len(list) == 0 {
			a.log.Info(i18n.T("No clone. Create one with: frankenmanager clone add <host> <name>"))
			return nil
		}
		t := ui.Table{Title: i18n.T("Clones"), Columns: []ui.Column{
			{Header: i18n.T("Domain"), Color: ui.Cyan}, {Header: i18n.T("Source")}, {Header: i18n.T("Branch"), Color: ui.Green},
			{Header: i18n.T("Directory"), Faint: true},
		}}
		for _, clone := range list {
			path := clone.Path
			if !pathExists(path) {
				path = i18n.Tf("%s (missing)", path)
			}
			t.Rows = append(t.Rows, []string{clone.Host, clone.Source, c.svc.CurrentBranch(ctx, clone), path})
		}
		a.con.PrintTable(t)
		return nil
	})
}

func (a *app) removeClone(ctx context.Context, host string, yes, dropDatabase bool) error {
	if err := errCloneSudo(); err != nil {
		return err
	}
	return a.withClones(func(c cloneEnv) error {
		clone, ok, err := c.svc.Store.Clone(host)
		if err != nil {
			return err
		}
		if !ok {
			return i18n.Errorf("'%s' is not a clone: see 'frankenmanager clone list'.", host)
		}
		force, err := c.svc.Check(ctx, clone)
		if err != nil {
			return err
		}
		if !yes {
			a.log.Warning(i18n.Tf("%s is deleted, with the files Git ignores (.env, uploads, SQLite databases...).", clone.Path))
			if dropDatabase {
				for _, db := range clone.Databases {
					a.log.Warning(i18n.Tf("The database '%s' is deleted from %s.", db.Name, db.Engine))
				}
			}
			ok, err := a.confirm(i18n.T("Do you want to proceed?"))
			if err != nil && !errors.Is(err, errAborted) {
				return err
			}
			if !ok {
				a.log.Info(i18n.T("Aborted!"))
				return exitError(1)
			}
		}

		registered, err := domains.Registered(c.svc.Store, host)
		if err != nil {
			return err
		}
		if registered {
			if err := a.runOp(ctx, c.dir, http.MethodPost, "/api/v1/hosts/remove",
				map[string]any{"domains": []string{host}}, nil); err != nil {
				return reported(err)
			}
		}
		if err := c.svc.Delete(ctx, clone, force, dropDatabase); err != nil {
			return err
		}
		a.con.Println()
		a.log.Success(i18n.Tf("Clone '%s' removed. Its branch is still in the repository.", host))
		if !dropDatabase {
			for _, db := range clone.Databases {
				a.log.Info(i18n.Tf("Its database '%s' is kept on %s.", db.Name, db.Engine))
			}
		}
		return nil
	})
}
