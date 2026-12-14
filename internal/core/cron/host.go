package cron

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/leobsst/frankenmanager/internal/core/store"
	"github.com/leobsst/frankenmanager/internal/i18n"
	"github.com/leobsst/frankenmanager/internal/platform"
)

// The causes of a run.
const (
	causeSchedule = "schedule"
	causeCatchUp  = "catch_up"
	causeManual   = "manual"
)

const (
	// maxWait bounds how late the clock is read after the machine wakes up:
	// the timers do not advance while it sleeps.
	maxWait = 15 * time.Second
	// killGrace is how long a command asked to stop has before it is
	// killed. The daemon waits for it when it stops.
	killGrace = 5 * time.Second
)

// What ends a run before its command does.
var (
	errTimeout  = errors.New("timeout")
	errStopped  = errors.New("stopped")
	errShutdown = errors.New("daemon stopped")
)

// Host runs the tasks in this process (the daemon), each in its own
// process group. A task never runs twice at once: an occurrence that comes
// while it still runs is skipped.
type Host struct {
	OpenStore func() (*store.Store, error)
	// DataDir is the data directory, where the logs are (LogDir)
	DataDir string
	Log     io.Writer // the error output
	// Changed is called when a run of a task starts or ends (the daemon
	// tells the dashboards), may be nil
	Changed func(task int64)

	mu      sync.Mutex
	ctx     context.Context // nil while stopped
	stop    context.CancelCauseFunc
	running map[int64]*execution // by task
	wg      sync.WaitGroup
}

// execution is a run in progress.
type execution struct {
	cancel context.CancelCauseFunc
	done   chan struct{} // closed once it ended
}

// Start starts following the schedules, until Stop.
func (h *Host) Start() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.ctx != nil {
		return
	}
	h.ctx, h.stop = context.WithCancelCause(context.Background())
	h.running = map[int64]*execution{}
	if err := h.withStore((*store.Store).InterruptCronRuns); err != nil {
		h.logf("cron: %v", err)
	}
	h.wg.Add(1)
	go func(ctx context.Context) {
		defer h.wg.Done()
		h.loop(ctx)
	}(h.ctx)
}

// Stop ends the runs in progress and stops following the schedules.
func (h *Host) Stop() {
	h.mu.Lock()
	stop := h.stop
	h.ctx, h.stop = nil, nil
	h.mu.Unlock()
	if stop != nil {
		stop(errShutdown)
		h.wg.Wait()
	}
}

// loop handles each minute as it comes. It reads the clock rather than
// counting the time: the machine may sleep, its clock be set.
func (h *Host) loop(ctx context.Context) {
	var last time.Time
	for {
		now := time.Now()
		if minute := now.Truncate(time.Minute); !minute.Equal(last) {
			last = minute
			if err := h.tick(minute); err != nil {
				h.logf("cron: %v", err)
			}
		}
		wait := time.Until(now.Truncate(time.Minute).Add(time.Minute))
		select {
		case <-ctx.Done():
			return
		case <-time.After(min(max(wait, time.Millisecond), maxWait)):
		}
	}
}

// tick starts the tasks due at minute.
func (h *Host) tick(minute time.Time) error {
	var tasks []store.CronTask
	err := h.withStore(func(s *store.Store) (err error) { tasks, err = s.CronTasks(); return err })
	if err != nil {
		return err
	}
	for _, t := range tasks {
		cause := due(t, minute)
		if cause == "" {
			continue
		}
		// Before it starts: a run that cannot start is not tried again each
		// minute
		err := h.withStore(func(s *store.Store) error { return s.SetCronTaskHandled(t.ID, minute) })
		if err == nil {
			_, err = h.start(t, cause)
		}
		if err != nil {
			h.logf("cron: %s: %v", t.Name, err)
			h.output(t.ID).log("error: not run: " + err.Error())
		}
	}
	return nil
}

// due returns the cause of the run of t at minute, "" when it does not run
// then.
func due(t store.CronTask, minute time.Time) string {
	if !t.Enabled {
		return ""
	}
	s, err := Parse(t.Schedule)
	if err != nil {
		return ""
	}
	handled := t.Handled.In(minute.Location())
	if handled.After(minute.Add(time.Minute)) {
		// The clock was set back: the future is not handled
		handled = minute.Add(-time.Minute)
	}
	next := s.Next(handled)
	switch {
	case next.IsZero() || next.After(minute):
		return ""
	case s.Matches(minute):
		return causeSchedule
	case t.CatchUp:
		return causeCatchUp
	}
	return ""
}

// Run runs a task now, whether it is enabled or not.
func (h *Host) Run(t store.CronTask) (store.CronRun, error) { return h.start(t, causeManual) }

// Cancel stops the run of a task, waits for its end (killGrace and a
// little more at most), and reports whether there was one.
func (h *Host) Cancel(id int64) bool {
	h.mu.Lock()
	e := h.running[id]
	h.mu.Unlock()
	if e == nil {
		return false
	}
	e.cancel(errStopped)
	<-e.done
	return true
}

