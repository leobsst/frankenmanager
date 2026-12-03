// Package client talks to the daemon on its Unix socket: the CLI side of
// the API. Ensure starts the daemon when it does not answer, and replaces a
// daemon of another version.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/leobsst/frankenmanager/internal/daemon"
	"github.com/leobsst/frankenmanager/internal/i18n"
	"github.com/leobsst/frankenmanager/internal/platform"
)

// LogFile is the output of the daemon started by Ensure, in the data
// directory.
const LogFile = "daemon.log"

// Client calls the API of the daemon of a data directory.
type Client struct {
	socket string
	http   *http.Client
}

// New returns the client of the daemon of dir.
func New(dir string) *Client {
	socket := filepath.Join(dir, daemon.SocketFile)
	return &Client{socket: socket, http: &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socket)
		},
	}}}
}

// NewInProcess returns a client calling h directly, without socket: the
// API served by the calling process itself.
func NewInProcess(h http.Handler) *Client {
	return &Client{http: &http.Client{Transport: handlerTransport{h}}}
}

type handlerTransport struct{ h http.Handler }

func (t handlerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	t.h.ServeHTTP(rec, r)
	return rec.Result(), nil
}

// Error is an error answered by the daemon.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

// Do sends a request to path (e.g. "/api/v1/status") with body as JSON (nil:
// none) and decodes the answer into out (nil: ignored).
func (c *Client) Do(ctx context.Context, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(data)
	}
	// The host is ignored: the transport dials the socket
	req, err := http.NewRequestWithContext(ctx, method, "http://daemon"+path, reader)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	if res.StatusCode >= 300 {
		var apiErr struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(data, &apiErr) != nil || apiErr.Error == "" {
			apiErr.Error = res.Status
		}
		return &Error{Status: res.StatusCode, Message: apiErr.Error}
	}
	if out == nil || len(data) == 0 {
		return nil
	}
	return json.Unmarshal(data, out)
}

