// Package clones runs several instances of a project at once: a clone is a
// worktree of its Git repository, next to it in the projects root, with its
// own branch, .env files, databases and host. The history, the remotes and
// the stashes are those of the repository, managed once.
package clones

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/leobsst/frankenmanager/internal/command"
	"github.com/leobsst/frankenmanager/internal/core/caddyfile"
	"github.com/leobsst/frankenmanager/internal/core/databases"
	"github.com/leobsst/frankenmanager/internal/core/domains"
	"github.com/leobsst/frankenmanager/internal/core/dotenv"
	"github.com/leobsst/frankenmanager/internal/core/env"
	"github.com/leobsst/frankenmanager/internal/core/events"
	"github.com/leobsst/frankenmanager/internal/core/store"
	"github.com/leobsst/frankenmanager/internal/core/validate"
	"github.com/leobsst/frankenmanager/internal/i18n"
)

// Databases manages the databases of the servers of FrankenManager.
type Databases interface {
	List(ctx context.Context) ([]databases.Server, error)
	CreateDatabase(ctx context.Context, engine, name string) error
	DropDatabases(ctx context.Context, engine string, names []string) error
	Grant(ctx context.Context, engine, name, database string) error
}

// Service creates and deletes the files and the databases of the clones.
// Their hosts are up to the caller.
type Service struct {
	Env       *env.Env
	Store     *store.Store
	Run       command.Runner
	Databases Databases
	// Sites reads the site files of the hosts
	Sites *domains.Service
	// Root is the projects root, its symbolic links resolved
	Root string
	Log  events.Log
}

func (s *Service) git() git { return git{s.Run} }

// Input is the clone to create.
type Input struct {
	Source string // a registered host
	Name   string // tells the clone from its source
	Host   string // default: <source>-<name>.<tld>
	Branch string // default: Name
	From   string // where a new branch starts, default: the current commit
	// SameDatabase keeps the databases of the source
	SameDatabase bool
}

// The kinds of hosts that can be cloned.
const (
	PHP    = "php"
	Node   = "node"
	Static = "static"
)

// Plan is a clone about to be created, checked.
type Plan struct {
	store.Clone
	Kind string
	// PHPVersion is set for a PHP host, NodeApp for a Node.js app (the one
	// of the source), SPA for a static host
	PHPVersion string
	NodeApp    store.NodeApp
	SPA        bool
	// Serve is the directory its host serves, relative to the projects root
	Serve string
	// SourceTop and SourceProject are the repository of the source and the
	// project its host serves, Project is that of the clone
	SourceTop, SourceProject, Project string
	// Modified tells that the Caddyfile of the source was edited: the clone
	// gets the default one
	Modified bool
	// Separate tells whether the clone has its own databases
	Separate bool

	input  Input
	branch branch
}

