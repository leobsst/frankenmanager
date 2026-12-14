package store

import (
	"database/sql"
	"errors"
	"strings"
	"time"
)

// CronTask is a command the daemon runs on this machine on a schedule.
type CronTask struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	// Schedule is a cron expression, in the time zone of this machine
	Schedule string `json:"schedule"`
	// Command is a shell command line, run in Directory
	Command string `json:"command"`
	// Directory is an absolute path, "" for the home directory
	Directory string `json:"directory"`
	Enabled   bool   `json:"enabled"`
	// CatchUp runs the task once when occurrences were missed (machine
	// asleep or off, daemon stopped)
	CatchUp bool `json:"catch_up"`
	// Timeout is in seconds, 0 for none
	Timeout int `json:"timeout"`
	// Handled is the last time its occurrences were dealt with: run,
	// skipped, or not due yet when the task was saved. The occurrences
	// after it are due, or missed
	Handled time.Time `json:"-"`
}

// The states of a run of a cron task.
const (
	CronRunning     = "running"
	CronSucceeded   = "succeeded"
	CronFailed      = "failed"
	CronTimeout     = "timeout"
	CronStopped     = "stopped"     // by the user
	CronInterrupted = "interrupted" // the daemon stopped
)

// CronRun is a run of a cron task.
type CronRun struct {
	ID     int64 `json:"id"`
	TaskID int64 `json:"task_id"`
	// Cause is "schedule", "catch_up" or "manual"
	Cause    string     `json:"cause"`
	Status   string     `json:"status"`
	Started  time.Time  `json:"started"`
	Finished *time.Time `json:"finished,omitempty"`
	// ExitCode is absent while it runs, and when the command did not exit
	// by itself
	ExitCode *int   `json:"exit_code,omitempty"`
	Error    string `json:"error,omitempty"`
	// Output is the end of the output, left out of the lists
	Output string `json:"output,omitempty"`
}

// keptCronRuns is how many runs of a task are kept.
const keptCronRuns = 50

// ErrCronTaskExists is returned when there is already a task of that name.
var ErrCronTaskExists = errors.New("cron task exists")

const cronTaskColumns = "id, name, schedule, command, directory, enabled, catch_up, timeout, handled FROM cron_tasks"

func scanCronTask(r *sql.Rows) (CronTask, error) {
	var t CronTask
	var handled int64
	err := r.Scan(&t.ID, &t.Name, &t.Schedule, &t.Command, &t.Directory, &t.Enabled, &t.CatchUp, &t.Timeout, &handled)
	t.Handled = time.UnixMilli(handled)
	return t, err
}

// CronTasks returns the cron tasks, by name.
func (s *Store) CronTasks() ([]CronTask, error) {
	return queryList(s.db, "SELECT "+cronTaskColumns+" ORDER BY name", scanCronTask)
}

// CronTask returns a cron task and whether it exists.
func (s *Store) CronTask(id int64) (CronTask, bool, error) {
	list, err := queryList(s.db, "SELECT "+cronTaskColumns+" WHERE id = ?", scanCronTask, id)
	if err != nil || len(list) == 0 {
		return CronTask{}, false, err
	}
	return list[0], true, nil
}