// Version returns the version of the running daemon, an error when it
// does not answer.
func (c *Client) Version(ctx context.Context) (string, error) {
	var h struct {
		Version string `json:"version"`
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return h.Version, c.Do(ctx, http.MethodGet, "/api/health", nil, &h)
}

// LaunchCode returns a one-time code that signs the dashboard of this
// machine in, valid once for a minute: the page reads it in the fragment
// of its URL (#launch=<code>). Only the socket and the daemon token get
// one.
func (c *Client) LaunchCode(ctx context.Context) (string, error) {
	var l daemon.Launch
	if err := c.Do(ctx, http.MethodPost, "/api/v1/auth/launch", nil, &l); err != nil {
		return "", err
	}
	return l.Code, nil
}

// Running reports whether the daemon answers.
func (c *Client) Running(ctx context.Context) bool {
	_, err := c.Version(ctx)
	return err == nil
}

// ErrNotRunning is raised when stopping a daemon that does not answer.
var ErrNotRunning = i18n.NewError("The daemon is not running.")

// Stop stops the daemon and waits until it no longer answers.
func (c *Client) Stop(ctx context.Context) error {
	if !c.Running(ctx) {
		return ErrNotRunning
	}
	if err := c.Do(ctx, http.MethodPost, "/api/daemon/stop", nil, nil); err != nil {
		return err
	}
	return c.waitFor(ctx, false, 10*time.Second, nil)
}

// waitFor waits until the daemon answers (up) or no longer does, failing
// after timeout or as soon as exited is closed.
func (c *Client) waitFor(ctx context.Context, up bool, timeout time.Duration, exited <-chan struct{}) error {
	deadline := time.Now().Add(timeout)
	for {
		if c.Running(ctx) == up {
			return nil
		}
		select {
		case <-exited:
			return errExited
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			return errTimeout
		}
	}
}

var (
	errExited  = errors.New("exited")
	errTimeout = errors.New("timeout")
)

// Starter starts the daemon of dir, detached from the caller, and returns
// a channel closed when it exits.
type Starter func(dir string) (exited <-chan struct{}, err error)

// StartDetached returns the Starter running `exe daemon run`, its output
// in daemon.log.
func StartDetached(exe string) Starter {
	return func(dir string) (<-chan struct{}, error) {
		// A file, not a pipe: the caller exits while the daemon writes
		log, err := os.Create(filepath.Join(dir, LogFile))
		if err != nil {
			return nil, err
		}
		// --no-update-check is a root option: before the subcommand
		cmd := exec.Command(exe, "--no-update-check", "daemon", "run")
		cmd.Stdout, cmd.Stderr = log, log
		platform.Detach(cmd)
		err = cmd.Start()
		_ = log.Close()
		if err != nil {
			return nil, err
		}
		exited := make(chan struct{})
		go func() {
			_ = cmd.Wait()
			close(exited)
		}()
		return exited, nil
	}
}

// Started tells what Ensure did.
type Started int

// What Ensure did.
const (
	AlreadyRunning Started = iota // the daemon of this version answered
	StartedNew                    // none answered: started
	Replaced                      // one of another version was stopped, then started
)

// Ensure returns the client of a daemon of version, starting one with start
// when none answers, or replacing one of another version: a CLI always
// talks to the daemon of its own release.
func Ensure(ctx context.Context, dir, version string, start Starter) (*Client, Started, error) {
	c := New(dir)
	what := StartedNew
	if v, err := c.Version(ctx); err == nil {
		if v == version {
			return c, AlreadyRunning, nil
		}
		if err := c.Do(ctx, http.MethodPost, "/api/daemon/stop", nil, nil); err != nil {
			return nil, 0, i18n.Errorf("Could not stop the daemon of version %s: %v", v, err)
		}
		// A service manager relaunches it at once, on the new binary
		switch err := c.waitVersion(ctx, version, 10*time.Second); {
		case err == nil:
			return c, Replaced, nil
		case !errors.Is(err, errDown):
			return nil, 0, i18n.Errorf("Could not stop the daemon of version %s: %v", v, err)
		}
		what = Replaced
	}
	exited, err := start(dir)
	if err != nil {
		return nil, 0, i18n.Errorf("The daemon failed to start: %v", err)
	}
	log := filepath.Join(dir, LogFile)
	switch err := c.waitFor(ctx, true, 15*time.Second, exited); {
	case errors.Is(err, errExited):
		return nil, 0, i18n.Errorf("The daemon stopped at once: see %s", log)
	case err != nil:
		return nil, 0, i18n.Errorf("The daemon does not answer (%v): see %s", err, log)
	}
	if v, err := c.Version(ctx); err == nil && v != version {
		return nil, 0, i18n.Errorf("The daemon started is version %s, not %s.", v, version)
	}
	return c, what, nil
}

var errDown = errors.New("down")

// waitVersion waits until the daemon of version answers (nil), or none
// does (errDown), failing after timeout while another version still runs.
func (c *Client) waitVersion(ctx context.Context, version string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		v, err := c.Version(ctx)
		switch {
		case err != nil:
			return errDown
		case v == version:
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			return errTimeout
		}
	}
}

// OperationError is the error of a failed operation. Reported tells that
// its events already reported it.
type OperationError struct {
	Message  string
	Reported bool
}

func (e *OperationError) Error() string { return e.Message }

// Run submits an operation (method and path of an action, body as JSON),
// waits until it finishes, and decodes its result into out (nil: ignored).
// A failed operation returns an *OperationError.
func (c *Client) Run(ctx context.Context, method, path string, body, out any) error {
	return c.RunWithEvents(ctx, method, path, body, out, nil)
}

// RunWithEvents is Run, passing each event of the operation to onEvent
// (nil: ignored) as it comes.
func (c *Client) RunWithEvents(ctx context.Context, method, path string, body, out any,
	onEvent func(daemon.Event)) error {
	var op daemon.Operation
	if err := c.Do(ctx, method, path, body, &op); err != nil {
		return err
	}
	seen := 0
	for {
		if onEvent != nil {
			for ; seen < len(op.Events); seen++ {
				onEvent(op.Events[seen])
			}
		}
		if op.Status == daemon.Succeeded || op.Status == daemon.Failed {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
		if err := c.Do(ctx, http.MethodGet, "/api/v1/operations/"+op.ID, nil, &op); err != nil {
			return err
		}
	}
	if op.Status == daemon.Failed {
		return &OperationError{Message: op.Error, Reported: op.Reported}
	}
	if out == nil || op.Result == nil {
		return nil
	}
	data, err := json.Marshal(op.Result)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}