// nameRe matches the name of a clone: a part of a domain and of a directory.
var nameRe = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,38}[a-z0-9])?$`)

// Plan checks in and returns the clone to create. Nothing is written.
func (s *Service) Plan(ctx context.Context, in Input) (*Plan, error) {
	if s.Run.LookPath("git") == "" {
		return nil, i18n.NewError("Git is not installed, or not in the PATH.")
	}
	if !nameRe.MatchString(in.Name) {
		return nil, &validate.Error{Msg: i18n.Tf("Invalid clone name '%s': lowercase letters, digits and -, 40 characters at most.", in.Name)}
	}
	p := &Plan{input: in, Separate: !in.SameDatabase}
	p.Source = in.Source
	root, project, err := s.source(p)
	if err != nil {
		return nil, err
	}

	if p.Host = in.Host; p.Host == "" {
		simple := caddyfile.SimpleDomain(in.Source)
		p.Host = simple + "-" + in.Name + strings.TrimPrefix(in.Source, simple)
	}
	if err := validate.Host(p.Host); err != nil {
		return nil, err
	}
	if taken, err := domains.Registered(s.Store, p.Host); err != nil {
		return nil, err
	} else if taken {
		return nil, i18n.Errorf("Domain '%s' is already configured.", p.Host)
	}
	if _, ok, err := s.Store.Clone(p.Host); err != nil {
		return nil, err
	} else if ok {
		return nil, i18n.Errorf("The clone '%s' already exists: remove it with 'frankenmanager clone remove %s'.", p.Host, p.Host)
	}

	p.SourceProject = filepath.Join(s.Root, filepath.FromSlash(project))
	if p.SourceTop, p.GitDir, err = s.git().repository(ctx, p.SourceProject); err != nil {
		return nil, err
	}
	// The directory of the repository in the projects root, and what the
	// host serves in the repository
	top, err := filepath.Rel(s.Root, p.SourceTop)
	if err != nil || top == "." || !filepath.IsLocal(top) {
		return nil, i18n.Errorf("The repository %s is not a directory of the projects root, %s: its clones could not be served.", p.SourceTop, s.Root)
	}
	top = filepath.ToSlash(top)
	if project != top && !strings.HasPrefix(project, top+"/") {
		// Reached through a symbolic link
		return nil, i18n.Errorf("The repository %s is not the directory '%s' serves in the projects root: its clones could not be served.", p.SourceTop, p.Source)
	}
	inClone := func(dir string) string { return path.Clean(top + "-" + in.Name + strings.TrimPrefix(dir, top)) }
	p.Serve = inClone(root)
	p.Path = filepath.Join(s.Root, filepath.FromSlash(top+"-"+in.Name))
	p.Project = filepath.Join(s.Root, filepath.FromSlash(inClone(project)))
	if err := validate.Root(p.Serve); err != nil {
		return nil, err
	}
	if _, err := os.Lstat(p.Path); err == nil {
		return nil, i18n.Errorf("%s already exists.", p.Path)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}

	if p.Branch = in.Branch; p.Branch == "" {
		p.Branch = in.Name
	}
	p.branch, err = s.git().resolveBranch(ctx, p.SourceTop, p.Branch, in.From)
	return p, err
}

// source reads how the source is served, and returns the directory its host
// serves and the one of its project, relative to the projects root.
func (s *Service) source(p *Plan) (root, project string, err error) {
	if app, ok, err := s.Store.NodeApp(p.Source); err != nil {
		return "", "", err
	} else if ok {
		p.Kind, p.NodeApp = Node, app
		return app.Directory, app.Directory, nil
	}
	if _, ok, err := s.Store.AliasTarget(p.Source); err != nil {
		return "", "", err
	} else if ok {
		return "", "", i18n.Errorf("'%s' is an alternate host: clone the host it forwards to.", p.Source)
	}
	if _, ok, err := s.Store.ProxyTarget(p.Source); err != nil {
		return "", "", err
	} else if ok {
		return "", "", i18n.Errorf("'%s' is a proxy host: there is no project to clone.", p.Source)
	}
	if ok, err := domains.Registered(s.Store, p.Source); err != nil {
		return "", "", err
	} else if !ok {
		return "", "", i18n.Errorf("Domain '%s' is not configured.", p.Source)
	}

	site, err := s.Sites.SiteFile(p.Source)
	if err != nil {
		return "", "", err
	}
	p.Kind, p.PHPVersion, p.Modified = site.Kind, site.PHP, site.Modified
	if root = caddyfile.SiteRoot(site.Content); root == "" {
		return "", "", i18n.Errorf("The Caddyfile of '%s' serves no directory of the projects root.", p.Source)
	}
	if p.Kind == PHP {
		return root, strings.TrimSuffix(root, "/public"), nil
	}
	statics, err := s.Store.StaticHosts()
	if err != nil {
		return "", "", err
	}
	for _, h := range statics {
		if h.Domain == p.Source {
			p.SPA = h.SPA
		}
	}
	// The files served may be built (dist/), their directory missing: the
	// project is the nearest one with a package.json, or that directory
	for dir := root; dir != "."; dir = path.Dir(dir) {
		if isFile(filepath.Join(s.Root, filepath.FromSlash(dir), "package.json")) {
			return root, dir, nil
		}
	}
	for project = root; project != "." && !isDir(filepath.Join(s.Root, filepath.FromSlash(project))); {
		project = path.Dir(project)
	}
	return root, project, nil
}

// Create checks out a clone, then gives it its .env files and databases. A
// failure leaves nothing behind.
func (s *Service) Create(ctx context.Context, p *Plan) error {
	if _, modified, err := s.git().changes(ctx, p.SourceTop); err != nil {
		return err
	} else if len(modified) > 0 {
		s.Log.Warning(i18n.T("The source has changes that are not committed: the clone does not have them."))
	}
	s.Log.Step(i18n.Tf("Checking out the branch %s in %s...", p.Branch, p.Path))
	// Recorded first: 'clone remove' cleans up an interrupted creation
	if err := s.Store.SaveClone(p.Clone); err != nil {
		return err
	}
	err := s.git().addWorktree(ctx, p.SourceTop, p.Path, p.branch)
	if err == nil {
		err = s.configure(ctx, p)
	}
	if err != nil {
		s.Undo(ctx, p)
	}
	return err
}

// configure copies the files Git does not track but the project needs, and
// creates the databases they name.
func (s *Service) configure(ctx context.Context, p *Plan) error {
	if isFile(filepath.Join(p.Path, ".gitmodules")) {
		s.Log.Warning(i18n.T("The submodules are not checked out: run 'git submodule update --init' in the clone."))
	}
	untracked, err := s.git().untracked(ctx, p.SourceTop)
	if err != nil {
		return err
	}
	// The .env files to adapt, by directory
	envs := map[string]map[string]*dotenv.File{}
	modes := map[string]fs.FileMode{}
	var dirs, asIs []string
	for _, name := range untracked {
		source := filepath.Join(p.SourceTop, filepath.FromSlash(name))
		if !isLocalFile(name) || !isFile(source) {
			continue
		}
		dir, base := path.Split(name)
		target := filepath.Join(p.Path, filepath.FromSlash(name))
		if _, err := os.Lstat(target); err == nil {
			continue // tracked by the branch of the clone
		}
		data, mode, err := readFile(source)
		if err != nil {
			return err
		}
		if base == envFile || base == envFileLocal {
			if envs[dir] == nil {
				envs[dir] = map[string]*dotenv.File{}
				dirs = append(dirs, dir)
			}
			envs[dir][base], modes[name] = dotenv.Parse(string(data)), mode
			continue
		}
		if err := writeFile(target, data, mode); err != nil {
			return err
		}
		asIs = append(asIs, name)
	}
	if len(asIs) > 0 {
		s.Log.Info(i18n.Tf("Copied as they are: %s", strings.Join(asIs, ", ")))
	}

	var wanted []database
	for _, dir := range dirs {
		project := s.project(p, dir)
		res := project.adapt(envs[dir])
		for _, base := range []string{envFile, envFileLocal} {
			if f := envs[dir][base]; f != nil {
				if err := writeFile(filepath.Join(project.dir, base), []byte(f.String()), modes[dir+base]); err != nil {
					return err
				}
				s.Log.Info(i18n.Tf("Copied and adapted: %s", dir+base))
			}
		}
		for _, w := range res.warnings {
			s.Log.Warning(w)
		}
		for _, file := range res.files {
			if _, err := os.Lstat(file); err == nil {
				continue
			}
			if err := writeFile(file, nil, 0o644); err != nil {
				return err
			}
			s.Log.Info(i18n.Tf("Empty SQLite database created: %s", file))
		}
		for _, db := range res.databases {
			if !slices.Contains(wanted, db) {
				wanted = append(wanted, db)
			}
		}
	}
	return s.createDatabases(ctx, p, wanted)
}

// project returns what adapting the .env files of a directory of the
// repository (relative, "" for its top) depends on.
func (s *Service) project(p *Plan, dir string) project {
	source := filepath.Join(p.SourceTop, filepath.FromSlash(dir))
	out := project{
		env: s.Env, sourceHost: p.Source, host: p.Host, sourceTop: p.SourceTop, top: p.Path,
		dir:    filepath.Join(p.Path, filepath.FromSlash(dir)),
		suffix: slugify(p.input.Name), sameDatabase: p.input.SameDatabase,
		laravel: isFile(filepath.Join(source, "artisan")),
		horizon: isFile(filepath.Join(source, "config", "horizon.php")),
		sqlite:  isFile(filepath.Join(source, "database", "database.sqlite")),
	}
	out.served = out.dir == p.Project
	return out
}

// createDatabases creates the databases of a clone. One that exists already
// is used as it is, and never deleted with the clone.
func (s *Service) createDatabases(ctx context.Context, p *Plan, wanted []database) error {
	if len(wanted) == 0 {
		return nil
	}
	servers, err := s.Databases.List(ctx)
	if err != nil {
		return err
	}
	for _, db := range wanted {
		i := slices.IndexFunc(servers, func(srv databases.Server) bool { return srv.Engine == db.engine })
		if i < 0 || !servers[i].Running {
			return i18n.Errorf("The %s server is not running.", db.engine)
		}
		created := store.CloneDatabase{Engine: db.engine, Name: db.name}
		switch {
		case slices.Contains(p.Databases, created):
		case slices.Contains(servers[i].Databases, db.name):
			s.Log.Warning(i18n.Tf("The database '%s' already exists on %s: the clone uses it as it is.", db.name, db.engine))
		default:
			if err := s.Databases.CreateDatabase(ctx, db.engine, db.name); err != nil {
				return err
			}
			p.Databases = append(p.Databases, created)
			if err := s.Store.SaveClone(p.Clone); err != nil {
				return err
			}
		}
		if db.user != "" && !strings.Contains(db.user, "$") {
			if err := s.Databases.Grant(ctx, db.engine, db.user, db.name); err != nil {
				s.Log.Warning(i18n.Tf("The user '%s' could not be given the database '%s': %v", db.user, db.name, err))
			}
		}
	}
	return nil
}

// Undo removes what creating a clone left, its branch included when it was
// created for it.
func (s *Service) Undo(ctx context.Context, p *Plan) {
	s.Log.Info(i18n.T("Cleaning up..."))
	failed := false
	check := func(err error) {
		if err != nil {
			failed = true
			s.Log.Warning(err.Error())
		}
	}
	// Forced: nobody has worked in it yet
	if _, err := os.Lstat(p.Path); err == nil {
		check(s.git().removeWorktree(ctx, p.GitDir, p.Path, true))
	}
	if !failed && p.branch.start != "" && s.git().ok(ctx, p.GitDir, "show-ref", "--verify", "--quiet", "refs/heads/"+p.Branch) {
		_, err := s.git().out(ctx, p.GitDir, "branch", "-D", "--", p.Branch)
		check(err)
	}
	for _, db := range p.Databases {
		check(s.Databases.DropDatabases(ctx, db.Engine, []string{db.Name}))
	}
	if failed {
		s.Log.Warning(i18n.Tf("Something is left: run 'frankenmanager clone remove %s'.", p.Host))
		return
	}
	check(s.Store.RemoveClone(p.Host))
}

// CurrentBranch returns the branch a clone is on, the one it was created with
// when it has none or is gone.
func (s *Service) CurrentBranch(ctx context.Context, c store.Clone) string {
	if out, err := s.git().out(ctx, c.Path, "branch", "--show-current"); err == nil && strings.TrimSpace(out) != "" {
		return strings.TrimSpace(out)
	}
	return c.Branch
}

// Check refuses to delete a clone holding work that is nowhere else: changes
// not committed, or commits in no branch. It reports whether Git has to be
// forced, the copied .env files being the only untracked ones.
func (s *Service) Check(ctx context.Context, c store.Clone) (force bool, err error) {
	if !isDir(c.Path) {
		return false, nil
	}
	untracked, changes, err := s.git().changes(ctx, c.Path)
	if err != nil {
		return false, err
	}
	for _, name := range untracked {
		if isLocalFile(name) {
			force = true
		} else {
			changes = append(changes, name)
		}
	}
	if len(changes) > 0 {
		const shown = 5
		if len(changes) > shown {
			changes = append(changes[:shown], "...")
		}
		return false, i18n.Errorf("The clone has changes that are not committed (%s): commit or stash them first.", strings.Join(changes, ", "))
	}
	if only, err := s.git().onlyHere(ctx, c.Path); err != nil {
		return false, err
	} else if only {
		return false, i18n.NewError("The clone has commits that are in no branch: create one for them first (git switch -c <name>).")
	}
	return force, nil
}

// Delete deletes the files of a clone, checked by Check, and its databases
// with dropDatabases. Its branch stays.
func (s *Service) Delete(ctx context.Context, c store.Clone, force, dropDatabases bool) error {
	if _, err := os.Lstat(c.Path); err == nil {
		s.Log.Step(i18n.Tf("Deleting %s...", c.Path))
		if err := s.git().removeWorktree(ctx, c.GitDir, c.Path, force); err != nil {
			return err
		}
	} else if isDir(c.GitDir) {
		// Deleted by hand: Git forgets it
		if _, err := s.git().out(ctx, c.GitDir, "worktree", "prune"); err != nil {
			return err
		}
	}
	if dropDatabases {
		for len(c.Databases) > 0 {
			db := c.Databases[0]
			if err := s.Databases.DropDatabases(ctx, db.Engine, []string{db.Name}); err != nil {
				return err
			}
			c.Databases = c.Databases[1:]
			if err := s.Store.SaveClone(c); err != nil {
				return err
			}
		}
	}
	return s.Store.RemoveClone(c.Host)
}

// isLocalFile reports whether an untracked file is one a clone needs: the
// .env files, and the credentials of Composer and npm.
func isLocalFile(name string) bool {
	base := path.Base(name)
	return base == envFile || strings.HasPrefix(base, envFile+".") || base == "auth.json" || base == ".npmrc"
}

func isFile(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.Mode().IsRegular()
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

// readFile returns a file and its permissions, through a symbolic link.
func readFile(p string) ([]byte, fs.FileMode, error) {
	info, err := os.Stat(p)
	if err != nil {
		return nil, 0, err
	}
	data, err := os.ReadFile(p)
	return data, info.Mode().Perm(), err
}

// writeFile writes a new file, with its directory. It never replaces one.
func writeFile(p string, data []byte, mode fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return errors.Join(err, f.Close())
}
