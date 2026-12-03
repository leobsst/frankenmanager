package daemon

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/leobsst/frankenmanager/internal/core/access"
	"github.com/leobsst/frankenmanager/internal/core/desktop"
	"github.com/leobsst/frankenmanager/internal/core/store"
)

// answer is what the fake dialog answers.
type answer struct {
	allowed bool
	err     error
}

// askingServer is a dashboard server whose dialog shows its questions on
// asked and waits for an answer on answers.
func askingServer(t *testing.T, cfg AccessConfig) (*Server, chan desktop.Question, chan answer) {
	t.Helper()
	s := dashboardServer(t, cfg)
	asked, answers := make(chan desktop.Question, 1), make(chan answer, 1)
	s.Ask = func(ctx context.Context, q desktop.Question) (bool, error) {
		asked <- q
		select {
		case a := <-answers:
			return a.allowed, a.err
		case <-ctx.Done():
			return false, desktop.ErrNoAnswer
		}
	}
	poll, cool := approvalPoll, approvalCooldown
	approvalPoll, approvalCooldown = 50*time.Millisecond, time.Hour
	t.Cleanup(func() { approvalPoll, approvalCooldown = poll, cool })
	return s, asked, answers
}

// pagePost sends a POST of the dashboard page, with its Origin.
func pagePost(h http.Handler, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:51000"
	r.Host = "127.0.0.1:9444"
	r.Header.Set("Origin", "https://frankenmanager.test")
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// requestApproval asks to sign in and returns the answer of the daemon.
func requestApproval(t *testing.T, h http.Handler) Approval {
	t.Helper()
	w := pagePost(h, "/api/v1/auth/approval", "")
	var a Approval
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &a) != nil || a.Token == "" || len(a.Code) != 4 {
		t.Fatalf("approval request: %d %s", w.Code, w.Body)
	}
	return a
}

func claim(h http.Handler, token string) *httptest.ResponseRecorder {
	return pagePost(h, "/api/v1/auth/approval/claim", `{"token":"`+token+`"}`)
}

// The dashboard of this machine signs in without the password nor the CLI
// once its user allows it in a dialog of the desktop session; only the page
// that asked gets the session, once.
func TestDashboardApproval(t *testing.T) {
	s, asked, answers := askingServer(t, AccessConfig{Mode: access.Local})
	h := s.dashboardGuard(s.routes())

	var state AuthState
	w := dashboardRequest(h, http.MethodGet, "/api/v1/auth", "127.0.0.1:9444", nil)
	if json.Unmarshal(w.Body.Bytes(), &state) != nil || !state.LocalApproval {
		t.Errorf("auth state: %s", w.Body)
	}

	a := requestApproval(t, h)
	if q := <-asked; !strings.Contains(q.Message, a.Code) || q.Allow == "" || q.Deny == "" {
		t.Errorf("question = %+v", q)
	}
	// One request at a time: the dialog on screen is the one of the code shown
	if w := pagePost(h, "/api/v1/auth/approval", ""); w.Code != http.StatusConflict {
		t.Errorf("second request: %d", w.Code)
	}
	if w := claim(h, "not-the-token"); w.Code != http.StatusGone {
		t.Errorf("claim with another token: %d", w.Code)
	}
	if w := claim(h, a.Token); w.Code != http.StatusAccepted {
		t.Errorf("claim before the answer: %d %s", w.Code, w.Body)
	}

	answers <- answer{allowed: true}
	w = claim(h, a.Token)
	var res struct {
		Token   string        `json:"token"`
		Session store.Session `json:"session"`
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &res) != nil || res.Token == "" {
		t.Fatalf("claim once allowed: %d %s", w.Code, w.Body)
	}
	if len(w.Result().Cookies()) != 0 {
		t.Error("the dashboard listener set a cookie")
	}
	bearer := map[string]string{"Authorization": "Bearer " + res.Token}
	w = dashboardRequest(h, http.MethodGet, "/api/v1/auth", "127.0.0.1:9444", bearer)
	if json.Unmarshal(w.Body.Bytes(), &state) != nil || !state.Authenticated {
		t.Errorf("session refused: %s", w.Body)
	}
	if w := claim(h, a.Token); w.Code != http.StatusGone {
		t.Errorf("claimed twice: %d", w.Code)
	}

	// Denied: the page learns it, and no dialog comes back for a while
	a = requestApproval(t, h)
	<-asked
	answers <- answer{allowed: false}
	if w := claim(h, a.Token); w.Code != http.StatusForbidden {
		t.Errorf("claim once denied: %d %s", w.Code, w.Body)
	}
	if w := pagePost(h, "/api/v1/auth/approval", ""); w.Code != http.StatusTooManyRequests {
		t.Errorf("request right after a denial: %d", w.Code)
	}
	s.approvals.coolUntil = time.Time{}

	// No dialog could be shown
	a = requestApproval(t, h)
	<-asked
	answers <- answer{err: desktop.ErrUnavailable}
	if w := claim(h, a.Token); w.Code != http.StatusServiceUnavailable {
		t.Errorf("claim without a dialog: %d %s", w.Code, w.Body)
	}

	// No answer in time
	a = requestApproval(t, h)
	<-asked
	answers <- answer{err: desktop.ErrNoAnswer}
	if w := claim(h, a.Token); w.Code != http.StatusGone {
		t.Errorf("claim without an answer: %d %s", w.Code, w.Body)
	}

	// A new password drops the request being allowed
	a = requestApproval(t, h)
	<-asked
	s.approvals.clear()
	if w := claim(h, a.Token); w.Code != http.StatusGone {
		t.Errorf("claim after a new password: %d", w.Code)
	}
}

