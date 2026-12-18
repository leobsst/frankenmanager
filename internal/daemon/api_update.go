package daemon

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/leobsst/frankenmanager/internal/core/updater"
	"github.com/leobsst/frankenmanager/internal/i18n"
)

// The lookups of GET /api/v1/update are kept updateTTL: the dashboards
// poll, GitHub allows 60 unauthenticated requests per hour. A failed one is
// retried at most once per updateRetry; ?refresh=true always looks up.
var (
	updateTTL   = time.Hour
	updateRetry = 10 * time.Minute
)

// UpdateInfo is GET /api/v1/update: the installed version, the latest
// release and the notes of every version in between.
type UpdateInfo struct {
	Version string `json:"version"`
	// Latest is the latest stable release, null when GitHub lists none
	Latest          *string `json:"latest"`
	UpdateAvailable bool    `json:"update_available"`
	// Releases are the releases newer than Version, newest first
	Releases []updater.Notes `json:"releases"`
	// Command installs the update, in a terminal of the host: it needs the
	// rights of an administrator, which the daemon has not
	Command string `json:"command"`
	// CanInstall: POST /api/v1/update installs it, for this requester
	CanInstall bool `json:"can_install"`
	// Installing: an update asked through the API is running; InstallError
	// is why the last one failed
	Installing   bool      `json:"installing"`
	InstallError string    `json:"install_error,omitempty"`
	CheckedAt    time.Time `json:"checked_at"`
	// Error is the failure of the last lookup, when an earlier one answers
	Error string `json:"error,omitempty"`
}

// updateCache holds the last lookup of the releases.
type updateCache struct {
	mu       sync.Mutex
	info     *UpdateInfo // last successful lookup
	err      error       // last failure, nil after a success
	failedAt time.Time
}

// updateInstall is the update asked through the API. It is not an operation:
// it stops and starts the server through the queue itself.
type updateInstall struct {
	mu      sync.Mutex
	running bool
	err     string // why the last one failed
}

// begin reports whether an update may start: one at a time.
func (i *updateInstall) begin() bool {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.running {
		return false
	}
	i.running, i.err = true, ""
	return true
}

func (i *updateInstall) end(err error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.running = false
	if err != nil {
		i.err = err.Error()
	}
}

// withInstall completes info with the state of the installation, as r may
// ask for it: from this machine only, where the password is asked.
func (s *Server) withInstall(r *http.Request, info UpdateInfo) UpdateInfo {
	info.CanInstall = !requesterOf(r).remote && s.canInstallUpdate()
	s.install.mu.Lock()
	defer s.install.mu.Unlock()
	info.Installing, info.InstallError = s.install.running, s.install.err
	return info
}

func (s *Server) canInstallUpdate() bool {
	return s.InstallUpdate != nil && (s.CanInstallUpdate == nil || s.CanInstallUpdate())
}

// installUpdate starts the installation of the latest release: 202, then
// "update" events. The daemon is replaced at the end of a successful one.
func (s *Server) installUpdate(w http.ResponseWriter, r *http.Request) {
	if requesterOf(r).remote {
		writeError(w, http.StatusForbidden, i18n.T("Install the update from its machine: the administrator password is asked there."))
		return
	}
	if s.Updater == nil || !s.canInstallUpdate() {
		writeError(w, http.StatusServiceUnavailable, i18n.T("The administrator password cannot be asked on this machine."))
		return
	}
	info, err := s.checkUpdate(context.WithoutCancel(r.Context()), false)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	if !info.UpdateAvailable || info.Latest == nil {
		writeError(w, http.StatusConflict, i18n.T("Already on the latest version!"))
		return
	}
	if !s.install.begin() {
		writeError(w, http.StatusConflict, i18n.T("An update is already being installed."))
		return
	}
	s.Bus.Publish("update", struct{}{})
	version := *info.Latest
	go func() {
		err := s.InstallUpdate(version)
		if err != nil {
			s.logf("update to %s: %v", version, err)
		}
		s.install.end(err)
		s.Bus.Publish("update", struct{}{})
	}()
	writeJSON(w, http.StatusAccepted, s.withInstall(r, info))
}

// updateInfo answers the release lookup, from the cache unless
// ?refresh=true. GitHub unreachable or rate limited without an earlier
// answer: 502 with the reason.
func (s *Server) updateInfo(w http.ResponseWriter, r *http.Request) {
	if s.Updater == nil {
		writeError(w, http.StatusServiceUnavailable, i18n.T("Update checks are not available here."))
		return
	}
	// The lookup is shared by every client: one leaving does not cancel it
	info, err := s.checkUpdate(context.WithoutCancel(r.Context()), r.URL.Query().Get("refresh") == "true")
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.withInstall(r, info))
}

// checkUpdate returns the cached lookup while fresh, or looks up GitHub
// (force: always). One lookup at a time: concurrent requests wait for it.
func (s *Server) checkUpdate(ctx context.Context, force bool) (UpdateInfo, error) {
	c := &s.updates
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if s.Updater.Now != nil {
		now = s.Updater.Now()
	}
	if !force {
		if c.info != nil && c.err == nil && now.Sub(c.info.CheckedAt) < updateTTL {
			return *c.info, nil
		}
		if c.err != nil && now.Sub(c.failedAt) < updateRetry {
			return c.stale()
		}
	}
	cl, err := s.Updater.Changelog(ctx)
	if err != nil {
		c.err, c.failedAt = err, now
		return c.stale()
	}
	info := UpdateInfo{Version: s.Version, UpdateAvailable: cl.Available, Releases: cl.Newer,
		Command: updateCommand(s.Updater.GOOS), CheckedAt: now}
	if cl.Latest != nil {
		info.Latest = &cl.Latest.Version
	}
	if info.Releases == nil {
		info.Releases = []updater.Notes{}
	}
	c.info, c.err = &info, nil
	return info, nil
}

// stale returns the last successful lookup with the last error, or the
// error alone when there was none.
func (c *updateCache) stale() (UpdateInfo, error) {
	if c.info == nil {
		return UpdateInfo{}, c.err
	}
	info := *c.info
	info.Error = c.err.Error()
	return info, nil
}

// updateCommand is the command installing the update on goos.
func updateCommand(goos string) string {
	if goos == "windows" {
		return "frankenmanager update"
	}
	return "sudo frankenmanager update"
}
