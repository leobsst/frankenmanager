package domains

import (
	"context"
	"net"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/leobsst/frankenmanager/internal/core/caddyfile"
	"github.com/leobsst/frankenmanager/internal/core/dns"
	"github.com/leobsst/frankenmanager/internal/core/events"
	"github.com/leobsst/frankenmanager/internal/core/node"
	"github.com/leobsst/frankenmanager/internal/core/stack"
	"github.com/leobsst/frankenmanager/internal/core/store"
	"github.com/leobsst/frankenmanager/internal/core/validate"
	"github.com/leobsst/frankenmanager/internal/i18n"
)

// maxNodeCommandLen bounds the command of a Node.js app.
const maxNodeCommandLen = 1000

// NodeInput is how a Node.js app runs. An empty field is left to the
// project when the app is added, and unchanged when it is edited.
type NodeInput struct {
	// Directory is the project, relative to the projects root. Default:
	// <domain without TLD>
	Directory string `json:"directory"`
	// Version is the major version of Node.js. Default: the one the project
	// asks, otherwise DEFAULT_NODE_VERSION
	Version string `json:"version"`
	// Command starts the app. Default: its dev or start script
	Command string `json:"command"`
	// Port is where it listens on 127.0.0.1. Default: a free one
	Port int `json:"port"`
}

// NodeResult is what an operation on a Node.js app did.
type NodeResult struct {
	// App is nil when nothing was done
	App *store.NodeApp `json:"app"`
}

// AddNode adds a domain served by a Node.js project, which runs in a
// container of its own: certificate, hosts entry and route as for a proxy
// host, to the port the app listens on.
func (s *Service) AddNode(ctx context.Context, domain string, in NodeInput, forceSSL bool) (NodeResult, error) {
	added, err := s.newHosts([]string{domain})
	if err != nil {
		return NodeResult{}, err
	}
	if len(added) == 0 {
		s.Log.Info(i18n.T("No new domains to add."))
		return NodeResult{}, nil
	}
	if in.Directory == "" {
		in.Directory = caddyfile.SimpleDomain(domain)
	}
	app, customPath, err := s.nodeApp(store.NodeApp{Domain: domain}, in)
	if err != nil {
		return NodeResult{}, err
	}
	certs, err := s.Certs()
	if err != nil {
		return NodeResult{}, err
	}

	c := &cleanup{s: s}
	err = func() error {
		s.Log.Info(i18n.Tf("Adding %s with Node.js %s: %s", domain, app.Version, app.Command))
		s.Log.Step(i18n.T("Generating SSL certificates..."))
		if err := certs.GenerateAll(ctx, added, forceSSL, s.Env.IsProduction()); err != nil {
			return err
		}
		s.Log.Step(i18n.T("Adding hosts entries..."))
		if err := c.add(ctx, domain); err != nil {
			return err
		}
		if err := s.runNode(ctx, app, customPath); err != nil {
			return err
		}
		if err := dns.Sync(s.Dir, s.Env, s.Store); err != nil {
			return err
		}
		s.restartProxy(ctx)
		return nil
	}()
	if err != nil {
		return NodeResult{}, c.fail(ctx, err, i18n.T("The Node.js app was not added."), func() {
			_ = s.Store.RemoveProxies(added)
			s.Docker.RemoveContainer(ctx, node.ContainerName(domain))
			_ = s.generateCompose()
			_ = s.writeMain()
		})
	}
	return NodeResult{App: &app}, nil
}

// UpdateNode changes how a Node.js app runs, then restarts it. A failure
// puts it back as it was.
func (s *Service) UpdateNode(ctx context.Context, domain string, in NodeInput) (NodeResult, error) {
	current, ok, err := s.Store.NodeApp(domain)
	if err != nil {
		return NodeResult{}, err
	}
	if !ok {
		return NodeResult{}, i18n.Errorf("'%s' is not a Node.js app.", domain)
	}
	app, customPath, err := s.nodeApp(current, in)
	if err != nil {
		return NodeResult{}, err
	}
	if app == current {
		return NodeResult{App: &app}, nil
	}
	if err := s.runNode(ctx, app, customPath); err != nil {
		s.Log.Error(i18n.Tf("An error occurred: %v", err))
		if err := s.runNode(ctx, current, customPath); err == nil {
			s.Log.Error(i18n.T("The app runs as before the change."))
		}
		return NodeResult{}, &events.ReportedError{Err: err}
	}
	if app.Port != current.Port {
		s.restartProxy(ctx)
	}
	return NodeResult{App: &app}, nil
}

