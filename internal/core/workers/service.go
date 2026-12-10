package workers

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/leobsst/frankenmanager/internal/core/caddyfile"
	"github.com/leobsst/frankenmanager/internal/core/docker"
	"github.com/leobsst/frankenmanager/internal/core/env"
	"github.com/leobsst/frankenmanager/internal/core/events"
	"github.com/leobsst/frankenmanager/internal/core/phpversions"
	"github.com/leobsst/frankenmanager/internal/core/safefile"
	"github.com/leobsst/frankenmanager/internal/core/store"
	"github.com/leobsst/frankenmanager/internal/i18n"
)

// Limits of a worker.
const (
	MaxProcesses  = 32
	maxCommandLen = 1000
)

// Actions are what Action does to a worker.
var Actions = []string{"start", "stop", "restart"}

// namePattern is the name of a worker, unique in its domain.
var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)

// Service manages the workers of a data directory.
type Service struct {
	Dir    string // data directory
	Env    *env.Env
	Store  *store.Store
	Docker *docker.Manager
	// ProjectPath is the projects root the server runs with, "" when unknown
	ProjectPath string
	Log         events.Log
}

// Input is a worker as given: Directory is relative to the projects root,
// "" for the project of the domain; nil toggles are on.
type Input struct {
	Domain      string `json:"domain"`
	Name        string `json:"name"`
	Command     string `json:"command"`
	Directory   string `json:"directory"`
	Processes   int    `json:"processes"`
	Autostart   *bool  `json:"autostart"`
	Autorestart *bool  `json:"autorestart"`
}

// Process is a process of a worker, as supervisord reports it.
type Process struct {
	Name   string `json:"name"`
	State  string `json:"state"`  // RUNNING, STOPPED, FATAL...
	Detail string `json:"detail"` // "pid 12, uptime 0:01:02", the error...
}

// Worker is a worker and its state:
//   - "running": every process runs
//   - "partial": some do
//   - "starting": one starts, none failed
//   - "stopped": none runs
//   - "error": one failed (FATAL, BACKOFF)
//   - "pending": supervisord does not have it yet (image without it, not reloaded)
//   - "unavailable": its container or supervisord does not run
//   - "disabled": PHP_WORKERS is off
type Worker struct {
	store.Worker
	State     string    `json:"state"`
	Processes []Process `json:"procs"`
}

// Project is a PHP domain, with the directory its workers run in by default.
type Project struct {
	Domain     string `json:"domain"`
	PHPVersion string `json:"php"`
	Directory  string `json:"directory"`
}

// List is the workers, their projects, and whether workers run at all.
type List struct {
	Enabled  bool      `json:"enabled"`
	Workers  []Worker  `json:"workers"`
	Projects []Project `json:"projects"`
}

// List returns the workers with their state, read from the running
// containers.
func (s *Service) List(ctx context.Context) (List, error) {
	list, err := s.Store.Workers()
	if err != nil {
		return List{}, err
	}
	projects, err := s.Projects()
	if err != nil {
		return List{}, err
	}
	out := List{Enabled: s.Env.WorkersEnabled(), Workers: []Worker{}, Projects: projects}
	statuses := map[string]map[string][]Process{} // by version, by program
	for _, w := range list {
		item := Worker{Worker: w, State: "disabled", Processes: []Process{}}
		if out.Enabled {
			if _, ok := statuses[w.PHPVersion]; !ok && w.PHPVersion != "" {
				statuses[w.PHPVersion] = s.status(ctx, w.PHPVersion)
			}
			item.State, item.Processes = state(statuses[w.PHPVersion], w)
		}
		out.Workers = append(out.Workers, item)
	}
	return out, nil
}

// state returns the state and processes of w from the status of its
// container (nil when unreachable).
func state(status map[string][]Process, w store.Worker) (string, []Process) {
	if status == nil {
		return "unavailable", []Process{}
	}
	procs := status[Program(w.ID)]
	if len(procs) == 0 {
		return "pending", []Process{}
	}
	running, starting, failed := 0, 0, 0
	for _, p := range procs {
		switch p.State {
		case "RUNNING":
			running++
		case "STARTING", "STOPPING":
			starting++
		case "FATAL", "BACKOFF", "UNKNOWN":
			failed++
		}
	}
	switch {
	case failed > 0:
		return "error", procs
	case running == len(procs):
		return "running", procs
	case starting > 0:
		return "starting", procs
	case running > 0:
		return "partial", procs
	}
	return "stopped", procs
}

// status returns the processes of the container of a version by program,
// nil when its supervisord does not answer.
func (s *Service) status(ctx context.Context, version string) map[string][]Process {
	code, out := s.Docker.Exec(ctx, phpversions.ContainerName(version), "supervisorctl", "-c", ConfigFile, "status")
	procs := parseStatus(out)
	// 3: some process does not run, the others are failures
	if code != 0 && code != 3 && len(procs) == 0 {
		return nil
	}
	return procs
}

