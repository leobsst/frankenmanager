package daemon

import (
	"net/http"
	"time"

	"github.com/leobsst/frankenmanager/internal/i18n"
)

// Launch codes: the dashboard of this machine signs in without the password
// (POST /api/v1/auth/local) with a one-time code that the CLI makes over the
// socket (POST /api/v1/auth/launch) and hands to the browser in the URL
// fragment, #launch=<code>, which no server receives. The Host and Origin
// headers that the dashboard listener checks prove nothing: any process of
// this machine (another user, a container on the host network) sends them.
// The codes are kept like the pairing codes: 128 random bits, hashed, in
// memory only, valid once, at most maxPairingCodes at a time.

// launchTTL is how long a launch code stays valid: the browser opens
// right away.
var launchTTL = 60 * time.Second

// Launch is a new launch code, as POST /api/v1/auth/launch answers it.
type Launch struct {
	Code    string    `json:"code"`
	Expires time.Time `json:"expires_at"`
}

// createLaunch makes a launch code: only for the clients that hold more than
// a dashboard session, the socket (0600) and 127.0.0.1:DASHBOARD_PORT with
// the daemon token. The remote access and the dashboard listener answer 404.
func (s *Server) createLaunch(w http.ResponseWriter, r *http.Request) {
	if rq := requesterOf(r); rq.remote || rq.dashboard {
		writeError(w, http.StatusNotFound, i18n.T("Not found."))
		return
	}
	code, _, expires := s.launches.addFor(time.Now(), launchTTL)
	writeJSON(w, http.StatusOK, Launch{Code: code, Expires: expires.UTC()})
}
