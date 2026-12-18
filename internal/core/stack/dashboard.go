package stack

import (
	"context"

	"github.com/leobsst/frankenmanager/internal/core/dashboard"
)

// ApplyDashboard brings the names of the dashboard (frankenmanager.test) in
// line with DASHBOARD_ENABLED when the server runs: their certificates, hosts
// entries and reverse proxy routes. Stopped, they come back on the next start.
// A name taken by a registered host is left to it.
func (s *Service) ApplyDashboard(ctx context.Context) error {
	e, st := s.Env, s.Store
	running, err := IsRunning(ctx, s.Docker, st)
	on := dashboard.Enabled(e)
	if err != nil || (on && !running) {
		return err
	}
	names, err := dashboard.Free(st, dashboard.Names(e))
	if err != nil {
		return err
	}
	if on {
		certs, err := s.Certs(e.CertsDir(s.Dir))
		if err != nil {
			return err
		}
		if err := certs.GenerateAll(ctx, names, false, e.IsProduction()); err != nil {
			return err
		}
	}
	for _, name := range names {
		if on {
			_, err = s.Hosts.AddEntry(ctx, "127.0.0.1", name)
		} else {
			_, err = s.Hosts.RemoveEntry(ctx, "127.0.0.1", name)
		}
		if err != nil {
			return err
		}
	}
	if !running {
		return nil
	}
	if err := WriteMain(e.ResolveDir("CADDY_DIR", "./caddy", s.Dir), e, st); err != nil {
		return err
	}
	RestartProxy(ctx, s.Docker, s.Log)
	return nil
}
