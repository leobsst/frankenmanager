package daemon

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"sync"
	"time"

	"github.com/leobsst/frankenmanager/internal/core/desktop"
	"github.com/leobsst/frankenmanager/internal/i18n"
)

// Approval: the dashboard of this machine signs in without the password nor
// the CLI once the user of this machine allows it in a dialog of their
// desktop session (Server.Ask). The page asks (POST /api/v1/auth/approval)
// and gets a short code, shown in the dialog too, and a secret; it then
// waits for the answer with the secret (POST /api/v1/auth/approval/claim),
// which opens the session once allowed. A process that is not in that
// desktop session (another account, a container on the host network) can
// send the request, never answer it, and never claim another's.
//
// One request waits at a time: a second one is refused while it does, so
// that the dialog on screen is always the one of the page showing its code.
// A denial makes the next request wait approvalCooldown.

// The timings of the approval requests.
var (
	// approvalTTL is how long the dialog waits for an answer.
	approvalTTL = 60 * time.Second
	// approvalCooldown follows a denial: no new dialog before it ends.
	approvalCooldown = 10 * time.Second
	// approvalPoll bounds how long a claim waits for the answer before it
	// answers "pending" (the page asks again).
	approvalPoll = 25 * time.Second
)

type approvalState int

const (
	approvalPending approvalState = iota
	approvalAllowed
	approvalDenied
	approvalExpired     // no answer in time
	approvalUnavailable // no dialog could be shown
)

// approvalRequest is a sign-in waiting for, or just given, its answer.
type approvalRequest struct {
	hash    [sha256.Size]byte // of the secret of the page
	code    string
	expires time.Time
	state   approvalState
	done    chan struct{} // closed with the answer
	cancel  context.CancelFunc
}

// approvals holds the request of the moment, in memory only.
type approvals struct {
	mu  sync.Mutex
	cur *approvalRequest
	// last is the latest request answered without a session (denied,
	// expired, not shown): its page still learns the answer
	last      *approvalRequest
	coolUntil time.Time
}

// find returns the request of token, nil when none.
func (a *approvals) find(token string) *approvalRequest {
	if token == "" {
		return nil
	}
	sum := sha256.Sum256([]byte(token))
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, req := range []*approvalRequest{a.cur, a.last} {
		if req != nil && subtle.ConstantTimeCompare(sum[:], req.hash[:]) == 1 {
			return req
		}
	}
	return nil
}

// clear drops the request of the moment and closes its dialog: a new
// password signs every device out, including the one being allowed.
func (a *approvals) clear() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cur != nil {
		a.cur.cancel()
		a.cur = nil
	}
	a.last = nil
}

// Approval is a sign-in request, as POST /api/v1/auth/approval answers it.
type Approval struct {
	// Code is shown by the page and in the dialog, to tell them together
	Code string `json:"code"`
	// Token claims the session (POST /api/v1/auth/approval/claim): only
	// the page that asked has it
	Token   string    `json:"token"`
	Expires time.Time `json:"expires_at"`
}

// canAsk reports whether this daemon can show the dialog.
func (s *Server) canAsk() bool {
	return s.Ask != nil && (s.CanAsk == nil || s.CanAsk())
}

// approvalGuard answers the approval requests that are not from the
// dashboard of this machine (404), or when the password is required here
// (403). It reports whether the request goes on.
func (s *Server) approvalGuard(w http.ResponseWriter, r *http.Request) bool {
	if rq := requesterOf(r); !rq.dashboard || r.Header.Get("Origin") == "" {
		writeError(w, http.StatusNotFound, i18n.T("Not found."))
		return false
	}
	if cfg := s.access(); cfg.LocalAuth && cfg.PasswordSet() {
		writeError(w, http.StatusForbidden, i18n.T("The dashboard password is required on this machine too (DASHBOARD_LOCAL_AUTH)."))
		return false
	}
	return true
}

// approvalCode is a random 4-digit code, to match the page with the dialog
// (not a secret: the token is).
func approvalCode() string {
	n, _ := rand.Int(rand.Reader, big.NewInt(10000))
	return fmt.Sprintf("%04d", n.Int64())
}

