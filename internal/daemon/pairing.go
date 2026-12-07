package daemon

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/leobsst/frankenmanager/internal/core/access"
	"github.com/leobsst/frankenmanager/internal/core/env"
	"github.com/leobsst/frankenmanager/internal/i18n"
)

// Pairing: the dashboard of the host shows a QR code holding a one-time
// code; the mobile app scans it and exchanges the code for a session at
// POST /api/v1/auth/pair, without typing the password.

// The limits of the pairing codes.
var (
	// pairingTTL is how long a pairing code stays valid.
	pairingTTL = 5 * time.Minute
	// maxPairingCodes bounds the codes valid at once: a new one replaces
	// the oldest beyond it.
	maxPairingCodes = 5
)

// pairingCodeBytes is the entropy of a pairing code (128 bits).
const pairingCodeBytes = 16

// pairingLink is the link the QR code holds, read by the mobile app. It is an
// https link of the project's own domain (DASHBOARD_PAIR_HOST), which the app
// has verified with the system (App Links, Universal Links): with the system
// camera, only the app of the project opens it, where a custom URL scheme can
// be claimed by any other app. The parameters are in the fragment, which no
// server ever gets.
func pairingLink(host string) string {
	if host == "" {
		host = env.DefaultDashboardPairHost
	}
	return "https://" + strings.ToLower(host) + "/pair"
}

// pairingCode is a valid code, kept as the SHA-256 of its text only.
type pairingCode struct {
	id      string // shown to the clients, to tell which code was used
	hash    [sha256.Size]byte
	expires time.Time
}

// pairingCodes are the codes valid now, in memory only: a restart of the
// daemon invalidates them.
type pairingCodes struct {
	mu    sync.Mutex
	codes []pairingCode // oldest first
}

// add records a new code valid until now+pairingTTL and returns its text
// and id.
func (p *pairingCodes) add(now time.Time) (code, id string, expires time.Time) {
	return p.addFor(now, pairingTTL)
}

// addFor records a new code valid until now+ttl and returns its text and
// id: the launch codes of the dashboard (see launch.go) live shorter.
func (p *pairingCodes) addFor(now time.Time, ttl time.Duration) (code, id string, expires time.Time) {
	b := make([]byte, pairingCodeBytes)
	_, _ = rand.Read(b)
	code = base64.RawURLEncoding.EncodeToString(b)
	id = randomHex(8)
	expires = now.Add(ttl)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.prune(now)
	if len(p.codes) >= maxPairingCodes {
		p.codes = p.codes[len(p.codes)-maxPairingCodes+1:]
	}
	p.codes = append(p.codes, pairingCode{id: id, hash: sha256.Sum256([]byte(code)), expires: expires})
	return code, id, expires
}

// take consumes code: it reports the id of the code when it was valid, and
// it can never be used again. Every valid code is compared, in constant
// time.
func (p *pairingCodes) take(code string, now time.Time) (string, bool) {
	if code == "" {
		return "", false
	}
	sum := sha256.Sum256([]byte(code))
	p.mu.Lock()
	defer p.mu.Unlock()
	p.prune(now)
	found := -1
	for i := range p.codes {
		if subtle.ConstantTimeCompare(sum[:], p.codes[i].hash[:]) == 1 {
			found = i
		}
	}
	if found < 0 {
		return "", false
	}
	id := p.codes[found].id
	p.codes = append(p.codes[:found], p.codes[found+1:]...)
	return id, true
}

// clear forgets every code: a new password signs every device out,
// including those still to come with a code shown before.
func (p *pairingCodes) clear() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.codes = nil
}

// prune forgets the expired codes; p.mu is held.
func (p *pairingCodes) prune(now time.Time) {
	kept := p.codes[:0]
	for _, c := range p.codes {
		if now.Before(c.expires) {
			kept = append(kept, c)
		}
	}
	p.codes = kept
}

// Pairing is a new pairing code, as POST /api/v1/auth/pairing answers it.
type Pairing struct {
	ID      string    `json:"id"`
	Code    string    `json:"code"`
	Expires time.Time `json:"expires_at"`
	// URL is the base URL of the remote access, which the app calls
	URL string `json:"url"`
	// URLs are every address of the remote access, URL among them: the
	// one the device calls can be chosen (POST body "url")
	URLs []string `json:"urls"`
	Name string   `json:"name"`
	// CAFingerprint is the lowercase hex SHA-256 of the mkcert root CA
	// (DER), empty with a certificate of one's own
	CAFingerprint string `json:"ca_fingerprint,omitempty"`
	// QR is the text of the QR code
	QR string `json:"qr"`
}

// PairedEvent is the event stream message "paired": a device used a code.
type PairedEvent struct {
	ID      string `json:"id"` // of the code
	Device  string `json:"device"`
	Session string `json:"session"` // the id of its session
}

// pairingQR is the text of the QR code read by the mobile app.
func pairingQR(host, base, code, name, ca string) string {
	// In the order of the contract (url.Values.Encode sorts the keys)
	parts := []string{"v=1", "url=" + url.QueryEscape(base), "code=" + url.QueryEscape(code), "name=" + url.QueryEscape(name)}
	if ca != "" {
		parts = append(parts, "ca="+url.QueryEscape(ca))
	}
	return pairingLink(host) + "#" + strings.Join(parts, "&")
}

