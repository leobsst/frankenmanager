package daemon

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
	"time"
)

// localCloseDelay is how long the access of this machine stays open once the
// dashboard is turned off: the page that asked for it gets its answer.
var localCloseDelay = time.Second

// localAccess is the HTTP and HTTPS servers of this machine (127.0.0.1), the
// dashboard and its API, while they run: not with DASHBOARD_ENABLED=false.
type localAccess struct {
	mu      sync.Mutex
	servers []*http.Server
	// end cancels the context of their requests: the open streams end with
	// them, which Shutdown alone waits for
	end context.CancelFunc
	// fail ends Serve when one of them fails; nil until Serve set the
	// access up, which is not followed before
	fail func(error)
}

// serve starts the servers of the listeners given (nil: none).
func (l *localAccess) serve(ctx context.Context, handlers map[net.Listener]http.Handler) {
	l.mu.Lock()
	defer l.mu.Unlock()
	reqCtx, end := context.WithCancel(ctx)
	l.end = end
	fail := l.fail
	for ln, h := range handlers {
		srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second,
			BaseContext: func(net.Listener) context.Context { return reqCtx }}
		l.servers = append(l.servers, srv)
		go func() {
			if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
				fail(err)
			}
		}()
	}
}

// stop closes the access, after the requests in progress.
func (l *localAccess) stop() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.servers) == 0 {
		return
	}
	l.end()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, srv := range l.servers {
		if err := srv.Shutdown(ctx); err != nil {
			_ = srv.Close()
		}
	}
	l.servers, l.end = nil, nil
}

// state reports whether Serve set the access up, and whether it is open.
func (l *localAccess) state() (ready, open bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.fail != nil, len(l.servers) > 0
}

// serveLocal serves the API and the dashboard on the listeners of this
// machine, nil ones left out: local in HTTP (token and headers checked, see
// guard), dashboard in HTTPS (see dashboardGuard).
func (s *Server) serveLocal(ctx context.Context, local, dashboard net.Listener) {
	api := s.routes()
	handlers := map[net.Listener]http.Handler{}
	if local != nil {
		handlers[local] = s.guard(api)
	}
	if dashboard != nil {
		handlers[dashboard] = s.dashboardGuard(api)
	}
	if len(handlers) > 0 {
		s.local.serve(ctx, handlers)
	}
}

// applyLocal opens or closes the access of this machine, as cfg says.
func (s *Server) applyLocal(ctx context.Context, cfg AccessConfig) {
	ready, open := s.local.state()
	switch {
	case !ready || open != cfg.Disabled:
		// Not served yet, or already as it must be
	case cfg.Disabled:
		s.logf("dashboard turned off: no access on 127.0.0.1")
		time.AfterFunc(localCloseDelay, func() {
			if s.access().Disabled { // not turned back on meanwhile
				s.local.stop()
			}
		})
	case s.OpenLocal != nil:
		local, dashboard, err := s.OpenLocal()
		if err != nil {
			s.logf("dashboard is off: %v", err)
			return
		}
		s.serveLocal(ctx, local, dashboard)
	}
}
