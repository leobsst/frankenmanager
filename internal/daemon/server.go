// Package daemon is the core of FrankenManager as a long-running process:
// one HTTP/JSON API, served on a Unix socket for the CLI and on 127.0.0.1
// for the dashboard. Every action that changes the shared state runs as an
// operation of a single queue; the clients follow them on an event stream
// (SSE).
package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/leobsst/frankenmanager/internal/core/access"
	"github.com/leobsst/frankenmanager/internal/core/desktop"
	"github.com/leobsst/frankenmanager/internal/core/store"
	"github.com/leobsst/frankenmanager/internal/core/updater"
	"github.com/leobsst/frankenmanager/internal/i18n"
)

// Server is the API of the daemon.
type Server struct {
	Backend Backend
	// Token is required on the HTTP access, not on the socket
	Token string
	// Port is the port of the HTTP access, checked in the Host and Origin
	// headers
	Port    int
	Version string
	Queue   *Queue
	Bus     *Bus

	// OpenStore opens the database of the sessions; LoadAccess reads the
	// access settings; RemoteCert returns the certificate of the remote
	// access (generated when the settings name none). Nil without remote
	// access (tests, the in-process server of the CLI).
	OpenStore  func() (*store.Store, error)
	LoadAccess func() (AccessConfig, error)
	RemoteCert func(cfg AccessConfig) (certFile, keyFile string, err error)
	// OpenLocal opens the listeners of this machine again (see Serve), once
	// the dashboard is turned back on; nil: they stay as Serve got them
	OpenLocal func() (local, dashboard net.Listener, err error)
	// ReloadLanguage selects the language of the messages again: on start,
	// then regularly and when CLI_LANGUAGE changes. Nil: it stays the same.
	ReloadLanguage func()
	// LANIP returns the address of the host on the local network
	LANIP func() string
	// InterfaceIPs returns the addresses of the host on each of its network
	// interfaces that another device could reach; nil: LANIP alone
	InterfaceIPs func() []string
	// RootCAPath returns the PEM file of the mkcert root CA, whose
	// fingerprint the pairing QR code carries; nil when unknown
	RootCAPath func(ctx context.Context) (string, error)
	// Ask shows a yes/no question in the desktop session of this machine,
	// and CanAsk tells whether it can (desktop.Ask, desktop.Available):
	// the dashboard of this machine signs in once its user allows it there
	// (approval.go). Nil: no such sign-in.
	Ask    func(ctx context.Context, q desktop.Question) (bool, error)
	CanAsk func() bool
	// UI holds the pages of the dashboard (web/embedded/dist), nil when the
	// build has none; HTTPSPort is the port of the HTTPS listener on
	// 127.0.0.1 that serves them with the API (see dashboardGuard)
	UI        fs.FS
	HTTPSPort int
	// Logf reports what the remote access does (the daemon log)
	Logf func(format string, args ...any)
	// MailError tells why the mail server of the daemon does not serve, ""
	// when it serves; nil outside the daemon
	MailError func() string
	// Updater looks up the releases on GitHub (GET /api/v1/update), nil
	// when the daemon does not check for updates
	Updater *updater.Updater
	// InstallUpdate installs an update as root, the administrator password
	// asked on this machine (POST /api/v1/update), and CanInstallUpdate
	// tells whether it can be. It ends with the daemon when it succeeds, the
	// update replacing it. Nil: only in a terminal.
	InstallUpdate    func(version string) error
	CanInstallUpdate func() bool

	mu   sync.Mutex
	stop context.CancelFunc // ends Serve, set while it runs

	serveCtx  context.Context // the context of Serve, while it runs
	accessCfg atomic.Pointer[AccessConfig]
	limiter   limiter
	pairings  pairingCodes
	launches  pairingCodes // the launch codes of the dashboard (launch.go)
	approvals approvals    // the sign-in requests waiting for an answer (approval.go)
	streams   streamSet
	local     localAccess
	remote    remoteListener
	updates   updateCache
	install   updateInstall
	push      pushState
}

// accessRefresh is how often the access settings are read again.
var accessRefresh = 30 * time.Second

// serveContext is the context of Serve, Background before it runs.
func (s *Server) serveContext() context.Context {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.serveCtx != nil {
		return s.serveCtx
	}
	return context.Background()
}

// access returns the access settings in force.
func (s *Server) access() AccessConfig {
	if c := s.accessCfg.Load(); c != nil {
		return *c
	}
	return AccessConfig{Mode: access.Local}
}

// New returns a server with its queue and bus.
func New(backend Backend, token string, port int, version string) *Server {
	bus := NewBus()
	return &Server{Backend: backend, Token: token, Port: port, Version: version, Queue: NewQueue(bus), Bus: bus}
}

// Handler is the API without the guard of the HTTP access: what the socket
// serves.
func (s *Server) Handler() http.Handler { return s.routes() }

