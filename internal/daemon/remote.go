package daemon

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/leobsst/frankenmanager/internal/core/access"
)

// remoteListener is the HTTPS server of the remote access, while it runs.
type remoteListener struct {
	mu  sync.Mutex
	srv *http.Server
	// end cancels the context of its requests: the open streams end with
	// the remote access, which Shutdown alone waits for
	end  context.CancelFunc
	addr string // what it listens on, to restart it on a change
	cert string // the certificate files it serves and their last change, idem
}

func (l *remoteListener) stop() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.srv != nil {
		l.end()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := l.srv.Shutdown(ctx); err != nil {
			_ = l.srv.Close()
		}
		l.srv, l.end, l.addr, l.cert = nil, nil, "", ""
	}
}

// running reports the address of the remote access, "" when off.
func (l *remoteListener) running() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.addr
}

func (s *Server) logf(format string, args ...any) {
	if s.Logf != nil {
		s.Logf(format, args...)
	}
}

// ReloadAccess reads the access settings again and opens or closes the
// access of this machine, and starts, stops or restarts the remote access to
// match them: on at start, then after a change of a DASHBOARD_* setting. The remote access needs a password: it
// stays off without one.
func (s *Server) ReloadAccess() {
	ctx := s.serveContext()
	if s.LoadAccess == nil {
		return
	}
	cfg, err := s.LoadAccess()
	if err != nil {
		s.logf("dashboard access: %v", err)
		return
	}
	s.accessCfg.Store(&cfg)
	s.applyLocal(ctx, cfg)
	if cfg.Disabled || !access.Remote(cfg.Mode) {
		s.remote.stop()
		return
	}
	if !cfg.PasswordSet() {
		s.remote.stop()
		s.logf("remote access (%s) is off: set DASHBOARD_PASSWORD first", cfg.Mode)
		return
	}
	certFile, keyFile, err := s.RemoteCert(cfg)
	if err != nil {
		s.remote.stop()
		s.logf("remote access is off: %v", err)
		return
	}
	addr := net.JoinHostPort("", strconv.Itoa(cfg.RemotePort))
	// The files and their last change: a certificate generated again in
	// place (a new address of this machine) is served at once
	certID := certFile + "\n" + keyFile + "\n" + modTime(certFile) + "\n" + modTime(keyFile)
	s.remote.mu.Lock()
	same := s.remote.srv != nil && s.remote.addr == addr && s.remote.cert == certID
	s.remote.mu.Unlock()
	if same {
		// The mode, password and addresses are read on each request
		return
	}
	s.remote.stop()
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		s.logf("remote access is off: %v", err)
		return
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		s.logf("remote access is off: %v", err)
		return
	}
	reqCtx, end := context.WithCancel(ctx)
	srv := &http.Server{
		Handler:           s.remoteGuard(s.routes()),
		ReadHeaderTimeout: 10 * time.Second,
		TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}},
		BaseContext:       func(net.Listener) context.Context { return reqCtx },
	}
	s.remote.mu.Lock()
	s.remote.srv, s.remote.end, s.remote.addr, s.remote.cert = srv, end, addr, certID
	s.remote.mu.Unlock()
	s.logf("remote access (%s) listening on https://%s", cfg.Mode, ln.Addr())
	go func() {
		if err := srv.ServeTLS(ln, "", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.logf("remote access stopped: %v", err)
		}
	}()
}

// modTime is the last change of file, "" when it cannot be read.
func modTime(file string) string {
	info, err := os.Stat(file)
	if err != nil {
		return ""
	}
	return info.ModTime().UTC().Format(time.RFC3339Nano)
}