// createPairing makes a pairing code for a device to come: only a client
// already signed in (on the remote access, with the password again: see
// destructive), and only when the remote access is open, which the device
// will call.
func (s *Server) createPairing(w http.ResponseWriter, r *http.Request) {
	// The address the device will call, among those of the remote access
	// (the first one when none is given)
	var req struct {
		URL string `json:"url"`
	}
	if r.ContentLength != 0 && !readJSON(w, r, &req) {
		return
	}
	cfg := s.access()
	if !access.Remote(cfg.Mode) {
		writeError(w, http.StatusConflict, i18n.T("The remote access is closed (DASHBOARD_ACCESS=local): open it to the local network or the Internet to pair a device."))
		return
	}
	urls := s.remoteURLs(cfg)
	base := ""
	if len(urls) > 0 {
		base = urls[0]
	}
	if req.URL != "" {
		if !slices.Contains(urls, req.URL) {
			writeError(w, http.StatusBadRequest, i18n.Tf("%s is not an address of the remote access.", req.URL))
			return
		}
		base = req.URL
	}
	if base == "" {
		if s.remote.running() == "" {
			writeError(w, http.StatusConflict, i18n.T("The remote access is not running: set the dashboard password first, then check the daemon log."))
		} else {
			writeError(w, http.StatusConflict, i18n.T("The address of the remote access is unknown: this machine has no address on the local network."))
		}
		return
	}
	name, _ := os.Hostname()
	ca := ""
	if cfg.TLSCert == "" {
		ca = s.caFingerprint(r)
	}
	code, id, expires := s.pairings.add(time.Now())
	writeJSON(w, http.StatusOK, Pairing{ID: id, Code: code, Expires: expires.UTC(), URL: base, URLs: urls, Name: name,
		CAFingerprint: ca, QR: pairingQR(cfg.PairHost, base, code, name, ca)})
}

// pair exchanges a pairing code for a session, on the remote access only
// (remoteGuard: allowed addresses). A wrong code counts as a wrong
// password for the guessing protection.
func (s *Server) pair(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code   string `json:"code"`
		Device string `json:"device"`
	}
	rq := requesterOf(r)
	if !rq.remote {
		writeError(w, http.StatusNotFound, i18n.T("Not found."))
		return
	}
	if !readJSON(w, r, &req) {
		return
	}
	now := time.Now()
	if !s.limiter.begin(rq.ip, now) {
		writeError(w, http.StatusTooManyRequests, i18n.T("Too many wrong passwords: try again later."))
		return
	}
	device := req.Device
	if device == "" {
		device = r.UserAgent()
	}
	if len(device) > 200 {
		device = device[:200]
	}
	id, ok := s.pairings.take(req.Code, now)
	if !ok {
		s.limiter.failed(rq.ip, now)
		s.logAccess(rq, "pair_failed", device)
		writeError(w, http.StatusUnauthorized, i18n.T("Invalid or expired pairing code: show a new one on the dashboard of the host."))
		return
	}
	s.limiter.succeeded(rq.ip)
	if sess := s.openSession(w, rq, device, "paired"); sess != nil {
		s.Bus.Publish("paired", PairedEvent{ID: id, Device: device, Session: sess.ID})
	}
}

// remoteURL is the base URL of the remote access, "" when it is off or
// its address unknown: the first of remoteURLs.
func (s *Server) remoteURL(cfg AccessConfig) string {
	if urls := s.remoteURLs(cfg); len(urls) > 0 {
		return urls[0]
	}
	return ""
}

// remoteURLs are the base URLs the remote access answers at, none when it
// is off: the public name of a certificate of one's own
// (DASHBOARD_TLS_CERT), then the address of this machine on the local
// network, then its addresses on its other network interfaces (the remote
// access listens on every one of them).
func (s *Server) remoteURLs(cfg AccessConfig) []string {
	if s.remote.running() == "" {
		return nil
	}
	port := strconv.Itoa(cfg.RemotePort)
	var urls []string
	add := func(host string) {
		if host == "" {
			return
		}
		u := "https://" + net.JoinHostPort(host, port)
		if !slices.Contains(urls, u) {
			urls = append(urls, u)
		}
	}
	if cfg.TLSCert != "" {
		add(certName(cfg.TLSCert))
	}
	if s.LANIP != nil {
		add(s.LANIP())
	}
	if s.InterfaceIPs != nil {
		for _, ip := range s.InterfaceIPs() {
			add(ip)
		}
	}
	return urls
}

// certName is the first name a certificate file is made for, other than
// localhost and wildcards, "" when none.
func certName(file string) string {
	cert := readCert(file)
	if cert == nil {
		return ""
	}
	for _, n := range cert.DNSNames {
		if n != "localhost" && !strings.HasPrefix(n, "*") {
			return n
		}
	}
	return ""
}

// readCert parses the first certificate of a PEM file, nil when it cannot.
func readCert(file string) *x509.Certificate {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	for {
		var block *pem.Block
		block, data = pem.Decode(data)
		if block == nil {
			return nil
		}
		if block.Type == "CERTIFICATE" {
			cert, err := x509.ParseCertificate(block.Bytes)
			if err != nil {
				return nil
			}
			return cert
		}
	}
}

// caFingerprint is the lowercase hex SHA-256 of the mkcert root CA (DER)
// that signed the certificate of the remote access, "" when it cannot be
// read or did not sign it.
func (s *Server) caFingerprint(r *http.Request) string {
	if s.RootCAPath == nil {
		return ""
	}
	path, err := s.RootCAPath(r.Context())
	if err != nil {
		return ""
	}
	ca := readCert(path)
	if ca == nil {
		return ""
	}
	s.remote.mu.Lock()
	certFile, _, _ := strings.Cut(s.remote.cert, "\n")
	s.remote.mu.Unlock()
	if cert := readCert(certFile); cert == nil || cert.CheckSignatureFrom(ca) != nil {
		return ""
	}
	sum := sha256.Sum256(ca.Raw)
	return hex.EncodeToString(sum[:])
}
