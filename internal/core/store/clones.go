package store

import (
	"database/sql"
	"encoding/json"
)

// Clone is another instance of a project: a worktree of its Git repository,
// served by a host of its own. It is kept until the clone is removed, even
// once its host is.
type Clone struct {
	Host   string `json:"host"`
	Source string `json:"source"` // the host it was cloned from
	// Path is the worktree, and GitDir the Git directory of the repository
	// it belongs to
	Path   string `json:"path"`
	GitDir string `json:"git_dir"`
	Branch string `json:"branch"`
	// Databases are those created for it
	Databases []CloneDatabase `json:"databases"`
}

// CloneDatabase is a database created for a clone.
type CloneDatabase struct {
	Engine string `json:"engine"`
	Name   string `json:"name"`
}

func scanClone(r *sql.Rows) (Clone, error) {
	var c Clone
	var databases string
	if err := r.Scan(&c.Host, &c.Source, &c.Path, &c.GitDir, &c.Branch, &databases); err != nil {
		return c, err
	}
	return c, json.Unmarshal([]byte(databases), &c.Databases)
}

const cloneColumns = "host, source, path, git_dir, branch, databases"

// Clones returns the clones, by host.
func (s *Store) Clones() ([]Clone, error) {
	return queryList(s.db, "SELECT "+cloneColumns+" FROM clones ORDER BY host", scanClone)
}

// Clone returns the clone served by host and whether it exists.
func (s *Store) Clone(host string) (Clone, bool, error) {
	list, err := queryList(s.db, "SELECT "+cloneColumns+" FROM clones WHERE host = ?", scanClone, host)
	if err != nil || len(list) == 0 {
		return Clone{}, false, err
	}
	return list[0], true, nil
}

// SaveClone records a clone, replacing what was recorded for its host.
func (s *Store) SaveClone(c Clone) error {
	if c.Databases == nil {
		c.Databases = []CloneDatabase{}
	}
	databases, err := json.Marshal(c.Databases)
	if err != nil {
		return err
	}
	_, err = s.db.Exec("INSERT OR REPLACE INTO clones ("+cloneColumns+") VALUES (?, ?, ?, ?, ?, ?)",
		c.Host, c.Source, c.Path, c.GitDir, c.Branch, string(databases))
	return err
}

// RemoveClone forgets a clone.
func (s *Store) RemoveClone(host string) error {
	_, err := s.db.Exec("DELETE FROM clones WHERE host = ?", host)
	return err
}
