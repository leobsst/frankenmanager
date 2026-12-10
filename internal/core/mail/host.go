package mail

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"github.com/leobsst/frankenmanager/internal/i18n"
)

// Host runs the SMTP server, and the IMAP server when it is on, in this
// process (the daemon), and serves again
// after a failure (port taken...), waiting longer each time.
type Host struct {
	Log io.Writer // the error output
	// Saved is called for each message kept (the daemon tells the
	// dashboards), may be nil
	Saved func(Summary)
	// Changed is called when an IMAP client marks messages read or unread,
	// or deletes them (the daemon tells the dashboards), may be nil
	Changed func()

	mu      sync.Mutex
	cancel  context.CancelFunc
	done    chan struct{}
	lastErr string
}

// Retry delays after a failure, the last one repeated.
var retryDelays = []time.Duration{5 * time.Second, 15 * time.Second, 30 * time.Second, time.Minute}

// Apply serves when the mail server is on, stops it otherwise, and reports
// whether it runs. A running server is restarted, to read the settings
// again.
func (h *Host) Apply(s Settings) bool {
	h.Stop()
	if !s.Enabled {
		return false
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	h.mu.Lock()
	h.cancel, h.done, h.lastErr = cancel, done, ""
	h.mu.Unlock()
	go h.loop(ctx, done, s)
	return true
}

func (h *Host) loop(ctx context.Context, done chan struct{}, s Settings) {
	defer close(done)
	j := NewJournal(s.Dir)
	for attempt := 0; ; attempt++ {
		err := h.serve(ctx, s, j)
		if ctx.Err() != nil {
			j.Printf("stopped")
			return
		}
		if err == nil {
			err = i18n.NewError("stopped")
		}
		h.setErr(err.Error())
		delay := retryDelays[min(attempt, len(retryDelays)-1)]
		j.Printf("error: server stopped (%v), retrying in %s", err, delay)
		if h.Log != nil {
			_, _ = fmt.Fprintf(h.Log, "%s %s\n", time.Now().Format("2006-01-02T15:04:05"),
				i18n.Tf("Mail server stopped (%v): retrying in %s", err, delay))
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}

func (h *Host) serve(ctx context.Context, s Settings, j *Journal) error {
	st, err := Open(s.Dir)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()
	ln, err := net.Listen("tcp", s.Addr)
	if err != nil {
		return err
	}
	if s.IMAPAddr == "" {
		h.setErr("")
		j.Printf("smtp: listening on %s", s.Addr)
		return serveListener(ctx, ln, st, s, h.Saved, h.Log, j)
	}
	imapLn, err := net.Listen("tcp", s.IMAPAddr)
	if err != nil {
		_ = ln.Close()
		return fmt.Errorf("IMAP: %w", err)
	}
	h.setErr("")
	j.Printf("smtp: listening on %s, imap on %s", s.Addr, s.IMAPAddr)
	// Both serve the same messages: when one stops, the other stops too and
	// the loop serves both again
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	errs := make(chan error, 2)
	go func() { errs <- serveListener(ctx, ln, st, s, h.Saved, h.Log, j) }()
	go func() { errs <- serveIMAP(ctx, imapLn, st, s, h.Changed, h.Log, j) }()
	err = <-errs
	cancel()
	return errors.Join(err, <-errs)
}

func (h *Host) setErr(msg string) {
	h.mu.Lock()
	h.lastErr = msg
	h.mu.Unlock()
}

// Stop stops the server until the next Apply.
func (h *Host) Stop() {
	h.mu.Lock()
	cancel, done := h.cancel, h.done
	h.cancel, h.done, h.lastErr = nil, nil, ""
	h.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

// Running reports whether the server runs (or waits to serve again).
func (h *Host) Running() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.cancel != nil
}

// Err is why the server does not serve while it waits to serve again, ""
// when it serves.
func (h *Host) Err() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.lastErr
}
