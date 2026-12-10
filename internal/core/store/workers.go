package store

import (
	"database/sql"
	"errors"
	"strings"
)

// Worker is a long-running command of a PHP domain (a queue consumer, a
// scheduler...), run by the supervisor of its PHP container.
type Worker struct {
	ID     int64  `json:"id"`
	Domain string `json:"domain"`
	Name   string `json:"name"`
	// Command is a shell command line, run in Directory
	Command string `json:"command"`
	// Directory is relative to the projects root
	Directory   string `json:"directory"`
	Processes   int    `json:"processes"`
	Autostart   bool   `json:"autostart"`
	Autorestart bool   `json:"autorestart"`
	// PHPVersion is the version of the domain, "" when the domain is gone
	PHPVersion string `json:"php"`
}

// ErrWorkerExists is returned when the domain already has a worker of
// that name.
var ErrWorkerExists = errors.New("worker exists")

const workerColumns = "w.id, w.domain, w.name, w.command, w.directory, w.processes, w.autostart, w.autorestart, " +
	"COALESCE(d.php_version, '') FROM workers w LEFT JOIN domains d ON d.domain = w.domain"

func scanWorker(r *sql.Rows) (Worker, error) {
	var w Worker
	return w, r.Scan(&w.ID, &w.Domain, &w.Name, &w.Command, &w.Directory, &w.Processes, &w.Autostart,
		&w.Autorestart, &w.PHPVersion)
}

// Workers returns the workers, by domain then name.
func (s *Store) Workers() ([]Worker, error) {
	return queryList(s.db, "SELECT "+workerColumns+" ORDER BY w.domain, w.name", scanWorker)
}

// Worker returns a worker and whether it exists.
func (s *Store) Worker(id int64) (Worker, bool, error) {
	list, err := queryList(s.db, "SELECT "+workerColumns+" WHERE w.id = ?", scanWorker, id)
	if err != nil || len(list) == 0 {
		return Worker{}, false, err
	}
	return list[0], true, nil
}

// AddWorker stores a new worker and returns its id, ErrWorkerExists when
// its domain has one of that name.
func (s *Store) AddWorker(w Worker) (int64, error) {
	res, err := s.db.Exec("INSERT INTO workers (domain, name, command, directory, processes, autostart, autorestart) "+
		"VALUES (?, ?, ?, ?, ?, ?, ?)", w.Domain, w.Name, w.Command, w.Directory, w.Processes, w.Autostart, w.Autorestart)
	if err != nil {
		return 0, uniqueWorker(err)
	}
	return res.LastInsertId()
}

// UpdateWorker replaces a worker (by its id), and reports whether it
// exists. ErrWorkerExists when its domain has another of that name.
func (s *Store) UpdateWorker(w Worker) (bool, error) {
	res, err := s.db.Exec("UPDATE workers SET domain = ?, name = ?, command = ?, directory = ?, processes = ?, "+
		"autostart = ?, autorestart = ? WHERE id = ?",
		w.Domain, w.Name, w.Command, w.Directory, w.Processes, w.Autostart, w.Autorestart, w.ID)
	if err != nil {
		return false, uniqueWorker(err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// RemoveWorkers removes workers by id.
func (s *Store) RemoveWorkers(ids []int64) error {
	return s.inTx(func(tx *sql.Tx) error {
		for _, id := range ids {
			if _, err := tx.Exec("DELETE FROM workers WHERE id = ?", id); err != nil {
				return err
			}
		}
		return nil
	})
}

// RemoveWorkersOf removes the workers of domains.
func (s *Store) RemoveWorkersOf(domains []string) error {
	return s.execEach("DELETE FROM workers WHERE domain = ?", domains)
}

// uniqueWorker turns the UNIQUE (domain, name) failure into ErrWorkerExists.
func uniqueWorker(err error) error {
	if strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return ErrWorkerExists
	}
	return err
}
