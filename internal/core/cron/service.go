package cron

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/leobsst/frankenmanager/internal/core/events"
	"github.com/leobsst/frankenmanager/internal/core/store"
	"github.com/leobsst/frankenmanager/internal/i18n"
)

const (
	maxCommandLen = 2000
	// maxTimeout is a week, in seconds.
	maxTimeout = 7 * 24 * 3600
	// previewRuns is how many next occurrences Preview returns.
	previewRuns = 5
)

// namePattern is the name of a task, unique.
var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)

// Service manages the tasks of a data directory.
type Service struct {
	Dir   string // data directory
	Store *store.Store
	// Host runs the tasks: the one of the daemon, nil outside it
	Host *Host
	Log  events.Log
}

// Input is a task as given: Directory is absolute or starts with ~, "" for
// the home directory; a nil Enabled is on; Timeout is in seconds.
type Input struct {
	Name      string `json:"name"`
	Schedule  string `json:"schedule"`
	Command   string `json:"command"`
	Directory string `json:"directory"`
	Enabled   *bool  `json:"enabled"`
	CatchUp   bool   `json:"catch_up"`
	Timeout   int    `json:"timeout"`
}

// Task is a task with its next occurrence and its latest run.
type Task struct {
	store.CronTask
	Next *time.Time     `json:"next,omitempty"` // absent when disabled
	Last *store.CronRun `json:"last,omitempty"` // absent before its first run
}

// List is the tasks and the time zone their schedules are in.
type List struct {
	Tasks []Task `json:"tasks"`
	// Timezone is the one of this machine, e.g. "CET (UTC+01:00)"
	Timezone string `json:"timezone"`
	// Home is where the tasks without directory run
	Home string `json:"home"`
}

// Preview is the next occurrences of a schedule.
type Preview struct {
	Next     []time.Time `json:"next"`
	Timezone string      `json:"timezone"`
}

func timezone(now time.Time) string {
	name, _ := now.Zone()
	offset := "UTC" + now.Format("-07:00")
	// Zones without abbreviation are named by their offset
	if strings.HasPrefix(name, "+") || strings.HasPrefix(name, "-") {
		return offset
	}
	return name + " (" + offset + ")"
}

// Next returns the next occurrences of a schedule.
func Next(expr string) (Preview, error) {
	s, err := Parse(expr)
	if err != nil {
		return Preview{}, err
	}
	now := time.Now()
	p := Preview{Timezone: timezone(now)}
	for at := s.Next(now); !at.IsZero() && len(p.Next) < previewRuns; at = s.Next(at) {
		p.Next = append(p.Next, at)
	}
	return p, nil
}

// List returns the tasks.
func (s *Service) List() (List, error) {
	tasks, err := s.Store.CronTasks()
	if err != nil {
		return List{}, err
	}
	last, err := s.Store.LastCronRuns()
	if err != nil {
		return List{}, err
	}
	now := time.Now()
	home, _ := os.UserHomeDir()
	out := List{Tasks: []Task{}, Timezone: timezone(now), Home: home}
	for _, t := range tasks {
		item := Task{CronTask: t}
		if run, ok := last[t.ID]; ok {
			item.Last = &run
		}
		if sched, err := Parse(t.Schedule); err == nil && t.Enabled {
			if next := sched.Next(now); !next.IsZero() {
				item.Next = &next
			}
		}
		out.Tasks = append(out.Tasks, item)
	}
	return out, nil
}

// Runs returns the runs of a task, the latest first, without their output.
func (s *Service) Runs(id int64) ([]store.CronRun, error) {
	runs, err := s.Store.CronRuns(id)
	if runs == nil {
		runs = []store.CronRun{}
	}
	return runs, err
}

// validate checks in and returns the task it describes.
func (s *Service) validate(in Input) (store.CronTask, error) {
	t := store.CronTask{
		Name: strings.TrimSpace(in.Name), Schedule: strings.Join(strings.Fields(in.Schedule), " "),
		Command: strings.TrimSpace(in.Command), Enabled: in.Enabled == nil || *in.Enabled,
		CatchUp: in.CatchUp, Timeout: in.Timeout,
		// The occurrences before now are not missed ones
		Handled: time.Now(),
	}
	if !namePattern.MatchString(t.Name) {
		return t, i18n.Errorf("Invalid task name '%s': lowercase letters, digits, - and _, 40 characters at most.", t.Name)
	}
	if _, err := Parse(t.Schedule); err != nil {
		return t, err
	}
	switch {
	case t.Command == "":
		return t, i18n.Errorf("Missing field '%s'.", "command")
	case strings.ContainsAny(t.Command, "\n\r\x00"):
		return t, i18n.NewError("The command of a task is a single line.")
	case len(t.Command) > maxCommandLen:
		return t, i18n.Errorf("The command of a task is %d characters at most.", maxCommandLen)
	case t.Timeout < 0 || t.Timeout > maxTimeout:
		return t, i18n.NewError("The time limit of a task is a week at most.")
	}
	var err error
	t.Directory, err = directory(in.Directory)
	return t, err
}

