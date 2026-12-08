package dbadmin

import (
	"slices"
	"testing"

	"github.com/leobsst/frankenmanager/internal/core/env"
)

// An admin UI is served when enabled, in development, with its engine.
func TestSites(t *testing.T) {
	cases := map[string][]Site{
		"":                                       {{"phpmyadmin", PHPMyAdminDomain, "8080"}},
		"PMA_PORT=9000\nDB_ENGINES=mysql":        {{"phpmyadmin", PHPMyAdminDomain, "9000"}},
		"DB_ENGINES=postgresql,mariadb":          {{"phpmyadmin", PHPMyAdminDomain, "8080"}, {"pgadmin", PGAdminDomain, "8081"}},
		"DB_ENGINES=postgresql\nPGADMIN_PORT=82": {{"pgadmin", PGAdminDomain, "82"}},
		"APP_ENV=prod\nDB_ENGINES=postgresql,mariadb":        nil,
		"PMA_ENABLED=false":                                  nil,
		"PMA_ENABLED=false\nDB_ENGINES=postgresql,mariadb":   {{"pgadmin", PGAdminDomain, "8081"}},
		"PGADMIN_ENABLED=false\nDB_ENGINES=postgresql":       nil,
		"PGADMIN_ENABLED=false\nDB_ENGINES=postgresql,mysql": {{"phpmyadmin", PHPMyAdminDomain, "8080"}},
	}
	for content, want := range cases {
		if got := Sites(env.FromMap(env.Parse(content))); !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", content, got, want)
		}
	}
}