// parseStatus parses `supervisorctl status`, lines such as
// "worker-3:worker-3_00   RUNNING   pid 41, uptime 0:00:12".
func parseStatus(out string) map[string][]Process {
	procs := map[string][]Process{}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		program, name, ok := strings.Cut(fields[0], ":")
		if !ok || !strings.HasPrefix(program, "worker-") {
			continue
		}
		detail := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), fields[0]))
		detail = strings.TrimSpace(strings.TrimPrefix(detail, fields[1]))
		procs[program] = append(procs[program], Process{Name: name, State: fields[1], Detail: detail})
	}
	return procs
}

// Projects returns the PHP domains with the default directory of their
// workers.
func (s *Service) Projects() ([]Project, error) {
	domains, err := s.Store.Domains()
	if err != nil {
		return nil, err
	}
	out := []Project{}
	for _, d := range domains {
		out = append(out, Project{Domain: d.Name, PHPVersion: d.PHPVersion, Directory: s.projectDir(d.Name, d.PHPVersion)})
	}
	return out, nil
}

// projectDir returns the directory of the project of a domain, relative
// to the projects root: the root of its site, without its public/.
func (s *Service) projectDir(domain, version string) string {
	caddyDir := s.Env.ResolveDir("CADDY_DIR", "./caddy", s.Dir)
	content, err := safefile.ReadFile(caddyfile.New(caddyDir, s.Dir, nil).SitePath(domain, version))
	if err != nil {
		return ""
	}
	root := caddyfile.SiteRoot(string(content))
	if root == "public" {
		return ""
	}
	return strings.TrimSuffix(root, "/public")
}

// validate checks in and returns the worker it describes.
func (s *Service) validate(in Input) (store.Worker, error) {
	w := store.Worker{
		Domain: strings.TrimSpace(in.Domain), Name: strings.TrimSpace(in.Name),
		Command: strings.TrimSpace(in.Command), Processes: in.Processes,
		Autostart: in.Autostart == nil || *in.Autostart, Autorestart: in.Autorestart == nil || *in.Autorestart,
	}
	version, ok, err := s.Store.DomainPHPVersion(w.Domain)
	if err != nil {
		return w, err
	}
	if !ok {
		return w, i18n.Errorf("'%s' is not a PHP domain.", w.Domain)
	}
	w.PHPVersion = version
	if !namePattern.MatchString(w.Name) {
		return w, i18n.Errorf("Invalid worker name '%s': lowercase letters, digits, - and _, 40 characters at most.", w.Name)
	}
	switch {
	case w.Command == "":
		return w, i18n.Errorf("Missing field '%s'.", "command")
	case strings.ContainsAny(w.Command, "\n\r\x00"):
		return w, i18n.NewError("The command of a worker is a single line.")
	case len(w.Command) > maxCommandLen:
		return w, i18n.Errorf("The command of a worker is %d characters at most.", maxCommandLen)
	}
	if w.Processes == 0 {
		w.Processes = 1
	}
	if w.Processes < 1 || w.Processes > MaxProcesses {
		return w, i18n.Errorf("A worker runs 1 to %d processes.", MaxProcesses)
	}
	if w.Directory, err = s.directory(in.Directory, w); err != nil {
		return w, err
	}
	return w, nil
}

// directory returns the directory of a worker relative to the projects
// root: dir as given (relative, or absolute under the projects root), the
// project of its domain when empty. It must exist when the root is known.
func (s *Service) directory(dir string, w store.Worker) (string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return s.projectDir(w.Domain, w.PHPVersion), nil
	}
	invalid := i18n.Errorf("Invalid directory '%s': relative to the projects root, inside it.", dir)
	if strings.ContainsAny(dir, "\n\r\x00") {
		return "", invalid
	}
	if path.IsAbs(dir) {
		rel, ok := strings.CutPrefix(path.Clean(dir), strings.TrimSuffix(s.ProjectPath, "/")+"/")
		if s.ProjectPath == "" || !ok {
			return "", invalid
		}
		dir = rel
	}
	dir = path.Clean(dir)
	if dir == "." {
		dir = ""
	}
	if dir == ".." || strings.HasPrefix(dir, "../") {
		return "", invalid
	}
	if s.ProjectPath != "" {
		if info, err := os.Stat(filepath.Join(s.ProjectPath, filepath.FromSlash(dir))); err != nil || !info.IsDir() {
			return "", i18n.Errorf("Directory '%s' does not exist in the projects root.", dir)
		}
	}
	return dir, nil
}

// Add creates a worker and starts it when autostart.
func (s *Service) Add(ctx context.Context, in Input) (store.Worker, error) {
	w, err := s.validate(in)
	if err != nil {
		return w, err
	}
	if w.ID, err = s.Store.AddWorker(w); err != nil {
		return w, s.exists(err, w)
	}
	s.Log.Success(i18n.Tf("Worker %s of %s created.", w.Name, w.Domain))
	return w, s.reload(ctx)
}