// Only the dashboard of this machine asks: not the remote access, not the
// socket, not when the password is required here, not without a dialog.
func TestDashboardApprovalRefused(t *testing.T) {
	s, _, _ := askingServer(t, AccessConfig{Mode: access.LAN})
	remote := s.remoteGuard(s.routes())
	token := login(t, remote, "192.168.1.5")
	if w := remoteRequest(remote, http.MethodPost, "/api/v1/auth/approval", "192.168.1.5", "",
		map[string]string{"Authorization": "Bearer " + token}); w.Code != http.StatusNotFound {
		t.Errorf("remote access: %d", w.Code)
	}
	r := httptest.NewRequest(http.MethodPost, "/api/v1/auth/approval", nil)
	r.Host = "127.0.0.1:9081"
	r.Header.Set("Authorization", "Bearer secret")
	w := httptest.NewRecorder()
	s.guard(s.routes()).ServeHTTP(w, r)
	if w.Code != http.StatusNotFound {
		t.Errorf("daemon token: %d", w.Code)
	}
	// Without the Origin of a page
	h := s.dashboardGuard(s.routes())
	if w := dashboardRequest(h, http.MethodPost, "/api/v1/auth/approval", "127.0.0.1:9444", nil); w.Code != http.StatusNotFound {
		t.Errorf("no Origin: %d", w.Code)
	}

	s, _, _ = askingServer(t, AccessConfig{Mode: access.Local, LocalAuth: true})
	if w := pagePost(s.dashboardGuard(s.routes()), "/api/v1/auth/approval", ""); w.Code != http.StatusForbidden {
		t.Errorf("DASHBOARD_LOCAL_AUTH: %d", w.Code)
	}

	s = dashboardServer(t, AccessConfig{Mode: access.Local})
	h = s.dashboardGuard(s.routes())
	if w := pagePost(h, "/api/v1/auth/approval", ""); w.Code != http.StatusServiceUnavailable {
		t.Errorf("no dialog: %d", w.Code)
	}
	var state AuthState
	w = dashboardRequest(h, http.MethodGet, "/api/v1/auth", "127.0.0.1:9444", nil)
	if json.Unmarshal(w.Body.Bytes(), &state) != nil || state.LocalApproval {
		t.Errorf("auth state without a dialog: %s", w.Body)
	}
}

// A session of this machine lasts a year unused, one of the remote access
// a month.
func TestSessionIdle(t *testing.T) {
	day := 24 * time.Hour
	if idleOf(store.Session{}) != 365*day || idleOf(store.Session{Remote: true}) != 30*day {
		t.Errorf("idle: local %v, remote %v", idleOf(store.Session{}), idleOf(store.Session{Remote: true}))
	}
}
