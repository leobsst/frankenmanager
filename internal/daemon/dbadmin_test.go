package daemon

import (
	"testing"

	"github.com/leobsst/frankenmanager/internal/core/dbadmin"
)

// The database admin link must be one the requester can open: the name of
// the admin UI behind the reverse proxy only on this machine, the published
// port at the address of this machine on another device, nothing when its
// port is not published beyond 127.0.0.1.
func TestDBAdminURL(t *testing.T) {
	pma := dbadmin.Site{Service: "phpmyadmin", Domain: dbadmin.PHPMyAdminDomain, Port: "8080"}
	pg := dbadmin.Site{Service: "pgadmin", Domain: dbadmin.PGAdminDomain, Port: "8081"}
	cases := map[string]struct {
		site    dbadmin.Site
		exposed bool
		remote  bool
		host    string
		want    string
	}{
		"this machine":                      {pma, false, false, "127.0.0.1", "https://phpmyadmin.frankenmanager.test"},
		"this machine, pgAdmin":             {pg, false, false, "127.0.0.1", "https://pgadmin.frankenmanager.test"},
		"this machine, ports exposed":       {pma, true, false, "frankenmanager.test", "https://phpmyadmin.frankenmanager.test"},
		"remote, port on 127.0.0.1 only":    {pma, false, true, "192.168.1.20", ""},
		"remote, LAN address":               {pma, true, true, "192.168.1.20", "http://192.168.1.20:8080"},
		"remote, pgAdmin":                   {pg, true, true, "192.168.1.20", "http://192.168.1.20:8081"},
		"remote, name of the remote access": {pma, true, true, "dev.example.com", "http://dev.example.com:8080"},
		"remote, IPv6":                      {pma, true, true, "fd00::20", "http://[fd00::20]:8080"},
		"remote, address unknown":           {pma, true, true, "", ""},
	}
	for name, c := range cases {
		if got := dbAdminURL(c.site, c.exposed, c.remote, c.host); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