// directory returns the absolute path of the directory of a task, "" for
// the home directory. It must exist.
func directory(dir string) (string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" || dir == "~" {
		return "", nil
	}
	if rest, ok := strings.CutPrefix(dir, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, rest)
	}
	if !filepath.IsAbs(dir) || strings.ContainsRune(dir, 0) {
		return "", i18n.Errorf("Invalid directory '%s': an absolute path, or one starting with ~/.", dir)
	}
	dir = filepath.Clean(dir)
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return "", i18n.Errorf("Directory '%s' does not exist.", dir)
	}
	return dir, nil
}

// Add creates a task.
func (s *Service) Add(in Input) (store.CronTask, error) {
	t, err := s.validate(in)
	if err != nil {
		return t, err
	}
	if t.ID, err = s.Store.AddCronTask(t); err != nil {
		return t, exists(err, t)
	}
	s.Log.Success(i18n.Tf("Task %s created.", t.Name))
	return t, nil
}

// Update replaces a task. A run in progress goes on as it started.
func (s *Service) Update(id int64, in Input) (store.CronTask, error) {
	t, err := s.validate(in)
	if err != nil {
		return t, err
	}
	t.ID = id
	ok, err := s.Store.UpdateCronTask(t)
	if err != nil {
		return t, exists(err, t)
	}
	if !ok {
		return t, errNoTask(id)
	}
	s.Log.Success(i18n.Tf("Task %s saved.", t.Name))
	return t, nil
}

// SetEnabled turns a task on or off. A run in progress goes on.
func (s *Service) SetEnabled(id int64, on bool) error {
	t, err := s.task(id)
	if err != nil {
		return err
	}
	if err := s.Store.SetCronTaskEnabled(id, on, time.Now()); err != nil {
		return err
	}
	if on {
		s.Log.Success(i18n.Tf("Task %s enabled.", t.Name))
	} else {
		s.Log.Success(i18n.Tf("Task %s disabled.", t.Name))
	}
	return nil
}

// Remove deletes tasks, stopping their runs, with their history and logs.
func (s *Service) Remove(ids []int64) (int, error) {
	var found []int64
	for _, id := range ids {
		if _, ok, err := s.Store.CronTask(id); err != nil {
			return 0, err
		} else if ok {
			found = append(found, id)
		}
	}
	if err := s.Store.RemoveCronTasks(found); err != nil {
		return 0, err
	}
	for _, id := range found {
		if s.Host != nil {
			s.Host.Cancel(id)
		}
		log := filepath.Join(s.Dir, filepath.FromSlash(LogDir), Source(id)+".log")
		_ = os.Remove(log)
		_ = os.Remove(log + ".1")
	}
	if len(found) > 0 {
		s.Log.Success(i18n.Tn(len(found), "Deleted %d task.", "Deleted %d tasks.", len(found)))
	}
	return len(found), nil
}

// Run starts a task now, and returns its run without waiting for its end.
func (s *Service) Run(id int64) (store.CronRun, error) {
	t, err := s.task(id)
	if err != nil {
		return store.CronRun{}, err
	}
	if s.Host == nil {
		return store.CronRun{}, errHostStopped
	}
	run, err := s.Host.Run(t)
	if err == nil {
		s.Log.Success(i18n.Tf("Task %s started.", t.Name))
	}
	return run, err
}

// Stop stops the run of a task in progress.
func (s *Service) Stop(id int64) error {
	t, err := s.task(id)
	if err != nil {
		return err
	}
	if s.Host == nil || !s.Host.Cancel(id) {
		return i18n.Errorf("Task %s is not running.", t.Name)
	}
	s.Log.Success(i18n.Tf("Task %s stopped.", t.Name))
	return nil
}

func (s *Service) task(id int64) (store.CronTask, error) {
	t, ok, err := s.Store.CronTask(id)
	if err == nil && !ok {
		err = errNoTask(id)
	}
	return t, err
}

func errNoTask(id int64) error { return i18n.Errorf("Task %d does not exist.", id) }

// exists explains ErrCronTaskExists.
func exists(err error, t store.CronTask) error {
	if errors.Is(err, store.ErrCronTaskExists) {
		return i18n.Errorf("There is already a task named %s.", t.Name)
	}
	return err
}
