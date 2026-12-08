// Package mail is the optional local mail server: an SMTP server the
// daemon runs in its own process (no container), which keeps every message
// it receives and relays none, and the mailboxes the dashboard shows them
// in.
//
// Off by default: MAIL_ENABLED=true turns it on. Applications send to
// smtp.frankenmanager.test:MAIL_SMTP_PORT (or 127.0.0.1), with or without
// authentication (any user and password are accepted) and STARTTLS when the
// certificate of the host exists. Each message is kept as an .eml file of
// MAIL_DIR, indexed in MAIL_DIR/mail.sqlite.
package mail

import (
	"net"
	"strconv"
	"strings"
)

const (
	// Domain is the host of the SMTP server, on this machine and, with the
	// LAN DNS server, on the local network.
	Domain = "smtp.frankenmanager.test"

	EnabledKey  = "MAIL_ENABLED"
	PortKey     = "MAIL_SMTP_PORT"
	ListenIPKey = "MAIL_LISTEN_IP"
	DirKey      = "MAIL_DIR"
	MaxSizeKey  = "MAIL_MAX_SIZE"

	DefaultPort     = "1025"
	DefaultListenIP = "127.0.0.1"
	DefaultDir      = "./mail"
	// DefaultMaxSize is the largest message accepted, in megabytes,
	// attachments included.
	DefaultMaxSize = "25"
)

// Getter reads the configuration.
type Getter interface {
	Get(key string) string
}

// Enabled reports whether MAIL_ENABLED is "true" (trimmed, any case).
func Enabled(c Getter) bool {
	return strings.EqualFold(strings.TrimSpace(c.Get(EnabledKey)), "true")
}

// Port returns MAIL_SMTP_PORT, DefaultPort when empty.
func Port(c Getter) string { return valueOr(c, PortKey, DefaultPort) }

// ListenIP returns MAIL_LISTEN_IP, DefaultListenIP when empty.
func ListenIP(c Getter) string { return valueOr(c, ListenIPKey, DefaultListenIP) }

// MaxSizeMB returns MAIL_MAX_SIZE in megabytes, the default when empty or
// invalid.
func MaxSizeMB(c Getter) int {
	if n, err := strconv.Atoi(valueOr(c, MaxSizeKey, DefaultMaxSize)); err == nil && n > 0 {
		return n
	}
	n, _ := strconv.Atoi(DefaultMaxSize)
	return n
}

// MaxBytes is MaxSizeMB in bytes.
func MaxBytes(c Getter) int64 { return int64(MaxSizeMB(c)) << 20 }

// Domains returns the host of the SMTP server when it is on, none
// otherwise: the hosts entry, certificate and DNS record it needs.
func Domains(c Getter) []string {
	if Enabled(c) {
		return []string{Domain}
	}
	return nil
}

// Addr is the address the server listens on.
func Addr(c Getter) string { return net.JoinHostPort(ListenIP(c), Port(c)) }

// DialAddr is the address the daemon reaches its own server at: the
// loopback when the server listens on every interface.
func DialAddr(c Getter) string {
	ip := ListenIP(c)
	if ip == "0.0.0.0" || ip == "::" {
		ip = "127.0.0.1"
	}
	return net.JoinHostPort(ip, Port(c))
}

// ValidateMaxSize checks a MAIL_MAX_SIZE value: a whole number of
// megabytes, 1 to 1024.
func ValidateMaxSize(v string) error {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n < 1 || n > 1024 {
		return errMaxSize
	}
	return nil
}

func valueOr(c Getter, key, def string) string {
	if v := strings.TrimSpace(c.Get(key)); v != "" {
		return v
	}
	return def
}