// Serve runs the queue and serves the API on the socket listener (CLI, no
// token), the HTTP one (127.0.0.1:DASHBOARD_PORT, token and headers
// checked) and the HTTPS one of the dashboard (127.0.0.1:DASHBOARD_HTTPS_PORT,
// see dashboardGuard) until ctx is done. Any listener may be nil: the last two
// are while the dashboard is turned off.
func (s *Server) Serve(ctx context.Context, socket, local, dashboard net.Listener) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s.mu.Lock()
	s.stop = cancel
	s.mu.Unlock()
	go s.Queue.Run(ctx)
	if s.Backend != nil {
		go s.watchContainers(ctx)
	}
	if s.pushAvailable() {
		go s.watchReleases(ctx)
	}
	s.mu.Lock()
	s.serveCtx = ctx
	s.mu.Unlock()
	s.reloadLanguage()
	s.ReloadAccess()
	defer s.remote.stop()
	// A change made without the daemon (a command run in its own process)
	// is picked up too
	go func() {
		tick := time.NewTicker(accessRefresh)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				s.reloadLanguage()
				s.ReloadAccess()
			}
		}
	}()

	var servers []*http.Server
	errs := make(chan error, 1)
	fail := func(err error) {
		select {
		case errs <- err:
		default: // already ending
		}
	}
	if socket != nil {
		srv := &http.Server{Handler: s.routes(), ReadHeaderTimeout: 10 * time.Second,
			BaseContext: func(net.Listener) context.Context { return ctx }}
		servers = append(servers, srv)
		go func() { fail(srv.Serve(socket)) }()
	}
	s.local.mu.Lock()
	s.local.fail = fail
	s.local.mu.Unlock()
	s.serveLocal(ctx, local, dashboard)
	defer s.local.stop()

	select {
	case <-ctx.Done():
	case err := <-errs:
		if !errors.Is(err, http.ErrServerClosed) {
			cancel()
			s.shutdown(servers)
			return err
		}
	}
	s.shutdown(servers)
	return nil
}

func (s *Server) reloadLanguage() {
	if s.ReloadLanguage != nil {
		s.ReloadLanguage()
	}
}

// Stop ends Serve, after the requests in progress.
func (s *Server) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stop != nil {
		s.stop()
	}
}

func (s *Server) shutdown(servers []*http.Server) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, srv := range servers {
		_ = srv.Shutdown(ctx)
	}
}

// --- Responses ---------------------------------------------------------------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// apiError is the body of an error response.
type apiError struct {
	Error string `json:"error"`
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, apiError{Error: msg})
}

// readJSON decodes the body of r into v, answering 400 when it cannot.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, i18n.Tf("Invalid request body: %v", err))
		return false
	}
	return true
}

// --- Event stream ------------------------------------------------------------

// heartbeat keeps the event stream open through proxies and lets the
// clients notice a lost daemon.
const heartbeat = 25 * time.Second

// streamSet holds the open streams (events, logs) signed in by a session,
// by session ID, to end them when the session ends.
type streamSet struct {
	mu   sync.Mutex
	next uint64
	open map[string]map[uint64]context.CancelFunc
}

// add records the cancel function of a stream of session; remove forgets it.
func (st *streamSet) add(session string, cancel context.CancelFunc) (remove func()) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.open == nil {
		st.open = map[string]map[uint64]context.CancelFunc{}
	}
	if st.open[session] == nil {
		st.open[session] = map[uint64]context.CancelFunc{}
	}
	st.next++
	id := st.next
	st.open[session][id] = cancel
	return func() {
		st.mu.Lock()
		defer st.mu.Unlock()
		delete(st.open[session], id)
		if len(st.open[session]) == 0 {
			delete(st.open, session)
		}
	}
}

// end ends the streams of session: revoked, or signed out.
func (st *streamSet) end(session string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	for _, cancel := range st.open[session] {
		cancel()
	}
	delete(st.open, session)
}

// endAll ends the streams of every session: a new password signs every
// device out.
func (st *streamSet) endAll() {
	st.mu.Lock()
	defer st.mu.Unlock()
	for _, streams := range st.open {
		for _, cancel := range streams {
			cancel()
		}
	}
	st.open = nil
}

// stream returns the context of a stream opened by r, done when the client
// leaves and, for a client signed in with a session, when that session is
// revoked, signed out or removed by a new password. alive checks the
// session again (on each heartbeat: it may have expired, or been removed
// by another process); done releases the stream. The clients without
// session (the socket, the daemon token) keep their stream.
func (s *Server) stream(r *http.Request) (ctx context.Context, alive func() bool, done func()) {
	ctx, cancel := context.WithCancel(r.Context())
	rq := requesterOf(r)
	if rq.session == nil {
		return ctx, func() bool { return true }, cancel
	}
	remove := s.streams.add(rq.session.ID, cancel)
	alive = func() bool { return s.sessionValid(rq.token) }
	// Revoked between the guard and add: end already
	if !alive() {
		cancel()
	}
	return ctx, alive, func() { remove(); cancel() }
}

// events streams the bus to the client as Server-Sent Events until it
// leaves, or its session ends.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, i18n.T("Streaming is not supported."))
		return
	}
	ctx, alive, done := s.stream(r)
	defer done()
	ch, cancel := s.Bus.Subscribe()
	defer cancel()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()

	tick := time.NewTicker(heartbeat)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if !alive() {
				return
			}
			fmt.Fprint(w, ": ping\n\n")
		case m, ok := <-ch:
			// A message and the end may be ready together: nothing after
			// the end
			if !ok || ctx.Err() != nil {
				return
			}
			data, err := json.Marshal(m.Data)
			if err != nil {
				continue
			}
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", m.Type, data)
		}
		flusher.Flush()
	}
}
