package mail

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/emersion/go-sasl"
	"github.com/emersion/go-smtp"
)

// Settings are what the server needs of the configuration.
type Settings struct {
	Enabled bool
	Addr    string // host:port it listens on
	// IMAPAddr is the host:port of the IMAP server, "" when it is off
	IMAPAddr string
	MaxBytes int64
	Dir      string // MAIL_DIR, resolved
	// CertFile and KeyFile are the certificate of Domain, offered with
	// STARTTLS when both exist
	CertFile, KeyFile string
}

// Load returns the settings of c: mailDir is MAIL_DIR resolved, certsDir
// the directory of the mkcert certificates of the hosts.
func Load(c Getter, mailDir, certsDir string) Settings {
	s := Settings{
		Enabled: Enabled(c), Addr: Addr(c), MaxBytes: MaxBytes(c), Dir: mailDir,
		CertFile: filepath.Join(certsDir, Domain+".pem"), KeyFile: filepath.Join(certsDir, Domain+"-key.pem"),
	}
	if IMAPEnabled(c) {
		s.IMAPAddr = IMAPAddr(c)
	}
	return s
}

// tlsConfig returns the STARTTLS configuration, nil when the certificate
// of Domain is missing.
func (s Settings) tlsConfig() *tls.Config {
	if s.CertFile == "" || s.KeyFile == "" {
		return nil
	}
	if _, err := os.Stat(s.CertFile); err != nil {
		return nil
	}
	cert, err := tls.LoadX509KeyPair(s.CertFile, s.KeyFile)
	if err != nil {
		return nil
	}
	return &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}}
}

// Serve runs the SMTP server of settings until ctx is done, keeping each
// message in st and calling saved (may be nil) once it is.
func Serve(ctx context.Context, st *Store, settings Settings, saved func(Summary), logw io.Writer) error {
	ln, err := net.Listen("tcp", settings.Addr)
	if err != nil {
		return err
	}
	return serveListener(ctx, ln, st, settings, saved, logw, nil)
}

// serveListener is Serve on a listener of settings.Addr, closed when done,
// reporting its activity to j (may be nil).
func serveListener(ctx context.Context, ln net.Listener, st *Store, settings Settings, saved func(Summary),
	logw io.Writer, j *Journal) error {
	srv := smtp.NewServer(&backend{store: st, saved: saved, journal: j})
	srv.Domain = Domain
	srv.MaxMessageBytes = settings.MaxBytes
	srv.MaxRecipients = 500
	srv.AllowInsecureAuth = true // a local server for tests: any credentials, in clear text too
	srv.ReadTimeout = 2 * time.Minute
	srv.WriteTimeout = 2 * time.Minute
	srv.EnableSMTPUTF8 = true
	srv.TLSConfig = settings.tlsConfig()
	if logw != nil || j != nil {
		srv.ErrorLog = logger{logw, j}
	}
	errs := make(chan error, 1)
	go func() { errs <- srv.Serve(ln) }()
	select {
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
		return nil
	case err := <-errs:
		if errors.Is(err, smtp.ErrServerClosed) {
			return nil
		}
		return err
	}
}

// logger writes the errors of the server to the error output and the
// journal, both optional.
type logger struct {
	w io.Writer
	j *Journal
}

func (l logger) Printf(format string, v ...any) {
	if l.w != nil {
		_, _ = fmt.Fprintf(l.w, time.Now().Format("2006-01-02T15:04:05")+" smtp: "+format+"\n", v...)
	}
	l.j.Printf("smtp: error: "+format, v...)
}

func (l logger) Println(v ...any) {
	l.Printf("%s", strings.TrimSuffix(fmt.Sprintln(v...), "\n"))
}

type backend struct {
	store   *Store
	saved   func(Summary)
	journal *Journal
}

func (b *backend) NewSession(c *smtp.Conn) (smtp.Session, error) {
	s := &session{backend: b, conn: c}
	b.journal.Printf("smtp: connection from %s", s.remote())
	return s, nil
}

// session accepts every sender and recipient: no message leaves the
// machine, each one is kept.
type session struct {
	*backend
	conn       *smtp.Conn
	from       string
	recipients []string
	user       string
}

