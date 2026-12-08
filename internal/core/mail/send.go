package mail

import (
	"bytes"
	"context"
	"io"
	"mime"
	"net"
	"path/filepath"
	"strings"
	"time"

	gomail "github.com/emersion/go-message/mail"
	"github.com/emersion/go-smtp"

	"github.com/leobsst/frankenmanager/internal/i18n"
)

// OutFile is an attachment of a message to send.
type OutFile struct {
	Filename    string
	ContentType string
	Data        []byte
}

// Outgoing is a message written in the dashboard.
type Outgoing struct {
	From         Address
	To, Cc, Bcc  []Address
	ReplyTo      []Address
	Subject      string
	Text, HTML   string
	Files        []OutFile
	InReplyTo    string
	ExtraHeaders []Header
}

// Recipients are the addresses the message goes to, Bcc included.
func (o Outgoing) Recipients() []string {
	var out []string
	for _, a := range append(append(append([]Address{}, o.To...), o.Cc...), o.Bcc...) {
		out = append(out, a.Address)
	}
	return out
}

// Validate checks the addresses of o.
func (o Outgoing) Validate() error {
	if _, err := NormalizeAddress(o.From.Address, false); err != nil {
		return err
	}
	if len(o.To)+len(o.Cc)+len(o.Bcc) == 0 {
		return i18n.NewError("Add at least one recipient.")
	}
	for _, a := range append(append(append(append([]Address{}, o.To...), o.Cc...), o.Bcc...), o.ReplyTo...) {
		if _, err := NormalizeAddress(a.Address, false); err != nil {
			return err
		}
	}
	return nil
}

func toList(list []Address) []*gomail.Address {
	out := make([]*gomail.Address, len(list))
	for i, a := range list {
		out[i] = &gomail.Address{Name: a.Name, Address: a.Address}
	}
	return out
}

// Build writes o as a MIME message: its text and HTML as alternatives, and
// its files as attachments.
func Build(o Outgoing, now time.Time) ([]byte, error) {
	var h gomail.Header
	h.SetDate(now)
	h.SetAddressList("From", toList([]Address{o.From}))
	if len(o.To) > 0 {
		h.SetAddressList("To", toList(o.To))
	}
	if len(o.Cc) > 0 {
		h.SetAddressList("Cc", toList(o.Cc))
	}
	if len(o.ReplyTo) > 0 {
		h.SetAddressList("Reply-To", toList(o.ReplyTo))
	}
	h.SetSubject(o.Subject)
	if err := h.GenerateMessageIDWithHostname("frankenmanager.test"); err != nil {
		return nil, err
	}
	if o.InReplyTo != "" {
		h.SetMsgIDList("In-Reply-To", []string{strings.Trim(o.InReplyTo, "<> ")})
	}
	h.Set("X-Mailer", "FrankenManager")
	for _, x := range o.ExtraHeaders {
		h.Set(x.Name, x.Value)
	}

	var buf bytes.Buffer
	if len(o.Files) == 0 {
		if o.HTML == "" || o.Text == "" {
			// A single body: no multipart
			ct, body := "text/plain", o.Text
			if o.HTML != "" {
				ct, body = "text/html", o.HTML
			}
			h.SetContentType(ct, map[string]string{"charset": "utf-8"})
			w, err := gomail.CreateSingleInlineWriter(&buf, h)
			if err != nil {
				return nil, err
			}
			if _, err := io.WriteString(w, body); err != nil {
				return nil, err
			}
			return buf.Bytes(), w.Close()
		}
		w, err := gomail.CreateInlineWriter(&buf, h)
		if err != nil {
			return nil, err
		}
		if err := writeBodies(w, o); err != nil {
			return nil, err
		}
		return buf.Bytes(), w.Close()
	}

	mw, err := gomail.CreateWriter(&buf, h)
	if err != nil {
		return nil, err
	}
	iw, err := mw.CreateInline()
	if err != nil {
		return nil, err
	}
	if err := writeBodies(iw, o); err != nil {
		return nil, err
	}
	if err := iw.Close(); err != nil {
		return nil, err
	}
	for _, f := range o.Files {
		var ah gomail.AttachmentHeader
		ct := f.ContentType
		if ct == "" {
			ct = mime.TypeByExtension(filepath.Ext(f.Filename))
		}
		if ct == "" {
			ct = "application/octet-stream"
		}
		ah.SetContentType(ct, nil)
		ah.SetFilename(f.Filename)
		w, err := mw.CreateAttachment(ah)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(f.Data); err != nil {
			return nil, err
		}
		if err := w.Close(); err != nil {
			return nil, err
		}
	}
	return buf.Bytes(), mw.Close()
}

// writeBodies writes the text then the HTML of o (the last alternative is
// the preferred one), each when not empty; an empty text when both are.
func writeBodies(w *gomail.InlineWriter, o Outgoing) error {
	var parts [][2]string
	if o.Text != "" || o.HTML == "" {
		parts = append(parts, [2]string{"text/plain", o.Text})
	}
	if o.HTML != "" {
		parts = append(parts, [2]string{"text/html", o.HTML})
	}
	for _, p := range parts {
		var ih gomail.InlineHeader
		ih.SetContentType(p[0], map[string]string{"charset": "utf-8"})
		pw, err := w.CreatePart(ih)
		if err != nil {
			return err
		}
		if _, err := io.WriteString(pw, p[1]); err != nil {
			return err
		}
		if err := pw.Close(); err != nil {
			return err
		}
	}
	return nil
}

// Deliver sends raw from from to recipients through the SMTP server at
// addr, as an application would.
func Deliver(ctx context.Context, addr, from string, recipients []string, raw []byte) error {
	d := net.Dialer{Timeout: 10 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return i18n.Errorf("The mail server does not answer at %s: %w", addr, err)
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	} else {
		_ = conn.SetDeadline(time.Now().Add(2 * time.Minute))
	}
	c := smtp.NewClient(conn)
	defer func() { _ = c.Close() }()
	if err := c.Hello("frankenmanager.test"); err != nil {
		return err
	}
	if err := c.SendMail(from, recipients, bytes.NewReader(raw)); err != nil {
		return err
	}
	return c.Quit()
}

// WithoutTrace removes the Return-Path and Received fields the server put
// at the top of a message it kept, before it goes through it again.
func WithoutTrace(raw []byte) []byte {
	for {
		var name string
		switch {
		case hasFieldPrefix(raw, "Return-Path:"):
			name = "Return-Path:"
		case hasFieldPrefix(raw, "Received:"):
			name = "Received:"
		}
		if name == "" {
			return raw
		}
		// The field and its folded lines
		i := 0
		for {
			nl := bytes.IndexByte(raw[i:], '\n')
			if nl < 0 {
				return raw
			}
			i += nl + 1
			if i >= len(raw) || (raw[i] != ' ' && raw[i] != '\t') {
				break
			}
		}
		raw = raw[i:]
		// Only the first Return-Path and Received: those of this server
		if name == "Received:" {
			return raw
		}
	}
}

func hasFieldPrefix(raw []byte, name string) bool {
	return len(raw) >= len(name) && strings.EqualFold(string(raw[:len(name)]), name)
}
