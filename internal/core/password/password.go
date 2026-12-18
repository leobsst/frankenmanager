// Package password syncs the database root passwords with the configuration.
//
// When the configuration holds a new password, the running server still has
// the old one: the old ones are kept (package dbpasswords), the right one is
// found by trying them, then ALTER USER sets the new one. Only
// MariaDB and MySQL need it: PostgreSQL reads POSTGRES_PASSWORD on start.
package password

import (
	"context"
	"fmt"
	"time"

	"github.com/leobsst/frankenmanager/internal/core/compose"
	"github.com/leobsst/frankenmanager/internal/i18n"
)

// DefaultRetries is how many times (one per second) a server is tried
// before giving up, while it starts.
const DefaultRetries = 30

// Execer runs a command in a container (docker.Manager).
type Execer interface {
	Exec(ctx context.Context, container string, command ...string) (int, string)
}

// Logger receives the progress messages.
type Logger interface {
	Info(msg string)
	Success(msg string)
	Error(msg string)
}

// History keeps the passwords the servers had (dbpasswords.History).
type History interface {
	// Passwords returns those of engine, oldest first
	Passwords(engine string) ([]string, error)
	// Add records the latest one
	Add(engine, password string) error
}

// Manager syncs the passwords of a data directory's servers.
type Manager struct {
	History History
	Docker  Execer
	Log     Logger
	Retries int
	Sleep   func(time.Duration)
}

// New returns a Manager.
func New(history History, docker Execer, log Logger) *Manager {
	return &Manager{History: history, Docker: docker, Log: log, Retries: DefaultRetries, Sleep: time.Sleep}
}

func client(engine string) string {
	if engine == "mariadb" {
		return "mariadb"
	}
	return "mysql"
}

func label(engine string) string {
	if engine == "mariadb" {
		return "MariaDB"
	}
	return "MySQL"
}

func (m *Manager) works(ctx context.Context, engine, container, password string) bool {
	code, _ := m.Docker.Exec(ctx, container, client(engine), "-u", "root", "-p"+password, "-e", "SELECT 1")
	return code == 0
}

// working returns the password the server accepts: the new one first, then
// the history from the most recent; "" when none works.
func (m *Manager) working(ctx context.Context, engine, container, newPassword string, history []string) string {
	if m.works(ctx, engine, container, newPassword) {
		return newPassword
	}
	for i := len(history) - 1; i >= 0; i-- {
		if m.works(ctx, engine, container, history[i]) {
			return history[i]
		}
	}
	return ""
}

// Sync sets newPassword on a MariaDB or MySQL server. It reports whether
// the server ends up with it.
func (m *Manager) Sync(ctx context.Context, engine, container, newPassword string) (bool, error) {
	history, err := m.History.Passwords(engine)
	if err != nil {
		return false, err
	}
	current := ""
	for i := 0; i < m.Retries && current == ""; i++ {
		if i > 0 {
			m.Sleep(time.Second)
		}
		current = m.working(ctx, engine, container, newPassword, history)
	}
	if current == "" {
		m.Log.Info(i18n.Tf("%s password sync skipped (could not connect)", label(engine)))
		return false, nil
	}
	if current == newPassword {
		if err := m.History.Add(engine, newPassword); err != nil {
			return false, err
		}
		m.Log.Info(i18n.Tf("%s password already in sync", label(engine)))
		return true, nil
	}

	sql := fmt.Sprintf("ALTER USER 'root'@'%%' IDENTIFIED BY '%s'; "+
		"ALTER USER 'root'@'localhost' IDENTIFIED BY '%s'; FLUSH PRIVILEGES;", newPassword, newPassword)
	if code, _ := m.Docker.Exec(ctx, container, client(engine), "-u", "root", "-p"+current, "-e", sql); code != 0 {
		m.Log.Error(i18n.Tf("Failed to sync %s password", label(engine)))
		return false, nil
	}
	if err := m.History.Add(engine, newPassword); err != nil {
		return false, err
	}
	m.Log.Success(i18n.Tf("%s password updated to match the configuration", label(engine)))
	return true, nil
}

// SyncAll syncs the password of every enabled MariaDB and MySQL server.
// passwords maps an engine to its configured password; engines without one are
// skipped.
func (m *Manager) SyncAll(ctx context.Context, engines []string, passwords map[string]string) error {
	for _, engine := range engines {
		if engine != "mariadb" && engine != "mysql" {
			continue
		}
		if passwords[engine] == "" {
			continue
		}
		if _, err := m.Sync(ctx, engine, compose.DBContainers[engine], passwords[engine]); err != nil {
			return err
		}
	}
	return nil
}
