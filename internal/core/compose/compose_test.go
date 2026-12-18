package compose

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leobsst/frankenmanager/internal/core/store"
)

// The testdata files are the reference outputs of earlier releases for the
// same arguments, without the DNS container: Build must keep producing them
// byte for byte.
func TestBuildMatchesReference(t *testing.T) {
	all := []string{"postgresql", "mysql", "mariadb"}
	cases := map[string]Options{
		"dev_default":      {PHPVersions: []string{"8.3"}},
		"prod_default":     {PHPVersions: []string{"8.3"}, Production: true},
		"dev_all":          {PHPVersions: []string{"8.5", "8.2", "8.4"}, DBEngines: all, Redis: true, Websocket: true},
		"prod_all":         {PHPVersions: []string{"8.5", "8.2", "8.4"}, Production: true, DBEngines: all, Redis: true, Websocket: true},
		"dev_postgresql":   {PHPVersions: []string{"8.4"}, DBEngines: []string{"postgresql"}, Redis: true},
		"prod_postgresql":  {PHPVersions: []string{"8.4"}, Production: true, DBEngines: []string{"postgresql"}, Websocket: true},
		"dev_mysql_no_php": {DBEngines: []string{"mysql"}, Websocket: true},
		"prod_no_db":       {PHPVersions: []string{"8.3"}, Production: true, DBEngines: []string{}},
		"dev_no_db_redis":  {PHPVersions: []string{"8.3"}, DBEngines: []string{}, Redis: true},
	}
	for name, o := range cases {
		// The references predate PMA_ENABLED and PGADMIN_ENABLED: both on
		o.PHPMyAdmin, o.PGAdmin = true, true
		t.Run(name, func(t *testing.T) {
			want, err := os.ReadFile(filepath.Join("testdata", name+".yml"))
			if err != nil {
				t.Fatal(err)
			}
			if got := Build(o); got != string(want) {
				t.Errorf("Build differs from the reference:\n--- got\n%s\n--- want\n%s", got, want)
			}
		})
	}
}

func TestWritePHPMyAdminConfigInDevelopmentOnly(t *testing.T) {
	for _, tc := range []struct {
		name string
		o    Options
		want bool
	}{
		{"dev mariadb", Options{PHPMyAdmin: true}, true},
		{"dev mariadb, phpMyAdmin disabled", Options{}, false},
		{"dev postgresql only", Options{DBEngines: []string{"postgresql"}, PHPMyAdmin: true}, false},
		{"prod mariadb", Options{Production: true, PHPMyAdmin: true}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path, err := Write(dir, tc.o)
			if err != nil {
				t.Fatal(err)
			}
			if path != filepath.Join(dir, FileName) {
				t.Errorf("path = %s", path)
			}
			data, err := os.ReadFile(path)
			if err != nil || string(data) != Build(tc.o) {
				t.Errorf("compose file not written: %v", err)
			}
			pma, err := os.ReadFile(filepath.Join(dir, PHPMyAdminConfigPath))
			if got := err == nil; got != tc.want {
				t.Fatalf("phpMyAdmin config written = %v, want %v", got, tc.want)
			}
			if tc.want && string(pma) != PHPMyAdminConfig {
				t.Errorf("phpMyAdmin config = %q", pma)
			}
		})
	}
}

// Redis requires REDIS_PASSWORD when it is set, read by the container's
// shell rather than written in the file, and listens in production on
// REDIS_BIND_ADDRESS (127.0.0.1 without a password), not on the
// BIND_ADDRESS of the other services.
func TestRedisServiceAuthentication(t *testing.T) {
	for _, production := range []bool{false, true} {
		got := strings.Join(redisService(production), "\n")
		for _, want := range []string{
			"      REDIS_PASSWORD: ${REDIS_PASSWORD:-}",
			`$${REDIS_PASSWORD:+--requirepass \"$$REDIS_PASSWORD\"}"]`,
			`export REDISCLI_AUTH=\"$$REDIS_PASSWORD\"`,
		} {
			if !strings.Contains(got, want) {
				t.Errorf("production=%v: missing %q in:\n%s", production, want, got)
			}
		}
		if production && (!strings.Contains(got, "--bind ${REDIS_BIND_ADDRESS:-127.0.0.1}") ||
			strings.Contains(got, "${BIND_ADDRESS")) {
			t.Errorf("production Redis must bind REDIS_BIND_ADDRESS:\n%s", got)
		}
	}
}

// The reverse proxy mounts the static sites and the projects root only
// when there are static hosts.
func TestCaddyServiceStaticSites(t *testing.T) {
	mounts := []string{
		"      CUSTOM_PATH: ${CUSTOM_PATH}\n",
		"      - ${CADDY_DIR:-./caddy}/sites/static:/etc/caddy/sites/static:ro\n",
		"      - ${CUSTOM_PATH}:/${CUSTOM_PATH}:ro\n",
	}
	with := Build(Options{StaticSites: true})
	without := Build(Options{})
	for _, m := range mounts {
		if !strings.Contains(with, m) {
			t.Errorf("missing %q in:\n%s", m, with)
		}
		if strings.Contains(without, m) {
			t.Errorf("unexpected %q without static sites", m)
		}
	}
}

func TestBuildLeavesOutDisabledAdminUIs(t *testing.T) {
	all := []string{"postgresql", "mysql", "mariadb"}
	for _, tc := range []struct {
		name         string
		o            Options
		pma, pgadmin bool
	}{
		{"both", Options{DBEngines: all, PHPMyAdmin: true, PGAdmin: true}, true, true},
		{"phpMyAdmin only", Options{DBEngines: all, PHPMyAdmin: true}, true, false},
		{"pgAdmin only", Options{DBEngines: all, PGAdmin: true}, false, true},
		{"none", Options{DBEngines: all}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := Build(tc.o)
			if strings.Contains(got, "\n  phpmyadmin:\n") != tc.pma {
				t.Errorf("phpmyadmin service: want %v", tc.pma)
			}
			if strings.Contains(got, "\n  pgadmin:\n") != tc.pgadmin {
				t.Errorf("pgadmin service: want %v", tc.pgadmin)
			}
		})
	}
}

// What the user types reaches the app as it is: neither YAML nor compose
// reads the quotes, the # or the $ of a command.
func TestNodeService(t *testing.T) {
	o := Options{DBEngines: []string{}, RootCA: true, NodeApps: []store.NodeApp{
		{Domain: "nuxt.test", Directory: "mono/apps/web", Version: "22", Command: `npm run dev -- --port "$PORT" # 100%`, Port: 13000},
	}}
	got := Build(o)
	for _, want := range []string{
		"  franken-node-nuxt.test:\n    container_name: franken-node-nuxt.test\n    image: custom-node:22\n",
		"    network_mode: host\n",
		"    user: ${UID}:${GID}\n",
		"      FRANKEN_DIRECTORY: \"mono/apps/web\"\n",
		`      FRANKEN_COMMAND: "npm run dev -- --port \"$$PORT\" # 100%"` + "\n",
		"      PORT: '13000'\n      HOST: 127.0.0.1\n",
		"      - ${CADDY_DIR:-./caddy}/certs/rootCA.pem:",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if o.RootCA = false; strings.Contains(Build(o), "rootCA.pem") {
		t.Error("a missing root CA is mounted: Docker would create a directory there")
	}
}
