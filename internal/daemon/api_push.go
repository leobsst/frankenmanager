package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/leobsst/frankenmanager/internal/core/env"
	"github.com/leobsst/frankenmanager/internal/core/store"
	"github.com/leobsst/frankenmanager/internal/core/vault"
	"github.com/leobsst/frankenmanager/internal/core/webpush"
	"github.com/leobsst/frankenmanager/internal/i18n"
)

// Update notifications of the installed dashboard (Web Push): the browsers
// subscribe with the VAPID key of this daemon, which looks up the releases
// every pushCheckEvery (the cache of GET /api/v1/update) and announces a
// new version once, to the browsers whose session is still valid. Nothing
// goes through a third party but the push service of each browser.
var (
	pushFirstCheck = time.Minute
	pushCheckEvery = time.Hour
)

const (
	// pushSubject is the contact the push services see in the VAPID token
	pushSubject = "https://frankenmanager.dev"
	// pushTTL is how long a push service keeps a notification for a
	// browser that is offline
	pushTTL = 4 * 24 * time.Hour
	// pushTopic replaces an announce not delivered yet by the next one
	pushTopic = "daemon-update"
)

// pushState holds the VAPID key once read, and the sender (replaced in the
// tests).
type pushState struct {
	mu   sync.Mutex
	key  *webpush.Key
	send func(ctx context.Context, key *webpush.Key, sub webpush.Subscription, msg webpush.Message) error
}

// pushAvailable reports whether this daemon sends update notifications:
// it looks up the releases and keeps sessions.
func (s *Server) pushAvailable() bool { return s.Updater != nil && s.OpenStore != nil }

// pushKey returns the VAPID key, generated and kept at the first use.
func (s *Server) pushKey(st *store.Store) (*webpush.Key, error) {
	s.push.mu.Lock()
	defer s.push.mu.Unlock()
	if s.push.key != nil {
		return s.push.key, nil
	}
	saved, ok, err := st.Setting(store.SettingPushKey)
	if err != nil {
		return nil, err
	}
	v := vault.New(st)
	if ok {
		// A new key would silence the browsers already subscribed: not for a
		// keychain that is only locked
		if saved, err = v.Open(env.PushKeyName, saved); err != nil {
			return nil, err
		}
		if k, err := webpush.ParseKey(saved); err == nil {
			s.push.key = k
			return k, nil
		}
	}
	// None yet, or unreadable: a new one (the browsers subscribed with the
	// old one subscribe again, see web/embedded/src/push.ts)
	k, err := webpush.NewKey()
	if err != nil {
		return nil, err
	}
	m, err := k.Marshal()
	if err != nil {
		return nil, err
	}
	if m, err = v.Seal(env.PushKeyName, m); err != nil {
		return nil, err
	}
	if err := st.SetSetting(store.SettingPushKey, m); err != nil {
		return nil, err
	}
	s.push.key = k
	return k, nil
}

// PushInfo is GET /api/v1/push.
type PushInfo struct {
	// PublicKey is the applicationServerKey of PushManager.subscribe
	PublicKey string `json:"public_key"`
}

// pushInfo answers the public VAPID key.
func (s *Server) pushInfo(w http.ResponseWriter, _ *http.Request) {
	if !s.pushAvailable() {
		writeError(w, http.StatusServiceUnavailable, i18n.T("Update notifications are not available here."))
		return
	}
	st, err := s.OpenStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer func() { _ = st.Close() }()
	k, err := s.pushKey(st)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, PushInfo{PublicKey: k.PublicKey()})
}

// subscribePush subscribes the browser of the session to the update
// notifications.
func (s *Server) subscribePush(w http.ResponseWriter, r *http.Request) {
	if !s.pushAvailable() {
		writeError(w, http.StatusServiceUnavailable, i18n.T("Update notifications are not available here."))
		return
	}
	rq := requesterOf(r)
	if rq.session == nil {
		writeError(w, http.StatusForbidden, i18n.T("Sign in to the dashboard to receive its notifications."))
		return
	}
	var sub webpush.Subscription
	if !readJSON(w, r, &sub) {
		return
	}
	if sub.Valid() != nil {
		writeError(w, http.StatusBadRequest, i18n.T("This browser's push subscription is not supported."))
		return
	}
	st, err := s.OpenStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer func() { _ = st.Close() }()
	err = st.AddPushSubscription(store.PushSubscription{Endpoint: sub.Endpoint, P256dh: sub.P256dh, Auth: sub.Auth,
		SessionID: rq.session.ID}, time.Now())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, struct{}{})
}