var (
	errAlreadyRunning = i18n.NewError("The task is already running.")
	errHostStopped    = i18n.NewError("The daemon runs the tasks: it is not running.")
)

// start runs a task in the background.
func (h *Host) start(t store.CronTask, cause string) (run store.CronRun, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	switch {
	case h.ctx == nil:
		return run, errHostStopped
	case h.running[t.ID] != nil:
		return run, errAlreadyRunning
	}
	err = h.withStore(func(s *store.Store) (err error) {
		run, err = s.StartCronRun(t.ID, cause, time.Now())
		return err
	})
	if err != nil {
		return run, err
	}
	ctx, cancel := context.WithCancelCause(h.ctx)
	e := &execution{cancel: cancel, done: make(chan struct{})}
	h.running[t.ID] = e
	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		defer close(e.done)
		defer cancel(nil)
		h.changed(t.ID)
		done := h.execute(ctx, t, run)
		// Kept before the task may run again
		if err := h.withStore(func(s *store.Store) error { return s.FinishCronRun(done) }); err != nil {
			h.logf("cron: %s: %v", t.Name, err)
		}
		h.mu.Lock()
		delete(h.running, t.ID)
		h.mu.Unlock()
		h.changed(t.ID)
	}()
	return run, nil
}

// execute runs the command of a task to its end, and returns its run.
func (h *Host) execute(ctx context.Context, t store.CronTask, run store.CronRun) store.CronRun {
	if t.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeoutCause(ctx, time.Duration(t.Timeout)*time.Second, errTimeout)
		defer cancel()
	}
	out := h.output(t.ID)
	out.log("started (" + run.Cause + "): " + t.Command)
	code, err := runCommand(ctx, t, out)
	out.flush()

	now := time.Now()
	run.Finished, run.Output = &now, out.text()
	took := now.Sub(run.Started).Round(time.Millisecond)
	cause := context.Cause(ctx)
	switch {
	case err == nil && code == 0:
		run.Status, run.ExitCode = store.CronSucceeded, &code
		out.log(fmt.Sprintf("finished in %s", took))
		return run
	case errors.Is(cause, errTimeout):
		run.Status = store.CronTimeout
	case errors.Is(cause, errStopped):
		run.Status = store.CronStopped
	case errors.Is(cause, errShutdown):
		run.Status = store.CronInterrupted
	case err != nil:
		run.Status, run.Error = store.CronFailed, err.Error()
		out.log("error: " + run.Error)
		return run
	default:
		run.Status, run.ExitCode = store.CronFailed, &code
		out.log(fmt.Sprintf("error: exit code %d after %s", code, took))
		return run
	}
	out.log(fmt.Sprintf("%s after %s", run.Status, took))
	return run
}

// runCommand runs the command of a task in its directory, with the
// environment of the daemon, and returns its exit code.
func runCommand(ctx context.Context, t store.CronTask, out io.Writer) (int, error) {
	cmd := platform.Shell(ctx, t.Command)
	cmd.Env = append(os.Environ(), "FRANKENMANAGER_CRON_TASK="+t.Name)
	cmd.Stdout, cmd.Stderr = out, out
	platform.AsRealUser(cmd)
	if cmd.Dir = t.Directory; cmd.Dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return 0, err
		}
		cmd.Dir = home
		if platform.UnderSudo() {
			// The home directory AsRealUser gave it
			for _, kv := range cmd.Env {
				if v, ok := strings.CutPrefix(kv, "HOME="); ok {
					cmd.Dir = v
				}
			}
		}
	}
	// Else the error names the shell, not the directory
	if _, err := os.Stat(cmd.Dir); err != nil {
		return 0, err
	}
	cmd.Cancel = func() error { return platform.TerminateTree(cmd.Process.Pid) }
	cmd.WaitDelay = killGrace
	err := cmd.Run()
	if ctx.Err() != nil && cmd.Process != nil {
		// What the command started and that ignored the signal
		platform.KillTree(cmd.Process.Pid)
	}
	var exit *exec.ExitError
	switch {
	case errors.Is(err, exec.ErrWaitDelay):
		// It ended, a process it left in the background did not
		return cmd.ProcessState.ExitCode(), nil
	case errors.As(err, &exit) && exit.ExitCode() >= 0:
		return exit.ExitCode(), nil
	}
	// Ended by a signal, or not started
	return 0, err
}

func (h *Host) output(id int64) *output {
	return &output{path: filepath.Join(h.DataDir, filepath.FromSlash(LogDir), Source(id)+".log")}
}

// withStore runs fn on the database, opened for it.
func (h *Host) withStore(fn func(*store.Store) error) error {
	s, err := h.OpenStore()
	if err != nil {
		return err
	}
	return errors.Join(fn(s), s.Close())
}

func (h *Host) changed(id int64) {
	if h.Changed != nil {
		h.Changed(id)
	}
}

func (h *Host) logf(format string, args ...any) {
	if h.Log != nil {
		_, _ = fmt.Fprintf(h.Log, format+"\n", args...)
	}
}