func (s *session) AuthMechanisms() []string { return []string{sasl.Plain, sasl.Login} }

// Auth accepts any user and password: applications configured with
// credentials send as they would to a real server.
func (s *session) Auth(mech string) (sasl.Server, error) {
	switch mech {
	case sasl.Plain:
		return sasl.NewPlainServer(func(identity, username, _ string) error {
			s.authenticated(username)
			return nil
		}), nil
	case sasl.Login:
		return &loginServer{done: s.authenticated}, nil
	}
	return nil, smtp.ErrAuthUnknownMechanism
}

func (s *session) Mail(from string, _ *smtp.MailOptions) error {
	s.from = from
	return nil
}

func (s *session) Rcpt(to string, _ *smtp.RcptOptions) error {
	if _, _, ok := strings.Cut(to, "@"); !ok {
		s.journal.Printf("smtp: %s: recipient %s refused", s.remote(), to)
		return &smtp.SMTPError{Code: 553, EnhancedCode: smtp.EnhancedCode{5, 1, 3}, Message: "Invalid recipient address"}
	}
	s.recipients = append(s.recipients, to)
	return nil
}

func (s *session) Data(r io.Reader) error {
	body, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	_, isTLS := s.conn.TLSConnectionState()
	env := Envelope{
		MailFrom: s.from, Recipients: s.recipients, Helo: s.conn.Hostname(), AuthUser: s.user, TLS: isTLS,
		ReceivedAt: time.Now(),
	}
	if addr := s.conn.Conn().RemoteAddr(); addr != nil {
		env.Remote = addr.String()
	}
	sum, err := s.store.Save(withTrace(body, env), env)
	if err != nil {
		s.journal.Printf("smtp: %s: message from %s not kept: %v", s.remote(), s.from, err)
		return &smtp.SMTPError{Code: 451, EnhancedCode: smtp.EnhancedCode{4, 3, 0}, Message: "Message not kept: " + err.Error()}
	}
	s.journal.Printf("smtp: %s: message from <%s> to %s kept (%d bytes)", s.remote(), s.from,
		strings.Join(s.recipients, ", "), len(body))
	if s.saved != nil {
		s.saved(sum)
	}
	return nil
}

// authenticated records the user a client logged in as.
func (s *session) authenticated(username string) {
	s.user = username
	s.journal.Printf("smtp: %s: authenticated as %s", s.remote(), username)
}

// remote is the address of the client.
func (s *session) remote() string {
	if addr := s.conn.Conn().RemoteAddr(); addr != nil {
		return addr.String()
	}
	return "?"
}

func (s *session) Reset() {
	s.from, s.recipients = "", nil
}

func (s *session) Logout() error { return nil }

// withTrace adds the Return-Path and Received fields a server adds to a
// message it delivers.
func withTrace(body []byte, env Envelope) []byte {
	with := "ESMTP"
	if env.TLS {
		with += "S"
	}
	if env.AuthUser != "" {
		with += "A"
	}
	host := env.Remote
	if h, _, err := net.SplitHostPort(env.Remote); err == nil {
		host = h
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "Return-Path: <%s>\r\n", env.MailFrom)
	fmt.Fprintf(&b, "Received: from %s ([%s])\r\n\tby %s (FrankenManager) with %s;\r\n\t%s\r\n",
		orDefault(env.Helo, "unknown"), host, Domain, with, env.ReceivedAt.Format(time.RFC1123Z))
	b.Write(body)
	return b.Bytes()
}

// loginServer is the LOGIN mechanism, which go-sasl only has as a client:
// asks the user name, then the password, and accepts them.
type loginServer struct {
	step     int
	username string
	done     func(username string)
}

func (l *loginServer) Next(response []byte) ([]byte, bool, error) {
	switch l.step {
	case 0:
		l.step = 1
		if response != nil {
			// The user name came with AUTH LOGIN
			l.username = string(response)
			l.step = 2
			return []byte("Password:"), false, nil
		}
		return []byte("Username:"), false, nil
	case 1:
		l.username = string(response)
		l.step = 2
		return []byte("Password:"), false, nil
	default:
		l.done(l.username)
		return nil, true, nil
	}
}
