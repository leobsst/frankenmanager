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
	// Project is the directory of the project its host serves
	Project string `json:"project"`
	// OriginHost and OriginTop are the host and the top directory of the
	// project it comes from, which the templates of the repository describe:
	// its source, or the origin of its source when that is a clone too.
	// Suffix tells its databases from those of the origin, "" when it uses
	// the same
	OriginHost string `json:"origin_host"`
	OriginTop  string `json:"origin_top"`
	Suffix     string `json:"suffix"`
}

// CloneDatabase is a database created for a clone.
type CloneDatabase struct {
	Engine string `json:"engine"`
	Name   string `json:"name"`
}

func scanClone(r *sql.Rows) (Clone, error) {
	var c Clone
	var databases string
	if err := r.Scan(&c.Host, &c.Source, &c.Path, &c.GitDir, &c.Branch, &databases,
		&c.Project, &c.OriginHost, &c.OriginTop, &c.Suffix); err != nil {
		return c, err
	}
	return c, json.Unmarshal([]byte(databases), &c.Databases)
}

const selectClones = "SELECT c.host, source, path, git_dir, branch, databases, COALESCE(project, ''), COALESCE(origin_host, ''), " +
	"COALESCE(origin_top, ''), COALESCE(suffix, '') FROM clones c LEFT JOIN clone_options o ON o.host = c.host"

// Clones returns the clones, by host.
func (s *Store) Clones() ([]Clone, error) {
	return queryList(s.db, selectClones+" ORDER BY c.host", scanClone)
}

// Clone returns the clone served by host and whether it exists.
func (s *Store) Clone(host string) (Clone, bool, error) {
	list, err := queryList(s.db, selectClones+" WHERE c.host = ?", scanClone, host)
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
	return s.inTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT OR REPLACE INTO clones (host, source, path, git_dir, branch, databases) VALUES (?, ?, ?, ?, ?, ?)",
			c.Host, c.Source, c.Path, c.GitDir, c.Branch, string(databases)); err != nil {
			return err
		}
		_, err := tx.Exec("INSERT OR REPLACE INTO clone_options (host, project, origin_host, origin_top, suffix) VALUES (?, ?, ?, ?, ?)",
			c.Host, c.Project, c.OriginHost, c.OriginTop, c.Suffix)
		return err
	})
}

// RemoveClone forgets a clone, with the secrets of its own.
func (s *Store) RemoveClone(host string) error {
	return s.inTx(func(tx *sql.Tx) error {
		for _, stmt := range []string{
			"DELETE FROM clones WHERE host = ?",
			"DELETE FROM clone_options WHERE host = ?",
			"DELETE FROM secrets WHERE instr(project, '@') > 0 AND substr(project, instr(project, '@') + 1) = ?",
		} {
			if _, err := tx.Exec(stmt, host); err != nil {
				return err
			}
		}
		return nil
	})
}