// AddCronTask stores a new task and returns its id, ErrCronTaskExists when
// its name is taken.
func (s *Store) AddCronTask(t CronTask) (int64, error) {
	res, err := s.db.Exec("INSERT INTO cron_tasks (name, schedule, command, directory, enabled, catch_up, timeout, handled) "+
		"VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		t.Name, t.Schedule, t.Command, t.Directory, t.Enabled, t.CatchUp, t.Timeout, t.Handled.UnixMilli())
	if err != nil {
		return 0, uniqueCronTask(err)
	}
	return res.LastInsertId()
}

// UpdateCronTask replaces a task (by its id), and reports whether it
// exists. ErrCronTaskExists when its name is the one of another.
func (s *Store) UpdateCronTask(t CronTask) (bool, error) {
	res, err := s.db.Exec("UPDATE cron_tasks SET name = ?, schedule = ?, command = ?, directory = ?, enabled = ?, "+
		"catch_up = ?, timeout = ?, handled = ? WHERE id = ?",
		t.Name, t.Schedule, t.Command, t.Directory, t.Enabled, t.CatchUp, t.Timeout, t.Handled.UnixMilli(), t.ID)
	if err != nil {
		return false, uniqueCronTask(err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// SetCronTaskEnabled turns a task on or off at a time: the occurrences
// before it are not missed ones.
func (s *Store) SetCronTaskEnabled(id int64, on bool, at time.Time) error {
	_, err := s.db.Exec("UPDATE cron_tasks SET enabled = ?, handled = ? WHERE id = ?", on, at.UnixMilli(), id)
	return err
}

// SetCronTaskHandled records that the occurrences of a task until at are
// dealt with.
func (s *Store) SetCronTaskHandled(id int64, at time.Time) error {
	_, err := s.db.Exec("UPDATE cron_tasks SET handled = ? WHERE id = ?", at.UnixMilli(), id)
	return err
}

// RemoveCronTasks removes tasks by id, with their runs.
func (s *Store) RemoveCronTasks(ids []int64) error {
	return s.inTx(func(tx *sql.Tx) error {
		for _, id := range ids {
			if _, err := tx.Exec("DELETE FROM cron_runs WHERE task_id = ?", id); err != nil {
				return err
			}
			if _, err := tx.Exec("DELETE FROM cron_tasks WHERE id = ?", id); err != nil {
				return err
			}
		}
		return nil
	})
}

// StartCronRun stores a run that starts, and drops the oldest ones of its
// task.
func (s *Store) StartCronRun(taskID int64, cause string, at time.Time) (CronRun, error) {
	run := CronRun{TaskID: taskID, Cause: cause, Status: CronRunning, Started: at}
	return run, s.inTx(func(tx *sql.Tx) error {
		res, err := tx.Exec("INSERT INTO cron_runs (task_id, cause, status, started) VALUES (?, ?, ?, ?)",
			taskID, cause, run.Status, at.UnixMilli())
		if err != nil {
			return err
		}
		if run.ID, err = res.LastInsertId(); err != nil {
			return err
		}
		_, err = tx.Exec("DELETE FROM cron_runs WHERE task_id = ? AND id NOT IN "+
			"(SELECT id FROM cron_runs WHERE task_id = ? ORDER BY id DESC LIMIT ?)", taskID, taskID, keptCronRuns)
		return err
	})
}

// FinishCronRun stores the end of a run: nothing when its task was removed
// meanwhile.
func (s *Store) FinishCronRun(run CronRun) error {
	var finished sql.NullInt64
	if run.Finished != nil {
		finished = sql.NullInt64{Int64: run.Finished.UnixMilli(), Valid: true}
	}
	_, err := s.db.Exec("UPDATE cron_runs SET status = ?, finished = ?, exit_code = ?, error = ?, output = ? WHERE id = ?",
		run.Status, finished, run.ExitCode, run.Error, run.Output, run.ID)
	return err
}

// InterruptCronRuns ends the runs left running by a daemon that did not
// stop cleanly: when they ended is unknown.
func (s *Store) InterruptCronRuns() error {
	_, err := s.db.Exec("UPDATE cron_runs SET status = ? WHERE status = ?", CronInterrupted, CronRunning)
	return err
}

func scanCronRun(r *sql.Rows) (CronRun, error) {
	var run CronRun
	var started int64
	var finished, exitCode sql.NullInt64
	err := r.Scan(&run.ID, &run.TaskID, &run.Cause, &run.Status, &started, &finished, &exitCode, &run.Error, &run.Output)
	run.Started = time.UnixMilli(started)
	if finished.Valid {
		at := time.UnixMilli(finished.Int64)
		run.Finished = &at
	}
	if exitCode.Valid {
		code := int(exitCode.Int64)
		run.ExitCode = &code
	}
	return run, err
}

// CronRuns returns the runs of a task, the latest first, without their
// output.
func (s *Store) CronRuns(taskID int64) ([]CronRun, error) {
	return queryList(s.db, "SELECT id, task_id, cause, status, started, finished, exit_code, error, '' "+
		"FROM cron_runs WHERE task_id = ? ORDER BY id DESC", scanCronRun, taskID)
}

// LastCronRuns returns the latest run of each task by its id, without its
// output.
func (s *Store) LastCronRuns() (map[int64]CronRun, error) {
	list, err := queryList(s.db, "SELECT id, task_id, cause, status, started, finished, exit_code, error, '' "+
		"FROM cron_runs WHERE id IN (SELECT MAX(id) FROM cron_runs GROUP BY task_id)", scanCronRun)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]CronRun, len(list))
	for _, run := range list {
		out[run.TaskID] = run
	}
	return out, nil
}

// CronRun returns a run of a task with its output, and whether it exists.
func (s *Store) CronRun(taskID, id int64) (CronRun, bool, error) {
	list, err := queryList(s.db, "SELECT id, task_id, cause, status, started, finished, exit_code, error, output "+
		"FROM cron_runs WHERE task_id = ? AND id = ?", scanCronRun, taskID, id)
	if err != nil || len(list) == 0 {
		return CronRun{}, false, err
	}
	return list[0], true, nil
}

// uniqueCronTask turns the UNIQUE (name) failure into ErrCronTaskExists.
func uniqueCronTask(err error) error {
	if strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return ErrCronTaskExists
	}
	return err
}
