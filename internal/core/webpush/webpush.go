// Package webpush sends Web Push notifications (RFC 8030) to the browsers
// subscribed to a daemon, with the standard library only: the payload is
// encrypted for the subscription (RFC 8291, aes128gcm of RFC 8188) and the
// request signed with the daemon's VAPID key (RFC 8292).
//
// The push service of a subscription is chosen by the browser; the daemon
// only posts to the known ones (AllowedEndpoint), never to an address a
// client could choose.
package webpush

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Subscription is what PushManager.subscribe gives a browser: the endpoint
// of its push service and the keys of its PushSubscription (base64url).
type Subscription struct {
	Endpoint string `json:"endpoint"`
	P256dh   string `json:"p256dh"`
	Auth     string `json:"auth"`
}

// ErrGone is returned when the push service no longer knows the
// subscription (404, 410): the browser unsubscribed, it is to be forgotten.
var ErrGone = errors.New("push subscription expired or unsubscribed")

// pushHosts are the push services of the browsers, by host suffix: Chrome
// and the Chromium browsers (FCM), Firefox, Safari (macOS, iOS 16.4+ home
// screen apps) and Edge (WNS).
var pushHosts = []string{
	"fcm.googleapis.com",
	"android.googleapis.com",
	"push.services.mozilla.com",
	"push.apple.com",
	"notify.windows.com",
}

// AllowedEndpoint reports whether endpoint is an HTTPS address of a known
// push service, on its default port.
func AllowedEndpoint(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, h := range pushHosts {
		if host == h || strings.HasSuffix(host, "."+h) {
			return true
		}
	}
	return false
}

// Valid checks the subscription: an allowed endpoint, a P-256 public key
// and a 16-byte authentication secret.
func (s Subscription) Valid() error {
	if !AllowedEndpoint(s.Endpoint) {
		return errors.New("unknown push service")
	}
	if _, err := ecdh.P256().NewPublicKey(decode(s.P256dh)); err != nil {
		return errors.New("invalid p256dh key")
	}
	if len(decode(s.Auth)) != 16 {
		return errors.New("invalid auth secret")
	}
	return nil
}

// decode reads base64url, padded or not (browsers give it unpadded); nil
// when it is not.
func decode(s string) []byte {
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
	if err != nil {
		return nil
	}
	return b
}

// --- VAPID -------------------------------------------------------------------

// Key is the VAPID key of a daemon: the browsers subscribe with its public
// half (applicationServerKey), which the push service then requires.
type Key struct {
	priv *ecdsa.PrivateKey
}

// NewKey generates a VAPID key.
func NewKey() (*Key, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	return &Key{priv: priv}, nil
}

// ParseKey reads a key written by Marshal.
func ParseKey(s string) (*Key, error) {
	der, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, err
	}
	k, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return nil, err
	}
	priv, ok := k.(*ecdsa.PrivateKey)
	if !ok || priv.Curve != elliptic.P256() {
		return nil, errors.New("not a P-256 key")
	}
	return &Key{priv: priv}, nil
}

// Marshal writes the private key (PKCS #8, base64), to keep it.
func (k *Key) Marshal() (string, error) {
	der, err := x509.MarshalPKCS8PrivateKey(k.priv)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(der), nil
}

// PublicKey is the public key, uncompressed point in base64url: the
// applicationServerKey of PushManager.subscribe.
func (k *Key) PublicKey() string {
	pub, err := k.priv.PublicKey.ECDH()
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(pub.Bytes())
}

// vapidTTL is the validity of a VAPID token (at most 24 hours).
const vapidTTL = 12 * time.Hour

