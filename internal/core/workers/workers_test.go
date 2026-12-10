package workers

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leobsst/frankenmanager/internal/core/store"
)

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestWriteConfigs(t *testing.T) {
	dir := t.TempDir()
	queue := store.Worker{ID: 3, Domain: "shop.test", Name: "queue", Command: "php artisan queue:work --tries=3",
		Directory: "it's/shop", Processes: 2, Autostart: true, Autorestart: false, PHPVersion: "8.4"}
	gone := store.Worker{ID: 4, Domain: "gone.test", Name: "old", Command: "true", Processes: 1}
	if err := WriteConfigs(dir, "/home/me/Sites", []store.Worker{queue, gone}); err != nil {
		t.Fatal(err)
	}

	// The script runs the command as written, in its directory quoted for sh
	script := read(t, filepath.Join(VersionDir(dir, "8.4"), "programs", "worker-3.sh"))
	if !strings.Contains(script, "cd '/home/me/Sites/it'\\''s/shop' || exit 1\nphp artisan queue:work --tries=3\n") {
		t.Errorf("script:\n%s", script)
	}
	conf := read(t, filepath.Join(VersionDir(dir, "8.4"), "programs", "worker-3.conf"))
	for _, want := range []string{"[program:worker-3]\n", "numprocs=2\n", "autostart=true\n", "autorestart=false\n",
		"stdout_logfile=/var/log/workers/worker-3_%(process_num)02d.log\n"} {
		if !strings.Contains(conf, want) {
			t.Errorf("conf misses %q:\n%s", want, conf)
		}
	}
	// Every version has its supervisord, the workers of no domain run nowhere
	for _, v := range []string{"8.2", "8.3", "8.5"} {
		entries, err := os.ReadDir(filepath.Join(VersionDir(dir, v), "programs"))
		if err != nil || len(entries) != 0 {
			t.Errorf("PHP %s programs: %v %v", v, entries, err)
		}
		if conf := read(t, filepath.Join(VersionDir(dir, v), "supervisord.conf")); !strings.Contains(conf, "supervisord-php-"+v+".log") {
			t.Errorf("PHP %s supervisord.conf:\n%s", v, conf)
		}
	}

	// A changed command changes the revision of the program, so that
	// `supervisorctl update` restarts it; a removed worker loses its files
	queue.Command = "php artisan queue:work --tries=5"
	if err := WriteConfigs(dir, "/home/me/Sites", []store.Worker{queue}); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(VersionDir(dir, "8.4"), "programs", "worker-3.conf")) == conf {
		t.Error("the program did not change with its command")
	}
	queue.PHPVersion = "8.5"
	if err := WriteConfigs(dir, "/home/me/Sites", []store.Worker{queue}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(VersionDir(dir, "8.4"), "programs", "worker-3.conf")); !os.IsNotExist(err) {
		t.Errorf("the worker stayed in PHP 8.4: %v", err)
	}
	if _, err := os.Stat(filepath.Join(VersionDir(dir, "8.5"), "programs", "worker-3.sh")); err != nil {
		t.Errorf("the worker is not in PHP 8.5: %v", err)
	}
}

func TestState(t *testing.T) {
	status := parseStatus(`worker-3:worker-3_00           RUNNING   pid 41, uptime 0:00:12
worker-3:worker-3_01           BACKOFF   Exited too quickly (process log may have details)
worker-4:worker-4_00           STOPPED   Dec 10 09:12 AM
worker-5:worker-5_00           RUNNING   pid 50, uptime 1:00:00
worker-5:worker-5_01           STOPPED   Not started
other                          RUNNING   pid 9, uptime 0:00:01
`)
	if p := status["worker-3"]; len(p) != 2 || p[0].Name != "worker-3_00" || p[0].Detail != "pid 41, uptime 0:00:12" {
		t.Errorf("worker-3: %+v", p)
	}
	for id, want := range map[int64]string{3: "error", 4: "stopped", 5: "partial", 6: "pending"} {
		if got, _ := state(status, store.Worker{ID: id}); got != want {
			t.Errorf("worker-%d: %s, want %s", id, got, want)
		}
	}
	if got, _ := state(nil, store.Worker{ID: 3}); got != "unavailable" {
		t.Errorf("no supervisord: %s", got)
	}
}