// runNode records an app and its route, then brings its container up to date.
func (s *Service) runNode(ctx context.Context, app store.NodeApp, customPath string) error {
	if err := s.Store.SaveNodeApp(app, net.JoinHostPort("127.0.0.1", strconv.Itoa(app.Port))); err != nil {
		return err
	}
	if err := s.writeMain(); err != nil {
		return err
	}
	active, err := s.Store.ActivePHPVersions()
	if err != nil {
		return err
	}
	s.Log.Step(i18n.Tf("Starting %s...", node.ContainerName(app.Domain)))
	return stack.ComposeUp(ctx, s.Docker, s.Env, s.Store, active, customPath)
}

// generateCompose rewrites the compose file from the store.
func (s *Service) generateCompose() error {
	active, err := s.Store.ActivePHPVersions()
	if err != nil {
		return err
	}
	return stack.GenerateCompose(s.Dir, s.Env, s.Store, active)
}

// nodeApp returns app changed by in, its missing fields read from the
// project, and the projects root.
func (s *Service) nodeApp(app store.NodeApp, in NodeInput) (store.NodeApp, string, error) {
	customPath, err := s.projectPath()
	if err != nil {
		return app, "", err
	}
	if in.Directory != "" {
		if err := validate.Root(in.Directory); err != nil {
			return app, "", err
		}
		app.Directory = CleanRoot(in.Directory)
	}
	dir := filepath.Join(customPath, filepath.FromSlash(app.Directory))
	if app.Directory == "." || !isDir(dir) {
		return app, "", &validate.Error{Msg: i18n.Tf("Project directory does not exist: %s", dir)}
	}

	if in.Version != "" {
		app.Version = in.Version
	}
	if app.Version == "" {
		app.Version = node.ResolveDefault(s.Env.Get("DEFAULT_NODE_VERSION"))
		if r, ok := node.Find(dir, filepath.Clean(customPath)); ok {
			if v, ok := r.Version(app.Version); ok {
				app.Version = v
			} else {
				s.Log.Warning(i18n.Tf("No supported Node.js version (%s) satisfies %s: using Node.js %s.",
					strings.Join(node.Supported, ", "), r.File, app.Version))
			}
		}
	}
	if err := node.Validate(app.Version); err != nil {
		return app, "", err
	}

	if command := strings.TrimSpace(in.Command); command != "" {
		app.Command = command
	}
	if app.Command == "" {
		if app.Command, err = node.DefaultCommand(customPath, app.Directory, s.Env.IsProduction()); err != nil {
			return app, "", err
		}
	}
	switch {
	case strings.ContainsFunc(app.Command, func(r rune) bool { return r < ' ' || r == 0x7f }):
		return app, "", &validate.Error{Msg: i18n.T("The command of an app is a single line.")}
	case len(app.Command) > maxNodeCommandLen:
		return app, "", &validate.Error{Msg: i18n.Tf("The command of an app is %d characters at most.", maxNodeCommandLen)}
	}
	if in.Port != 0 || app.Port == 0 {
		app.Port, err = s.nodePort(app.Domain, in.Port)
	}
	return app, customPath, err
}

// nodePort returns the port of the app of a domain: wanted, checked, or the
// first free one when it is 0.
func (s *Service) nodePort(domain string, wanted int) (int, error) {
	proxies, err := s.Store.Proxies()
	if err != nil {
		return 0, err
	}
	// The ports of the other apps, and those of this machine the proxy hosts
	// forward to
	taken := map[int]string{}
	for _, p := range proxies {
		target := p.Target[strings.LastIndex(p.Target, "/")+1:]
		if host, port, err := net.SplitHostPort(target); err == nil && (host == "127.0.0.1" || host == "localhost") && p.Domain != domain {
			n, _ := strconv.Atoi(port)
			taken[n] = p.Domain
		}
	}
	if wanted != 0 {
		if wanted < 1024 || wanted > 65535 {
			return 0, &validate.Error{Msg: i18n.Tf("Invalid port: %d (1024 to 65535)", wanted)}
		}
		if other, ok := taken[wanted]; ok {
			return 0, &validate.Error{Msg: i18n.Tf("Port %d is the one of '%s'.", wanted, other)}
		}
		return wanted, nil
	}
	for port := node.FirstPort; port <= node.LastPort; port++ {
		if _, ok := taken[port]; !ok && portFree(port) {
			return port, nil
		}
	}
	return 0, i18n.Errorf("No free port between %d and %d.", node.FirstPort, node.LastPort)
}

// portFree reports whether nothing listens on a port of 127.0.0.1.
func portFree(port int) bool {
	l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return false
	}
	return l.Close() == nil
}
