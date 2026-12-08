// Package dbadmin names the database admin UIs behind the reverse proxy:
// phpMyAdmin at https://phpmyadmin.frankenmanager.test and pgAdmin at
// https://pgadmin.frankenmanager.test, in development, when they run (see
// env.PHPMyAdminRuns and env.PGAdminRuns).
//
// They log in as root: like the dashboard names, each gets a certificate
// and a hosts entry on this machine, never a record of the LAN DNS server,
// and the reverse proxy only lets loopback clients reach them.
package dbadmin

import (
	"net"

	"github.com/leobsst/frankenmanager/internal/core/env"
)

const (
	// PHPMyAdminDomain serves phpMyAdmin.
	PHPMyAdminDomain = "phpmyadmin.frankenmanager.test"
	// PGAdminDomain serves pgAdmin.
	PGAdminDomain = "pgadmin.frankenmanager.test"
)

// AllDomains are the names of every admin UI, running or not: their hosts
// entries are removed on stop, also once turned off while running.
var AllDomains = []string{PHPMyAdminDomain, PGAdminDomain}

// Site is an admin UI the reverse proxy serves.
type Site struct {
	Service string // optional service: phpmyadmin, pgadmin
	Domain  string
	Port    string // host port, on 127.0.0.1
}

// Target is the upstream the reverse proxy forwards Domain to.
func (s Site) Target() string { return net.JoinHostPort("127.0.0.1", s.Port) }

// URL is the address of the admin UI on this machine.
func (s Site) URL() string { return "https://" + s.Domain }

// Sites returns the admin UIs that run, phpMyAdmin first.
func Sites(e *env.Env) []Site {
	var sites []Site
	if e.PHPMyAdminRuns() {
		sites = append(sites, Site{"phpmyadmin", PHPMyAdminDomain, e.PHPMyAdminPort()})
	}
	if e.PGAdminRuns() {
		sites = append(sites, Site{"pgadmin", PGAdminDomain, e.PGAdminPort()})
	}
	return sites
}

// Domains returns the names of the admin UIs that run.
func Domains(e *env.Env) []string {
	var domains []string
	for _, s := range Sites(e) {
		domains = append(domains, s.Domain)
	}
	return domains
}

// DomainOf returns the name of the optional service name (phpmyadmin,
// pgadmin), "" for the other services.
func DomainOf(name string) string {
	return map[string]string{"phpmyadmin": PHPMyAdminDomain, "pgadmin": PGAdminDomain}[name]
}
