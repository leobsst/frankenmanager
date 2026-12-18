package store

import "database/sql"

// NodeApp is a Node.js project FrankenManager runs in a container of its
// own. Its domain is also a proxy host (see Proxies), to the port the app
// listens on: what applies to a proxy host applies to it.
type NodeApp struct {
	Domain string `json:"domain"`
	// Directory is the project, relative to the projects root
	Directory string `json:"directory"`
	Version   string `json:"version"` // major version of Node.js
	Command   string `json:"command"` // run by a shell in Directory
	Port      int    `json:"port"`    // on 127.0.0.1, handed as PORT
}

const nodeAppColumns = "n.domain, n.directory, n.version, n.command, n.port"

func scanNodeApp(r *sql.Rows) (NodeApp, error) {
	var a NodeApp
	return a, r.Scan(&a.Domain, &a.Directory, &a.Version, &a.Command, &a.Port)
}

// NodeApps returns the Node.js apps, in insertion order. One whose proxy
// host is gone, removed by an earlier release, is left out.
func (s *Store) NodeApps() ([]NodeApp, error) {
	return queryList(s.db, "SELECT "+nodeAppColumns+" FROM node_apps n JOIN proxies p ON p.domain = n.domain ORDER BY p.id", scanNodeApp)
}

// NodeApp returns the Node.js app of a domain and whether it is one.
func (s *Store) NodeApp(domain string) (NodeApp, bool, error) {
	apps, err := queryList(s.db, "SELECT "+nodeAppColumns+" FROM node_apps n JOIN proxies p ON p.domain = n.domain WHERE n.domain = ?",
		scanNodeApp, domain)
	if err != nil || len(apps) == 0 {
		return NodeApp{}, false, err
	}
	return apps[0], true, nil
}

// SaveNodeApp records a Node.js app and its proxy host, to target, replacing
// what was recorded for its domain.
func (s *Store) SaveNodeApp(a NodeApp, target string) error {
	return s.inTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT INTO proxies (domain, target) VALUES (?, ?) "+
			"ON CONFLICT(domain) DO UPDATE SET target = excluded.target", a.Domain, target); err != nil {
			return err
		}
		_, err := tx.Exec("INSERT OR REPLACE INTO node_apps (domain, directory, version, command, port) VALUES (?, ?, ?, ?, ?)",
			a.Domain, a.Directory, a.Version, a.Command, a.Port)
		return err
	})
}