// authorization is the Authorization header of a request to endpoint: a
// JWT (ES256) for the origin of the push service, with the public key.
func (k *Key) authorization(endpoint, subject string, now time.Time) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", err
	}
	enc := base64.RawURLEncoding
	header := enc.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`))
	claims, err := json.Marshal(map[string]any{
		"aud": u.Scheme + "://" + u.Host,
		"exp": now.Add(vapidTTL).Unix(),
		"sub": subject,
	})
	if err != nil {
		return "", err
	}
	signed := header + "." + enc.EncodeToString(claims)
	digest := sha256.Sum256([]byte(signed))
	r, s, err := ecdsa.Sign(rand.Reader, k.priv, digest[:])
	if err != nil {
		return "", err
	}
	// JWS: r and s as two 32-byte big-endian integers
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return "vapid t=" + signed + "." + enc.EncodeToString(sig) + ", k=" + k.PublicKey(), nil
}

// --- Encryption (RFC 8291) ---------------------------------------------------

// recordSize is the rs of the aes128gcm header: one record holds the
// whole payload.
const recordSize = 4096

// MaxPayload is the largest payload one record carries (4096 bytes less
// the 16-byte tag and the delimiter).
const MaxPayload = recordSize - 16 - 1

// encrypt encrypts payload for the subscription keys, with the ephemeral
// key asPriv and salt (random ones outside the tests).
func encrypt(payload, uaPublic, authSecret []byte, asPriv *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	if len(payload) > MaxPayload {
		return nil, errors.New("push payload too large")
	}
	uaPub, err := ecdh.P256().NewPublicKey(uaPublic)
	if err != nil {
		return nil, err
	}
	shared, err := asPriv.ECDH(uaPub)
	if err != nil {
		return nil, err
	}
	asPublic := asPriv.PublicKey().Bytes()
	keyInfo := "WebPush: info\x00" + string(uaPublic) + string(asPublic)
	ikm, err := hkdf.Key(sha256.New, shared, authSecret, keyInfo, 32)
	if err != nil {
		return nil, err
	}
	prk, err := hkdf.Extract(sha256.New, ikm, salt)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	// Header: salt, record size, key id (the ephemeral public key)
	out := make([]byte, 0, 16+4+1+len(asPublic)+len(payload)+1+gcm.Overhead())
	out = append(out, salt...)
	out = binary.BigEndian.AppendUint32(out, recordSize)
	out = append(out, byte(len(asPublic)))
	out = append(out, asPublic...)
	// The last (and only) record ends with the 0x02 delimiter, no padding
	plain := append(append([]byte{}, payload...), 0x02)
	return gcm.Seal(out, nonce, plain, nil), nil
}

// --- Sending -----------------------------------------------------------------

// Message is a notification to send.
type Message struct {
	Payload []byte
	// TTL is how long the push service keeps it for an offline browser
	TTL time.Duration
	// Topic replaces a message of the same topic not delivered yet
	// (at most 32 characters of the base64url alphabet)
	Topic string
}

// Sender posts the messages to the push services.
type Sender struct {
	Key *Key
	// Subject is the contact of the VAPID token (an https: or mailto: URL)
	Subject string
	Client  *http.Client
	Now     func() time.Time
}

const sendTimeout = 15 * time.Second

// Send encrypts msg for sub and posts it. ErrGone: the subscription is to
// be forgotten.
func (s *Sender) Send(ctx context.Context, sub Subscription, msg Message) error {
	if err := sub.Valid(); err != nil {
		return err
	}
	asPriv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return err
	}
	body, err := encrypt(msg.Payload, decode(sub.P256dh), decode(sub.Auth), asPriv, salt)
	if err != nil {
		return err
	}
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	auth, err := s.Key.authorization(sub.Endpoint, s.Subject, now())
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.Endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", strconv.Itoa(int(msg.TTL.Seconds())))
	req.Header.Set("Urgency", "normal")
	if msg.Topic != "" {
		req.Header.Set("Topic", msg.Topic)
	}
	client := s.Client
	if client == nil {
		client = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<16))
	switch {
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone:
		return ErrGone
	case res.StatusCode < 200 || res.StatusCode > 299:
		return fmt.Errorf("push service answered %s", res.Status)
	}
	return nil
}
