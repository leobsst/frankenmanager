package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/leobsst/frankenmanager/internal/core/domains"
	"github.com/leobsst/frankenmanager/internal/core/env"
	"github.com/leobsst/frankenmanager/internal/core/events"
	"github.com/leobsst/frankenmanager/internal/core/safefile"
	"github.com/leobsst/frankenmanager/internal/core/settings"
	"github.com/leobsst/frankenmanager/internal/core/ssl"
	"github.com/leobsst/frankenmanager/internal/core/stack"
	"github.com/leobsst/frankenmanager/internal/i18n"
)

// --- Containers --------------------------------------------------------------

func (s *Server) containers(w http.ResponseWriter, r *http.Request) {
	s.read(w, func(ws *Workspace) (any, error) { return ws.Stack.Containers(r.Context()) })
}

// containerAction starts, stops or restarts one container of the stack.
func (s *Server) containerAction(w http.ResponseWriter, r *http.Request) {
	name, action := r.PathValue("name"), r.PathValue("action")
	if !slices.Contains(stack.ContainerActions, action) {
		writeError(w, http.StatusNotFound, i18n.Tf("Unknown action '%s'. Use %s.", action, strings.Join(stack.ContainerActions, ", ")))
		return
	}
	s.submit(w, r, "containers."+action, func(ctx context.Context, ws *Workspace) (any, error) {
		return nil, ws.Stack.ContainerAction(ctx, name, action)
	})
}

func (s *Server) stats(w http.ResponseWriter, r *http.Request) {
	s.read(w, func(ws *Workspace) (any, error) { return ws.Stack.Stats(r.Context()) })
}

// renewCertificate generates the certificate of a host again.
func (s *Server) renewCertificate(w http.ResponseWriter, r *http.Request) {
	host := r.PathValue("name")
	s.submit(w, r, "hosts.certificate", func(ctx context.Context, ws *Workspace) (any, error) {
		svc, err := running(ctx, ws, errNotRunning)
		if err != nil {
			return nil, err
		}
		return nil, svc.RenewCertificate(ctx, host)
	})
}

// certificates lists the hosts served with a certificate of one's own.
func (s *Server) certificates(w http.ResponseWriter, _ *http.Request) {
	s.read(w, func(ws *Workspace) (any, error) { return ws.Domains().Certificates() })
}

// certificateRequest is a certificate of one's own: its content in PEM
// (an upload), or the files of this machine holding it.
type certificateRequest struct {
	Cert     string `json:"cert"`
	Key      string `json:"key"`
	CertPath string `json:"cert_path"`
	KeyPath  string `json:"key_path"`
}

