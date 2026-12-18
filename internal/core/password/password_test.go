package password

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/leobsst/frankenmanager/internal/command/commandtest"
	"github.com/leobsst/frankenmanager/internal/core/dbpasswords"
	"github.com/leobsst/frankenmanager/internal/core/store"
)

// fakeDB accepts one root password and records the commands.
type fakeDB struct {
	password string
	down     int // attempts refused before the server is up
	calls    []string
}

func (d *fakeDB) Exec(_ context.Context, container string, cmd ...string) (int, string) {
	d.calls = append(d.calls, container+" "+strings.Join(cmd, " "))
	if d.down > 0 {
		d.down--
		return 1, "Can't connect"
	}
	if cmd[3] != "-p"+d.password {
		return 1, "Access denied"
	}
	if strings.HasPrefix(cmd[5], "ALTER USER") {
		d.password = strings.Split(cmd[5], "'")[5]
	}
	return 0, ""
}

func newManager(t *testing.T, db *fakeDB) (*Manager, *commandtest.Log, *int) {
	t.Helper()
	log := &commandtest.Log{}
	s, err := store.Open(filepath.Join(t.TempDir(), "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	m := New(dbpasswords.Of(s), db, log)
	sleeps := 0
	m.Sleep = func(time.Duration) { sleeps++ }
	return m, log, &sleeps
}

func TestSyncFromHistory(t *testing.T) {
	db := &fakeDB{password: "old"}
	m, log, _ := newManager(t, db)
	for _, p := range []string{"older", "old"} {
		if err := m.History.Add("mariadb", p); err != nil {
			t.Fatal(err)
		}
	}

	ok, err := m.Sync(context.Background(), "mariadb", "franken_mariadb", "new")
	if err != nil || !ok {
		t.Fatalf("sync = %v, %v", ok, err)
	}
	if db.password != "new" {
		t.Errorf("server password = %q", db.password)
	}
	want := []string{
		"franken_mariadb mariadb -u root -pnew -e SELECT 1",
		"franken_mariadb mariadb -u root -pold -e SELECT 1",
		"franken_mariadb mariadb -u root -pold -e ALTER USER 'root'@'%' IDENTIFIED BY 'new'; " +
			"ALTER USER 'root'@'localhost' IDENTIFIED BY 'new'; FLUSH PRIVILEGES;",
	}
	if !slices.Equal(db.calls, want) {
		t.Errorf("calls =\n%s", strings.Join(db.calls, "\n"))
	}
	if !slices.Equal(log.Lines, []string{"success: MariaDB password updated to match the configuration"}) {
		t.Errorf("log = %v", log.Lines)
	}
	if got, _ := m.History.Passwords("mariadb"); !slices.Equal(got, []string{"older", "old", "new"}) {
		t.Errorf("history = %v", got)
	}
}

func TestSyncAlreadyInSyncAfterRetries(t *testing.T) {
	db := &fakeDB{password: "pw", down: 2}
	m, log, sleeps := newManager(t, db)
	ok, err := m.Sync(context.Background(), "mysql", "franken_mysql", "pw")
	if err != nil || !ok || *sleeps != 2 {
		t.Fatalf("sync = %v, %v, %d sleeps", ok, err, *sleeps)
	}
	if !slices.Equal(log.Lines, []string{"info: MySQL password already in sync"}) {
		t.Errorf("log = %v", log.Lines)
	}
	if got, _ := m.History.Passwords("mysql"); !slices.Equal(got, []string{"pw"}) {
		t.Errorf("history = %v", got)
	}
}

func TestSyncGivesUp(t *testing.T) {
	db := &fakeDB{password: "unknown"}
	m, log, sleeps := newManager(t, db)
	m.Retries = 3
	ok, err := m.Sync(context.Background(), "mariadb", "franken_mariadb", "new")
	if err != nil || ok || *sleeps != 2 {
		t.Fatalf("sync = %v, %v, %d sleeps", ok, err, *sleeps)
	}
	if !slices.Equal(log.Lines, []string{"info: MariaDB password sync skipped (could not connect)"}) {
		t.Errorf("log = %v", log.Lines)
	}
}

func TestSyncAllSkipsPostgreSQLAndMissingPasswords(t *testing.T) {
	db := &fakeDB{password: "pw"}
	m, _, _ := newManager(t, db)
	err := m.SyncAll(context.Background(), []string{"postgresql", "mysql", "mariadb"},
		map[string]string{"postgresql": "pg", "mysql": "pw"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"franken_mysql mysql -u root -ppw -e SELECT 1"}; !slices.Equal(db.calls, want) {
		t.Errorf("calls = %v", db.calls)
	}
}