// pushEndpoint is the body of POST /api/v1/push/unsubscribe.
type pushEndpoint struct {
	Endpoint string `json:"endpoint"`
}

// unsubscribePush forgets a subscription.
func (s *Server) unsubscribePush(w http.ResponseWriter, r *http.Request) {
	if !s.pushAvailable() {
		writeError(w, http.StatusServiceUnavailable, i18n.T("Update notifications are not available here."))
		return
	}
	var body pushEndpoint
	if !readJSON(w, r, &body) {
		return
	}
	st, err := s.OpenStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer func() { _ = st.Close() }()
	if err := st.RemovePushSubscription(body.Endpoint); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, struct{}{})
}

// watchReleases announces the new releases to the subscribed browsers
// until ctx is done.
func (s *Server) watchReleases(ctx context.Context) {
	timer := time.NewTimer(pushFirstCheck)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			if err := s.announceRelease(ctx); err != nil {
				s.logf("update notifications: %v", err)
			}
			timer.Reset(pushCheckEvery)
		}
	}
}

// pushPayload is what the service worker receives (web/embedded/sw/sw.js).
type pushPayload struct {
	Kind    string `json:"kind"`
	Version string `json:"version"`
	Title   string `json:"title"`
	Body    string `json:"body"`
}

// announceRelease sends the latest release to the subscribed browsers,
// once: a version announced to at least one of them is not sent again.
// The subscriptions their push service no longer knows are forgotten.
func (s *Server) announceRelease(ctx context.Context) error {
	if !s.pushAvailable() {
		return nil
	}
	info, err := s.checkUpdate(ctx, false)
	if err != nil || !info.UpdateAvailable || info.Latest == nil {
		return nil // no release to announce, or GitHub unreachable: next time
	}
	latest := *info.Latest
	subs, key, err := s.pushTargets(latest)
	if err != nil || len(subs) == 0 {
		return err
	}
	host, _ := os.Hostname()
	title := i18n.Tf("FrankenManager %s is available", latest)
	body := i18n.Tf("This machine runs version %s: open the dashboard to see what is new.", s.Version)
	if host != "" {
		body = i18n.Tf("%s runs version %s: open the dashboard to see what is new.", host, s.Version)
	}
	payload, err := json.Marshal(pushPayload{Kind: "daemon", Version: latest, Title: title, Body: body})
	if err != nil {
		return err
	}
	msg := webpush.Message{Payload: payload, TTL: pushTTL, Topic: pushTopic}
	send := s.push.send
	if send == nil {
		send = func(ctx context.Context, key *webpush.Key, sub webpush.Subscription, msg webpush.Message) error {
			return (&webpush.Sender{Key: key, Subject: pushSubject}).Send(ctx, sub, msg)
		}
	}
	var gone []string
	var errs []error
	sent := false
	for _, sub := range subs {
		err := send(ctx, key, sub, msg)
		switch {
		case errors.Is(err, webpush.ErrGone):
			gone = append(gone, sub.Endpoint)
		case err != nil:
			errs = append(errs, err)
		default:
			sent = true
		}
	}
	st, err := s.OpenStore()
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()
	for _, endpoint := range gone {
		errs = append(errs, st.RemovePushSubscription(endpoint))
	}
	if sent {
		errs = append(errs, st.SetSetting(store.SettingPushNotified, latest))
	}
	return errors.Join(errs...)
}

// pushTargets returns the subscriptions to tell about latest, with the
// VAPID key; none when it was announced already. The store is closed
// before sending: the push services may be slow.
func (s *Server) pushTargets(latest string) ([]webpush.Subscription, *webpush.Key, error) {
	st, err := s.OpenStore()
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = st.Close() }()
	if v, _, err := st.Setting(store.SettingPushNotified); err != nil || v == latest {
		return nil, nil, err
	}
	stored, err := st.PushSubscriptions()
	if err != nil || len(stored) == 0 {
		return nil, nil, err
	}
	key, err := s.pushKey(st)
	if err != nil {
		return nil, nil, err
	}
	subs := make([]webpush.Subscription, len(stored))
	for i, sub := range stored {
		subs[i] = webpush.Subscription{Endpoint: sub.Endpoint, P256dh: sub.P256dh, Auth: sub.Auth}
	}
	return subs, key, nil
}