// setCertificate serves a host with a certificate of one's own. The stack
// need not run: in production its certificates come before its first start.
func (s *Server) setCertificate(w http.ResponseWriter, r *http.Request) {
	host := r.PathValue("name")
	var req certificateRequest
	if !readJSON(w, r, &req) {
		return
	}
	src := domains.CertificateSource{Cert: req.Cert, Key: req.Key, CertPath: req.CertPath, KeyPath: req.KeyPath}
	if _, err := src.ByPath(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.submit(w, r, "hosts.certificate.set", func(ctx context.Context, ws *Workspace) (any, error) {
		up, err := ws.Running(ctx)
		if err != nil {
			return nil, err
		}
		return ws.Domains().SetCertificate(ctx, host, src, up)
	})
}

// resetCertificate gives a host its mkcert certificate back.
func (s *Server) resetCertificate(w http.ResponseWriter, r *http.Request) {
	host := r.PathValue("name")
	s.submit(w, r, "hosts.certificate.reset", func(ctx context.Context, ws *Workspace) (any, error) {
		up, err := ws.Running(ctx)
		if err != nil {
			return nil, err
		}
		return nil, ws.Domains().ResetCertificate(ctx, host, up)
	})
}

// accessTLSDir holds the uploaded certificate of the remote access, in the
// data directory: no container mounts it.
var accessTLSDir = filepath.Join("daemon-tls", "provided")

// setAccessCertificate makes an uploaded certificate the one of the remote
// access: stored in the data directory, readable by the user only, then
// named by DASHBOARD_TLS_CERT and DASHBOARD_TLS_KEY like a certificate
// given by its path. The remote access serves it at once.
func (s *Server) setAccessCertificate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Cert string `json:"cert"`
		Key  string `json:"key"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	info, err := ssl.Check([]byte(req.Cert), []byte(req.Key), "", time.Now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.submit(w, r, "access.certificate", func(_ context.Context, ws *Workspace) (any, error) {
		dir := filepath.Join(ws.Dir, accessTLSDir)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
		files := []struct{ key, name, content string }{
			{env.DashboardTLSKeyKey, "key.pem", req.Key},
			{env.DashboardTLSCertKey, "cert.pem", req.Cert},
		}
		for _, f := range files {
			path := filepath.Join(dir, f.name)
			if err := safefile.WriteFile(path, []byte(f.content), 0o600); err != nil {
				return nil, err
			}
			d, err := settings.Check(f.key, &path)
			if err != nil {
				return nil, err
			}
			if _, err := settings.Set(ws.Env, d, &path); err != nil {
				return nil, err
			}
		}
		ws.Stack.Log.Success(i18n.Tf("Certificate of the remote access installed: issued by %s, valid until %s.",
			info.Issuer, info.Expires.Format(time.DateOnly)))
		s.ReloadAccess()
		return info, nil
	})
}

// --- Logs --------------------------------------------------------------------

// LogLine is a line of the logs of a container.
type LogLine struct {
	Container string    `json:"container"`
	Time      time.Time `json:"time"`
	Line      string    `json:"line"`
}

// defaultTail is how many past lines of each container the log stream
// starts with.
const defaultTail = 100

// logs streams the logs of the stack (?container=<name>, repeated, for some
// of its containers), from the last ?tail= lines of each, as Server-Sent
// Events, until the client leaves.
func (s *Server) logs(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, i18n.T("Streaming is not supported."))
		return
	}
	tail := defaultTail
	if v := r.URL.Query().Get("tail"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, i18n.Tf("Invalid value '%s' for %s.", v, "tail"))
			return
		}
		tail = n
	}
	ws, err := s.Backend(events.NewLog(nil))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer func() { _ = ws.Close() }()
	// The containers, then the logs read from files (see fileLogs)
	sources := r.URL.Query()["container"]
	var names, files []string
	for _, n := range sources {
		if isFileSource(n) {
			files = append(files, n)
		} else {
			names = append(names, n)
		}
	}
	if len(sources) == 0 {
		all, err := ws.Stack.Containers(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		for _, c := range all {
			names = append(names, c.Name)
		}
	}
	for _, n := range names {
		if err := ws.Stack.CheckContainer(n); err != nil {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
	}
	var fileLogList []fileLog
	if len(sources) == 0 || len(files) > 0 {
		fileLogList = fileLogs(ws, files)
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()

	// The followers end (done) before they are waited for
	var wg sync.WaitGroup
	defer wg.Wait()
	ctx, alive, done := s.stream(r)
	defer done()
	lines := make(chan LogLine, subscriberBuffer)
	for _, n := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			lw := &lineWriter{container: n, lines: lines, ctx: ctx}
			_ = ws.Stack.Docker.FollowLogs(ctx, n, tail, lw)
			lw.flush()
		}()
	}
	for _, l := range fileLogList {
		wg.Add(1)
		go func() {
			defer wg.Done()
			l.follow(ctx, tail, lines)
		}()
	}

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
		case l := <-lines:
			if ctx.Err() != nil {
				return
			}
			data, err := json.Marshal(l)
			if err != nil {
				continue
			}
			fmt.Fprintf(w, "event: log\ndata: %s\n\n", data)
		}
		flusher.Flush()
	}
}

// lineWriter splits the output of `docker logs --timestamps` into lines.
type lineWriter struct {
	container string
	lines     chan<- LogLine
	ctx       context.Context
	buf       bytes.Buffer
}

func (lw *lineWriter) Write(p []byte) (int, error) {
	lw.buf.Write(p)
	for {
		i := bytes.IndexByte(lw.buf.Bytes(), '\n')
		if i < 0 {
			return len(p), nil
		}
		line := string(lw.buf.Next(i + 1))
		lw.send(strings.TrimRight(line, "\r\n"))
	}
}

// flush sends a last line without line ending.
func (lw *lineWriter) flush() {
	if lw.buf.Len() > 0 {
		lw.send(lw.buf.String())
		lw.buf.Reset()
	}
}

// send parses the timestamp docker writes first, then sends the line.
func (lw *lineWriter) send(line string) {
	l := LogLine{Container: lw.container, Line: line}
	if ts, rest, ok := strings.Cut(line, " "); ok {
		if t, err := time.Parse(time.RFC3339Nano, ts); err == nil {
			l.Time, l.Line = t, rest
		}
	}
	select {
	case lw.lines <- l:
	case <-lw.ctx.Done():
	}
}
