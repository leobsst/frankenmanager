package cron

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/leobsst/frankenmanager/internal/core/store"
)

func paris(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Skip("no time zone database")
	}
	return loc
}

func TestNext(t *testing.T) {
	loc := paris(t)
	const layout = "2006-01-02 15:04 -0700"
	for _, tc := range []struct{ expr, after, want string }{
		{"*/15 * * * *", "2026-12-14 10:15 +0100", "2026-12-14 10:30 +0100"},
		{"5/20 * * * *", "2026-12-14 10:26 +0100", "2026-12-14 10:45 +0100"},
		{"0 3 * * *", "2026-12-31 03:00 +0100", "2027-01-01 03:00 +0100"},
		{"30 9-17/4 * * mon-fri", "2026-12-11 17:30 +0100", "2026-12-14 09:30 +0100"},
		{"0 0 * * 7", "2026-12-14 00:00 +0100", "2026-12-20 00:00 +0100"},    // Sunday is 7 too
		{"0 0 13 * fri", "2026-12-14 00:00 +0100", "2026-12-18 00:00 +0100"}, // the 13th or a Friday
		{"0 0 31 * *", "2026-12-31 12:00 +0100", "2027-01-31 00:00 +0100"},
		{"0 0 29 feb *", "2026-12-14 00:00 +0100", "2028-02-29 00:00 +0100"},
		{"@weekly", "2026-12-14 00:00 +0100", "2026-12-20 00:00 +0100"},
		// The summer time starts: 02:30 does not exist that day
		{"30 2 * * *", "2026-03-28 12:00 +0100", "2026-03-30 02:30 +0200"},
		// It ends: 02:30 comes twice, the task once, the one of every half hour twice
		{"30 2 * * *", "2026-10-25 02:30 +0200", "2026-10-26 02:30 +0100"},
		{"*/30 * * * *", "2026-10-25 02:30 +0200", "2026-10-25 02:00 +0100"},
	} {
		s, err := Parse(tc.expr)
		if err != nil {
			t.Errorf("Parse(%q): %v", tc.expr, err)
			continue
		}
		after, err := time.Parse(layout, tc.after)
		if err != nil {
			t.Fatal(err)
		}
		if got := s.Next(after.In(loc)).Format(layout); got != tc.want {
			t.Errorf("%q after %s = %s, want %s", tc.expr, tc.after, got, tc.want)
		}
	}
}

func TestParseRefuses(t *testing.T) {
	for _, expr := range []string{"", "* * * *", "60 * * * *", "* 24 * * *", "* * 0 * *", "*/0 * * * *", "5-1 * * * *",
		"a * * * *", "@reboot", "0 0 30 2 *", "* * * * * *", "-1 * * * *", "1, * * * *"} {
		if _, err := Parse(expr); err == nil {
			t.Errorf("Parse(%q) accepted", expr)
		}
	}
}

func TestDue(t *testing.T) {
	at := func(v string) time.Time {
		d, err := time.Parse("2006-01-02 15:04", v)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	for name, tc := range map[string]struct {
		handled, now      string
		disabled, catchUp bool
		want              string
	}{
		"on time":             {handled: "2026-12-13 03:00", now: "2026-12-14 03:00", want: causeSchedule},
		"already handled":     {handled: "2026-12-14 03:00", now: "2026-12-14 03:00"},
		"not yet":             {handled: "2026-12-13 03:00", now: "2026-12-14 02:59", catchUp: true},
		"missed, ignored":     {handled: "2026-12-10 03:00", now: "2026-12-14 09:12"},
		"missed, caught up":   {handled: "2026-12-10 03:00", now: "2026-12-14 09:12", catchUp: true, want: causeCatchUp},
		"disabled":            {handled: "2026-12-13 03:00", now: "2026-12-14 03:00", disabled: true, catchUp: true},
		"clock set back once": {handled: "2027-06-01 03:00", now: "2026-12-14 03:00", want: causeSchedule},
	} {
		task := store.CronTask{Schedule: "0 3 * * *", Enabled: !tc.disabled, CatchUp: tc.catchUp, Handled: at(tc.handled)}
		if got := due(task, at(tc.now)); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

// newHost returns a host on a temporary database, following no schedule of
// its own, and the function that adds a task to it.
func newHost(t *testing.T) (*Host, func(command string, timeout int) store.CronTask) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the commands are written for sh")
	}
	dir := t.TempDir()
	h := &Host{DataDir: dir, OpenStore: func() (*store.Store, error) { return store.Open(filepath.Join(dir, "db.sqlite")) }}
	h.Start()
	t.Cleanup(h.Stop)
	return h, func(command string, timeout int) store.CronTask {
		task := store.CronTask{Name: "task", Schedule: "0 0 1 1 *", Command: command, Directory: dir, Timeout: timeout, Handled: time.Now()}
		err := h.withStore(func(s *store.Store) (err error) { task.ID, err = s.AddCronTask(task); return err })
		if err != nil {
			t.Fatal(err)
		}
		return task
	}
}

// ended waits for the end of a run and returns it.
func ended(t *testing.T, h *Host, run store.CronRun) store.CronRun {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		var got store.CronRun
		err := h.withStore(func(s *store.Store) (err error) { got, _, err = s.CronRun(run.TaskID, run.ID); return err })
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != store.CronRunning {
			return got
		}
	}
	t.Fatal("the run did not end")
	return run
}

func TestRunKeepsResult(t *testing.T) {
	h, add := newHost(t)
	task := add("echo out; echo err >&2; pwd; exit 3", 0)
	run, err := h.Run(task)
	if err != nil {
		t.Fatal(err)
	}
	got := ended(t, h, run)
	if got.Status != store.CronFailed || got.ExitCode == nil || *got.ExitCode != 3 || got.Finished == nil || got.Cause != causeManual {
		t.Errorf("run = %+v", got)
	}
	if !strings.HasPrefix(got.Output, "out\nerr\n") || !strings.Contains(got.Output, filepath.Base(h.DataDir)) {
		t.Errorf("output = %q", got.Output)
	}
	log, err := os.ReadFile(filepath.Join(h.DataDir, LogDir, Source(task.ID)+".log"))
	if err != nil || !strings.Contains(string(log), " err\n") || !strings.Contains(string(log), "error: exit code 3") {
		t.Errorf("log = %q, %v", log, err)
	}
}

// What the command started ends with it, whatever ends the run.
func TestRunEndsTheWholeTree(t *testing.T) {
	const command = "(sleep 2; touch survived) & sleep 30"
	for status, end := range map[string]func(h *Host, task store.CronTask){
		store.CronStopped:     func(h *Host, task store.CronTask) { h.Cancel(task.ID) },
		store.CronInterrupted: func(h *Host, _ store.CronTask) { h.Stop() },
		store.CronTimeout:     func(*Host, store.CronTask) {},
	} {
		t.Run(status, func(t *testing.T) {
			h, add := newHost(t)
			timeout := 0
			if status == store.CronTimeout {
				timeout = 1
			}
			task := add(command, timeout)
			run, err := h.Run(task)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := h.Run(task); err == nil {
				t.Error("the task runs twice at once")
			}
			time.Sleep(100 * time.Millisecond)
			end(h, task)
			if got := ended(t, h, run); got.Status != status || got.ExitCode != nil {
				t.Errorf("run = %+v, want %s", got, status)
			}
			time.Sleep(2500*time.Millisecond - time.Since(run.Started))
			if _, err := os.Stat(filepath.Join(h.DataDir, "survived")); err == nil {
				t.Error("a process of the command survived")
			}
		})
	}
}