// createApproval asks the user of this machine whether the page may sign
// in, in a dialog of their desktop session.
func (s *Server) createApproval(w http.ResponseWriter, r *http.Request) {
	if !s.approvalGuard(w, r) {
		return
	}
	if !s.canAsk() {
		writeError(w, http.StatusServiceUnavailable, i18n.T("This machine has no desktop session to ask in: sign in with the password, or run 'frankenmanager dashboard'."))
		return
	}
	now := time.Now()
	a := &s.approvals
	a.mu.Lock()
	if a.cur != nil {
		a.mu.Unlock()
		writeError(w, http.StatusConflict, i18n.T("Another sign-in request is waiting for an answer on this machine: deny it if it is not yours, then try again."))
		return
	}
	if now.Before(a.coolUntil) {
		a.mu.Unlock()
		writeError(w, http.StatusTooManyRequests, i18n.T("A sign-in request was just denied: try again in a few seconds."))
		return
	}
	token := randomHex(32)
	ctx, cancel := context.WithTimeout(s.serveContext(), approvalTTL)
	req := &approvalRequest{hash: sha256.Sum256([]byte(token)), code: approvalCode(), expires: now.Add(approvalTTL),
		done: make(chan struct{}), cancel: cancel}
	a.cur = req
	a.mu.Unlock()

	rq := requesterOf(r)
	s.logAccess(rq, "approval_requested", deviceOf(r))
	q := desktop.Question{
		Title: "FrankenManager",
		Message: i18n.Tf("A browser asks to sign in to the FrankenManager dashboard of this machine.\n\n"+
			"Code shown by the page: %s\n\nAllow it only if you just asked for it and the code matches. Allow this browser?", req.code),
		Allow: i18n.T("Allow"),
		Deny:  i18n.T("Deny"),
	}
	go func() {
		allowed, err := s.Ask(ctx, q)
		state := approvalDenied
		switch {
		case errors.Is(err, desktop.ErrNoAnswer) || ctx.Err() != nil:
			state = approvalExpired
		case err != nil:
			state = approvalUnavailable
			if s.Logf != nil {
				s.Logf("sign-in approval: %v", err)
			}
		case allowed:
			state = approvalAllowed
		}
		a.mu.Lock()
		req.state = state
		if state == approvalDenied {
			a.coolUntil = time.Now().Add(approvalCooldown)
		}
		// A request without a claimable answer is over: the next one may come
		if state != approvalAllowed && a.cur == req {
			a.cur, a.last = nil, req
		}
		a.mu.Unlock()
		close(req.done)
		// An allowed request not claimed in time is dropped
		if state == approvalAllowed {
			time.AfterFunc(approvalPoll, func() {
				a.mu.Lock()
				defer a.mu.Unlock()
				if a.cur == req {
					a.cur = nil
				}
			})
		}
		cancel()
	}()
	writeJSON(w, http.StatusOK, Approval{Code: req.code, Token: token, Expires: req.expires.UTC()})
}

// claimApproval waits for the answer to the request of token, at most
// approvalPoll: 202 while it is pending, the session once allowed (once).
func (s *Server) claimApproval(w http.ResponseWriter, r *http.Request) {
	if !s.approvalGuard(w, r) {
		return
	}
	var body struct {
		Token string `json:"token"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	a := &s.approvals
	req := a.find(body.Token)
	if req == nil {
		// Also a request already claimed, or replaced by a newer one
		writeError(w, http.StatusGone, i18n.T("This sign-in request is over: ask again."))
		return
	}
	select {
	case <-req.done:
	case <-time.After(approvalPoll):
	case <-r.Context().Done():
		return
	}
	a.mu.Lock()
	state := req.state
	taken := state == approvalAllowed && a.cur == req
	if taken {
		a.cur = nil
	}
	a.mu.Unlock()
	switch {
	case taken:
		s.openSession(w, requesterOf(r), deviceOf(r), "approved")
	case state == approvalPending:
		writeJSON(w, http.StatusAccepted, map[string]string{"state": "pending"})
	case state == approvalDenied:
		writeError(w, http.StatusForbidden, i18n.T("The sign-in request was denied on this machine."))
	case state == approvalUnavailable:
		writeError(w, http.StatusServiceUnavailable, i18n.T("The sign-in request could not be shown on this machine: sign in with the password, or run 'frankenmanager dashboard'."))
	default:
		writeError(w, http.StatusGone, i18n.T("This sign-in request is over: ask again."))
	}
}

// deviceOf names the device of a request: its User-Agent, shortened.
func deviceOf(r *http.Request) string {
	device := r.UserAgent()
	if len(device) > 200 {
		device = device[:200]
	}
	return device
}