// Update replaces a worker, restarting it when it changed.
func (s *Service) Update(ctx context.Context, id int64, in Input) (store.Worker, error) {
	w, err := s.validate(in)
	if err != nil {
		return w, err
	}
	w.ID = id
	ok, err := s.Store.UpdateWorker(w)
	if err != nil {
		return w, s.exists(err, w)
	}
	if !ok {
		return w, errNoWorker(id)
	}
	s.Log.Success(i18n.Tf("Worker %s of %s saved.", w.Name, w.Domain))
	return w, s.reload(ctx)
}

// Remove deletes workers, stopping them, and their logs.
func (s *Service) Remove(ctx context.Context, ids []int64) (int, error) {
	var found []int64
	for _, id := range ids {
		if _, ok, err := s.Store.Worker(id); err != nil {
			return 0, err
		} else if ok {
			found = append(found, id)
		}
	}
	if err := s.Store.RemoveWorkers(found); err != nil {
		return 0, err
	}
	err := s.reload(ctx)
	s.removeLogs(found)
	if len(found) > 0 {
		s.Log.Success(i18n.Tn(len(found), "Deleted %d worker.", "Deleted %d workers.", len(found)))
	}
	return len(found), err
}

// Action starts, stops or restarts the processes of a worker.
func (s *Service) Action(ctx context.Context, id int64, action string) error {
	if !slices.Contains(Actions, action) {
		return i18n.Errorf("Unknown action '%s'. Use %s.", action, strings.Join(Actions, ", "))
	}
	if !s.Env.WorkersEnabled() {
		return errDisabled
	}
	w, ok, err := s.Store.Worker(id)
	if err != nil {
		return err
	}
	if !ok {
		return errNoWorker(id)
	}
	if w.PHPVersion == "" {
		return i18n.Errorf("'%s' is not a PHP domain.", w.Domain)
	}
	code, out := s.Docker.Exec(ctx, phpversions.ContainerName(w.PHPVersion),
		"supervisorctl", "-c", ConfigFile, action, Program(w.ID)+":*")
	if code != 0 || strings.Contains(out, "ERROR") {
		return i18n.Errorf("Worker %s: %s", w.Name, strings.TrimSpace(out))
	}
	switch action {
	case "start":
		s.Log.Success(i18n.Tf("Worker %s started.", w.Name))
	case "stop":
		s.Log.Success(i18n.Tf("Worker %s stopped.", w.Name))
	default:
		s.Log.Success(i18n.Tf("Worker %s restarted.", w.Name))
	}
	return nil
}

var errDisabled = i18n.NewError("The workers are off: turn PHP_WORKERS on in the settings.")

func errNoWorker(id int64) error { return i18n.Errorf("Worker %d does not exist.", id) }

// exists explains ErrWorkerExists.
func (s *Service) exists(err error, w store.Worker) error {
	if errors.Is(err, store.ErrWorkerExists) {
		return i18n.Errorf("%s already has a worker named %s.", w.Domain, w.Name)
	}
	return err
}

// reload writes the configurations and makes the running containers read
// theirs again: supervisord starts the new workers (with autostart),
// restarts the changed ones and stops the removed ones. A container where
// it does not answer gets it on its start.
func (s *Service) reload(ctx context.Context) error {
	if !s.Env.WorkersEnabled() {
		s.Log.Info(i18n.T("The workers are off: they will run once PHP_WORKERS is on."))
		return nil
	}
	if s.ProjectPath == "" {
		s.Log.Info(i18n.T("The workers will run on the next start of the server."))
		return nil
	}
	if err := Sync(s.Dir, s.ProjectPath, s.Env, s.Store); err != nil {
		return err
	}
	versions, err := s.Store.ActivePHPVersions()
	if err != nil {
		return err
	}
	statuses := s.Docker.ContainerStatuses(ctx)
	for _, v := range versions {
		name := phpversions.ContainerName(v)
		if statuses[name].State != "running" {
			continue
		}
		// supervisord stopped (or never started: the configuration came
		// after the container) starts again
		code, out := s.Docker.Exec(ctx, name, "sh", "-c",
			"supervisorctl -c "+ConfigFile+" update >/dev/null 2>&1 || sh "+StartScript)
		if code != 0 {
			s.Log.Warning(i18n.Tf("The workers of PHP %s were not reloaded (%s). Is the image up to date? Restart the server with --build.",
				v, strings.TrimSpace(out)))
		}
	}
	return nil
}

// removeLogs deletes the log files of workers, rotated ones included.
func (s *Service) removeLogs(ids []int64) {
	dir := filepath.Join(s.Env.ResolveDir("CADDY_DIR", "./caddy", s.Dir), LogDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, id := range ids {
		prefix := Program(id) + "_"
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), prefix) {
				_ = os.Remove(filepath.Join(dir, e.Name()))
			}
		}
	}
}
