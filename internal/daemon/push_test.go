package daemon

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/leobsst/frankenmanager/internal/core/store"
	"github.com/leobsst/frankenmanager/internal/core/vault/vaulttest"
	"github.com/leobsst/frankenmanager/internal/core/webpush"
)

// pushServer is updateServer (1.2.3 installed, 1.4.0 out) with a store
// holding one session, and a sender that records instead of sending.
func pushServer(t *testing.T) (*Server, *store.Store, map[string]int, map[string]error) {
	t.Helper()
	now := time.Now()
	s := updateServer(t, &fakeGitHub{answer: githubAnswer(http.StatusOK, nil, releasesJSON)}, &now)
	path := filepath.Join(t.TempDir(), "db.sqlite")
	s.OpenStore = func() (*store.Store, error) { return store.Open(path) }
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	for _, id := range []string{"s1", "s2"} {
		if err := st.AddSession(store.Session{ID: id, Created: now, LastSeen: now}, "hash-"+id); err != nil {
			t.Fatal(err)
		}
	}
	sent := map[string]int{}
	fail := map[string]error{}
	s.push.send = func(_ context.Context, _ *webpush.Key, sub webpush.Subscription, msg webpush.Message) error {
		var p pushPayload
		if err := json.Unmarshal(msg.Payload, &p); err != nil || p.Version != "1.4.0" || p.Kind != "daemon" {
			t.Errorf("payload %s", msg.Payload)
		}
		if err := fail[sub.Endpoint]; err != nil {
			return err
		}
		sent[sub.Endpoint]++
		return nil
	}
	return s, st, sent, fail
}

func browserKeys(t *testing.T) (p256dh, auth string) {
	t.Helper()
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	secret := make([]byte, 16)
	_, _ = rand.Read(secret)
	enc := base64.RawURLEncoding
	return enc.EncodeToString(k.PublicKey().Bytes()), enc.EncodeToString(secret)
}

// A release is announced once to the browsers of valid sessions; a
// subscription the push service no longer knows is forgotten.
func TestAnnounceReleaseOnce(t *testing.T) {
	s, st, sent, fail := pushServer(t)
	for endpoint, session := range map[string]string{
		"https://fcm.googleapis.com/a":     "s1",
		"https://web.push.apple.com/gone":  "s2",
		"https://fcm.googleapis.com/stale": "revoked",
	} {
		if err := st.AddPushSubscription(store.PushSubscription{Endpoint: endpoint, P256dh: "k", Auth: "a", SessionID: session}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	fail["https://web.push.apple.com/gone"] = webpush.ErrGone

	if err := s.announceRelease(context.Background()); err != nil {
		t.Fatal(err)
	}
	if sent["https://fcm.googleapis.com/a"] != 1 || sent["https://fcm.googleapis.com/stale"] != 0 {
		t.Fatalf("sent %v", sent)
	}
	subs, err := st.PushSubscriptions()
	if err != nil || len(subs) != 1 || subs[0].Endpoint != "https://fcm.googleapis.com/a" {
		t.Fatalf("subscriptions %v, %v", subs, err)
	}

	// Announced: not again
	if err := s.announceRelease(context.Background()); err != nil {
		t.Fatal(err)
	}
	if sent["https://fcm.googleapis.com/a"] != 1 {
		t.Fatalf("announced twice: %v", sent)
	}
}

// Only the push services of the browsers are accepted: the daemon never
// posts to an address a client chose.
func TestSubscribePushChecksTheEndpoint(t *testing.T) {
	s, st, _, _ := pushServer(t)
	p256dh, auth := browserKeys(t)
	sess := store.Session{ID: "s1"}
	subscribe := func(endpoint string) int {
		body := `{"endpoint":"` + endpoint + `","p256dh":"` + p256dh + `","auth":"` + auth + `"}`
		r := httptest.NewRequest(http.MethodPost, "/api/v1/push/subscribe", strings.NewReader(body))
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, withRequester(r, requester{remote: true, session: &sess}))
		return w.Code
	}
	if code := subscribe("https://192.168.1.10:8443/admin"); code != http.StatusBadRequest {
		t.Fatalf("any address: %d", code)
	}
	if code := subscribe("https://fcm.googleapis.com/fcm/send/abc"); code != http.StatusOK {
		t.Fatalf("FCM: %d", code)
	}
	subs, err := st.PushSubscriptions()
	if err != nil || len(subs) != 1 || subs[0].Endpoint != "https://fcm.googleapis.com/fcm/send/abc" {
		t.Fatalf("subscriptions %v, %v", subs, err)
	}
}

// A locked keychain does not replace the key the browsers subscribed with.
func TestPushKeyLocked(t *testing.T) {
	keys := vaulttest.Use(t)
	s, st, _, _ := pushServer(t)
	if _, err := s.pushKey(st); err != nil {
		t.Fatal(err)
	}
	saved, _, _ := st.Setting(store.SettingPushKey)

	s.push.key = nil
	keys.Err = errors.New("keychain locked")
	keys.Restart()
	if _, err := s.pushKey(st); !errors.Is(err, keys.Err) {
		t.Errorf("push key: %v", err)
	}
	if now, _, _ := st.Setting(store.SettingPushKey); now != saved {
		t.Error("the push key changed")
	}
}
