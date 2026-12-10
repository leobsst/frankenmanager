package daemon

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html"
	"io"
	"mime"
	"net/http"
	netmail "net/mail"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/leobsst/frankenmanager/internal/core/events"
	"github.com/leobsst/frankenmanager/internal/core/mail"
	"github.com/leobsst/frankenmanager/internal/i18n"
)

// MailServerState is the state of the mail server of the daemon.
type MailServerState struct {
	Enabled bool `json:"enabled"`
	Running bool `json:"running"`
	// Error tells why it does not serve while it waits to serve again
	Error string `json:"error,omitempty"`
}

// MailInfo is the mail server, its settings, totals and mailboxes.
type MailInfo struct {
	MailServerState
	Domain    string `json:"domain"`
	Port      int    `json:"port"`
	ListenIP  string `json:"listen_ip"`
	MaxSizeMB int    `json:"max_size_mb"`
	Dir       string `json:"dir"`
	TLS       bool   `json:"tls"`
	// IMAP tells whether the IMAP server is on (MAIL_IMAP_ENABLED), at
	// IMAPPort (MAIL_IMAP_PORT)
	IMAP      bool           `json:"imap"`
	IMAPPort  int            `json:"imap_port"`
	Counts    mail.Counts    `json:"counts"`
	Mailboxes []mail.Mailbox `json:"mailboxes"`
}

// openMail opens the messages of a workspace.
func openMail(ws *Workspace) (*mail.Store, error) {
	if ws.OpenMail == nil {
		return nil, errMailOff
	}
	return ws.OpenMail()
}

// errMailOff is the error of the actions that need the mail server.
var errMailOff = i18n.NewError("The mail server is off: turn it on first (service enable mail).")

func (s *Server) mailServerState(ctx context.Context, ws *Workspace) MailServerState {
	st := MailServerState{Enabled: mail.Enabled(ws.Env)}
	if ws.Stack.Mail != nil {
		st.Running = ws.Stack.Mail.Running(ctx)
	}
	if st.Running && s.MailError != nil {
		st.Error = s.MailError()
	}
	return st
}

// readMail runs fn on the messages, for the requests that only read.
func (s *Server) readMail(w http.ResponseWriter, fn func(ws *Workspace, st *mail.Store) (any, error)) {
	s.read(w, func(ws *Workspace) (any, error) {
		st, err := openMail(ws)
		if err != nil {
			return nil, err
		}
		defer func() { _ = st.Close() }()
		return fn(ws, st)
	})
}

// submitMail queues an operation on the messages.
func (s *Server) submitMail(w http.ResponseWriter, r *http.Request, kind string,
	fn func(ctx context.Context, ws *Workspace, st *mail.Store) (any, error)) {
	s.submit(w, r, kind, func(ctx context.Context, ws *Workspace) (any, error) {
		st, err := openMail(ws)
		if err != nil {
			return nil, err
		}
		defer func() { _ = st.Close() }()
		res, err := fn(ctx, ws, st)
		if err == nil {
			s.Bus.Publish("mail", map[string]string{"kind": kind})
		}
		return res, err
	})
}

// mailInfo returns the mail server, its totals and its mailboxes.
func (s *Server) mailInfo(w http.ResponseWriter, r *http.Request) {
	s.readMail(w, func(ws *Workspace, st *mail.Store) (any, error) {
		info := MailInfo{
			MailServerState: s.mailServerState(r.Context(), ws), Domain: mail.Domain,
			ListenIP: mail.ListenIP(ws.Env), MaxSizeMB: mail.MaxSizeMB(ws.Env), Dir: st.Dir(),
		}
		info.Port, _ = strconv.Atoi(mail.Port(ws.Env))
		info.IMAP = mail.IMAPEnabled(ws.Env)
		info.IMAPPort, _ = strconv.Atoi(mail.IMAPPort(ws.Env))
		_, err := os.Stat(mail.Load(ws.Env, st.Dir(), ws.Env.CertsDir(ws.Dir)).CertFile)
		info.TLS = err == nil
		var e error
		if info.Counts, e = st.Counts(); e != nil {
			return nil, e
		}
		if info.Mailboxes, e = st.Mailboxes(); e != nil {
			return nil, e
		}
		if info.Mailboxes == nil {
			info.Mailboxes = []mail.Mailbox{}
		}
		return info, nil
	})
}

// mailServer returns the state of the mail server.
func (s *Server) mailServer(w http.ResponseWriter, r *http.Request) {
	s.read(w, func(ws *Workspace) (any, error) { return s.mailServerState(r.Context(), ws), nil })
}

// applyMail serves when MAIL_ENABLED=true, stops otherwise, reading the
// MAIL_* settings again.
func (s *Server) applyMail(w http.ResponseWriter, r *http.Request) {
	s.submit(w, r, "mail.apply", func(ctx context.Context, ws *Workspace) (any, error) {
		if ws.Stack.Mail == nil {
			return MailServerState{Enabled: mail.Enabled(ws.Env)}, nil
		}
		if _, err := ws.Stack.Mail.Apply(ctx); err != nil {
			return nil, err
		}
		return s.mailServerState(ctx, ws), nil
	})
}

// --- Mailboxes ---------------------------------------------------------------

type mailboxRequest struct {
	Address string   `json:"address"`
	Name    string   `json:"name"`
	Aliases []string `json:"aliases"`
}

func (s *Server) saveMailbox(w http.ResponseWriter, r *http.Request, id int64) {
	var req mailboxRequest
	if !readJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Address) == "" {
		writeError(w, http.StatusBadRequest, i18n.Tf("Missing field '%s'.", "address"))
		return
	}
	kind := "mail.mailboxes.create"
	if id != 0 {
		kind = "mail.mailboxes.update"
	}
	s.submitMail(w, r, kind, func(_ context.Context, ws *Workspace, st *mail.Store) (any, error) {
		m, err := st.SaveMailbox(id, req.Address, req.Name, req.Aliases)
		if err != nil {
			return nil, err
		}
		if id == 0 {
			ws.Stack.Log.Success(i18n.Tf("Address %s created.", m.Address))
		} else {
			ws.Stack.Log.Success(i18n.Tf("Address %s saved.", m.Address))
		}
		return m, nil
	})
}

func (s *Server) createMailbox(w http.ResponseWriter, r *http.Request) { s.saveMailbox(w, r, 0) }

func (s *Server) updateMailbox(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, i18n.Tf("Invalid value '%s' for %s.", r.PathValue("id"), "id"))
		return
	}
	s.saveMailbox(w, r, id)
}

// deleteMailboxes deletes addresses: their messages stay.
func (s *Server) deleteMailboxes(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []int64 `json:"ids"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if len(req.IDs) == 0 {
		writeError(w, http.StatusBadRequest, i18n.Tf("Missing field '%s'.", "ids"))
		return
	}
	s.submitMail(w, r, "mail.mailboxes.delete", func(_ context.Context, ws *Workspace, st *mail.Store) (any, error) {
		n, err := st.DeleteMailboxes(req.IDs)
		if err == nil {
			ws.Stack.Log.Success(i18n.Tn(n, "Deleted %d address.", "Deleted %d addresses.", n))
		}
		return map[string]int{"deleted": n}, err
	})
}

// --- Messages ----------------------------------------------------------------

// mailQuery reads the folder, filters, order and page of a list.
func mailQuery(r *http.Request) (mail.Query, error) {
	v := r.URL.Query()
	q := mail.Query{Folder: v.Get("folder"), Search: v.Get("q"), From: v.Get("from"), To: v.Get("to"),
		Sort: v.Get("sort"), Asc: v.Get("order") == "asc"}
	invalid := func(key string) error { return i18n.Errorf("Invalid value '%s' for %s.", v.Get(key), key) }
	if x := v.Get("mailbox"); x != "" {
		id, err := strconv.ParseInt(x, 10, 64)
		if err != nil {
			return q, invalid("mailbox")
		}
		q.Mailbox = id
	}
	if q.Sort != "" {
		if _, ok := mail.Sorts[q.Sort]; !ok {
			return q, invalid("sort")
		}
	}
	for key, dst := range map[string]**bool{"attachments": &q.Attachments, "unread": &q.Unread} {
		switch v.Get(key) {
		case "":
		case "true", "false":
			b := v.Get(key) == "true"
			*dst = &b
		default:
			return q, invalid(key)
		}
	}
	for key, dst := range map[string]*time.Time{"since": &q.Since, "until": &q.Until} {
		if x := v.Get(key); x != "" {
			t, err := time.Parse(time.RFC3339, x)
			if err != nil {
				return q, invalid(key)
			}
			*dst = t
		}
	}
	for key, dst := range map[string]*int{"limit": &q.Limit, "offset": &q.Offset} {
		if x := v.Get(key); x != "" {
			n, err := strconv.Atoi(x)
			if err != nil || n < 0 {
				return q, invalid(key)
			}
			*dst = n
		}
	}
	return q, nil
}

// listMessages returns a page of messages, filtered and sorted.
func (s *Server) listMessages(w http.ResponseWriter, r *http.Request) {
	q, err := mailQuery(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.readMail(w, func(_ *Workspace, st *mail.Store) (any, error) { return st.List(q) })
}

// mailNotFound answers 404 for an unknown message, 500 otherwise.
func mailNotFound(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	if errors.Is(err, mail.ErrNotFound) {
		status = http.StatusNotFound
	}
	writeError(w, status, err.Error())
}

// withMail opens the messages for a handler that writes its own answer.
func (s *Server) withMail(w http.ResponseWriter, fn func(st *mail.Store)) {
	ws, err := s.Backend(events.NewLog(nil))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer func() { _ = ws.Close() }()
	st, err := openMail(ws)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer func() { _ = st.Close() }()
	fn(st)
}

// message returns a message as the reader shows it.
func (s *Server) message(w http.ResponseWriter, r *http.Request) {
	s.withMail(w, func(st *mail.Store) {
		d, err := st.Get(r.PathValue("id"))
		if err != nil {
			mailNotFound(w, err)
			return
		}
		writeJSON(w, http.StatusOK, d)
	})
}

// rawMessage sends the source of a message: as text, or as an .eml file
// with ?download=true.
func (s *Server) rawMessage(w http.ResponseWriter, r *http.Request) {
	s.withMail(w, func(st *mail.Store) {
		id := r.PathValue("id")
		raw, err := st.Raw(id)
		if err != nil {
			mailNotFound(w, err)
			return
		}
		if r.URL.Query().Get("download") == "true" {
			w.Header().Set("Content-Type", "message/rfc822")
			w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": id + ".eml"}))
		} else {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Length", strconv.Itoa(len(raw)))
		_, _ = w.Write(raw)
	})
}

// htmlMessage sends the HTML of a message as a page of its own, opened in
// a browser tab (or the browser of the mobile app). Served on the origin of
// the API, it runs nothing and reaches nothing: the CSP sandbox gives it an
// opaque origin without scripts or forms. Remote images, styles and fonts
// load unless ?remote=false; the page sends no Referer (its address carries
// the token).
func (s *Server) htmlMessage(w http.ResponseWriter, r *http.Request) {
	s.withMail(w, func(st *mail.Store) {
		d, err := st.Get(r.PathValue("id"))
		if err != nil {
			mailNotFound(w, err)
			return
		}
		if d.HTML == "" {
			writeError(w, http.StatusNotFound, i18n.T("This message has no HTML version."))
			return
		}
		remote := " https: http:"
		if r.URL.Query().Get("remote") == "false" {
			remote = ""
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "sandbox allow-popups allow-popups-to-escape-sandbox; default-src 'none'; "+
			"img-src data:"+remote+"; style-src 'unsafe-inline'"+remote+"; font-src data:"+remote+"; media-src data:"+remote+"; form-action 'none'")
		page := `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">` +
			`<meta name="referrer" content="no-referrer"><base target="_blank"><title>` + html.EscapeString(d.Subject) + `</title>` +
			`<style>html{color-scheme:light}body{margin:0;padding:12px;background:#fff}</style></head><body>` + d.HTML + `</body></html>`
		w.Header().Set("Content-Length", strconv.Itoa(len(page)))
		_, _ = io.WriteString(w, page)
	})
}

// attachment sends a file of a message: as an attachment, or to be shown
// with ?inline=true (images, PDF, text only: never HTML).
func (s *Server) attachment(w http.ResponseWriter, r *http.Request) {
	index, err := strconv.Atoi(r.PathValue("index"))
	if err != nil {
		writeError(w, http.StatusBadRequest, i18n.Tf("Invalid value '%s' for %s.", r.PathValue("index"), "index"))
		return
	}
	s.withMail(w, func(st *mail.Store) {
		f, data, err := st.Attachment(r.PathValue("id"), index)
		if err != nil {
			mailNotFound(w, err)
			return
		}
		ct := f.ContentType
		disposition := "attachment"
		if r.URL.Query().Get("inline") == "true" && viewable(ct) {
			disposition = "inline"
		} else if !viewable(ct) {
			ct = "application/octet-stream"
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": f.Filename}))
		w.Header().Set("X-Content-Type-Options", "nosniff")
		// A file shown in the browser runs nothing
		w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self' data:; style-src 'unsafe-inline'; sandbox")
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		_, _ = w.Write(data)
	})
}

// viewable reports whether a browser may show a file of this type: no
// type that can run code on the origin of the API.
func viewable(ct string) bool {
	ct = strings.ToLower(ct)
	switch {
	case ct == "image/svg+xml":
		return false
	case strings.HasPrefix(ct, "image/"), ct == "application/pdf", ct == "text/plain", ct == "text/csv":
		return true
	}
	return false
}

// setSeen marks messages read or unread.
func (s *Server) setSeen(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs  []string `json:"ids"`
		Seen bool     `json:"seen"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	s.readMail(w, func(_ *Workspace, st *mail.Store) (any, error) {
		n, err := st.SetSeen(req.IDs, req.Seen)
		if err == nil && n > 0 {
			s.Bus.Publish("mail", map[string]string{"kind": "mail.seen"})
		}
		return map[string]int{"changed": n}, err
	})
}

// deleteMessages deletes messages: by ID, or every one of a folder with
// all (its filters ignored).
func (s *Server) deleteMessages(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs     []string `json:"ids"`
		All     bool     `json:"all"`
		Folder  string   `json:"folder"`
		Mailbox int64    `json:"mailbox"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if len(req.IDs) == 0 && !req.All {
		writeError(w, http.StatusBadRequest, i18n.Tf("Missing field '%s'.", "ids"))
		return
	}
	s.submitMail(w, r, "mail.messages.delete", func(_ context.Context, ws *Workspace, st *mail.Store) (any, error) {
		ids := req.IDs
		if req.All {
			var err error
			if ids, err = st.IDs(mail.Query{Folder: req.Folder, Mailbox: req.Mailbox}); err != nil {
				return nil, err
			}
		}
		n, err := st.Delete(ids)
		if err == nil {
			ws.Stack.Log.Success(i18n.Tn(n, "Deleted %d message.", "Deleted %d messages.", n))
		}
		return map[string]int{"deleted": n}, err
	})
}

// mailAddr returns the address of the mail server once checked it serves.
func mailAddr(ctx context.Context, ws *Workspace) (string, error) {
	if !mail.Enabled(ws.Env) || ws.Stack.Mail == nil || !ws.Stack.Mail.Running(ctx) {
		return "", errMailOff
	}
	return mail.DialAddr(ws.Env), nil
}

// resendMessage sends a message again through the server: to its
// recipients, or to those of the request.
func (s *Server) resendMessage(w http.ResponseWriter, r *http.Request) {
	var req struct {
		To []string `json:"to"`
	}
	if r.ContentLength != 0 && !readJSON(w, r, &req) {
		return
	}
	id := r.PathValue("id")
	s.submitMail(w, r, "mail.messages.resend", func(ctx context.Context, ws *Workspace, st *mail.Store) (any, error) {
		addr, err := mailAddr(ctx, ws)
		if err != nil {
			return nil, err
		}
		d, err := st.Get(id)
		if err != nil {
			return nil, err
		}
		raw, err := st.Raw(id)
		if err != nil {
			return nil, err
		}
		to := d.Recipients
		if len(req.To) > 0 {
			to = nil
			for _, a := range req.To {
				p, err := parseAddress(a)
				if err != nil {
					return nil, err
				}
				to = append(to, p.Address)
			}
		}
		if err := mail.Deliver(ctx, addr, d.MailFrom, to, mail.WithoutTrace(raw)); err != nil {
			return nil, err
		}
		ws.Stack.Log.Success(i18n.Tf("Message sent again to %s.", strings.Join(to, ", ")))
		return map[string][]string{"recipients": to}, nil
	})
}

// parseAddress reads "Name <address>" or a bare address.
func parseAddress(v string) (mail.Address, error) {
	a, err := netmail.ParseAddress(strings.TrimSpace(v))
	if err != nil {
		return mail.Address{}, i18n.Errorf("Invalid address '%s'.", v)
	}
	if _, err := mail.NormalizeAddress(a.Address, false); err != nil {
		return mail.Address{}, err
	}
	return mail.Address{Name: a.Name, Address: a.Address}, nil
}

func parseAddresses(list []string) ([]mail.Address, error) {
	var out []mail.Address
	for _, v := range list {
		if strings.TrimSpace(v) == "" {
			continue
		}
		a, err := parseAddress(v)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, nil
}

type sendFile struct {
	Filename    string `json:"filename"`
	ContentType string `json:"content_type"`
	Data        string `json:"data"` // base64
}

type sendRequest struct {
	From      string     `json:"from"`
	To        []string   `json:"to"`
	Cc        []string   `json:"cc"`
	Bcc       []string   `json:"bcc"`
	ReplyTo   []string   `json:"reply_to"`
	Subject   string     `json:"subject"`
	Text      string     `json:"text"`
	HTML      string     `json:"html"`
	InReplyTo string     `json:"in_reply_to"`
	Files     []sendFile `json:"files"`
}

// outgoing checks a request to send and returns its message.
func (req sendRequest) outgoing() (mail.Outgoing, error) {
	from, err := parseAddress(req.From)
	if err != nil {
		return mail.Outgoing{}, err
	}
	o := mail.Outgoing{From: from, Subject: req.Subject, Text: req.Text, HTML: req.HTML, InReplyTo: req.InReplyTo}
	for _, l := range []struct {
		src []string
		dst *[]mail.Address
	}{{req.To, &o.To}, {req.Cc, &o.Cc}, {req.Bcc, &o.Bcc}, {req.ReplyTo, &o.ReplyTo}} {
		if *l.dst, err = parseAddresses(l.src); err != nil {
			return mail.Outgoing{}, err
		}
	}
	for _, f := range req.Files {
		data, err := base64.StdEncoding.DecodeString(f.Data)
		if err != nil {
			return mail.Outgoing{}, i18n.Errorf("Invalid attachment '%s'.", f.Filename)
		}
		name := strings.TrimSpace(f.Filename)
		if name == "" {
			name = "attachment"
		}
		o.Files = append(o.Files, mail.OutFile{Filename: name, ContentType: f.ContentType, Data: data})
	}
	return o, o.Validate()
}

// sendMessage writes a message and sends it through the server.
func (s *Server) sendMessage(w http.ResponseWriter, r *http.Request) {
	// The files in base64 (a third more) and the rest of the message
	ws, err := s.Backend(events.NewLog(nil))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	limit := mail.MaxBytes(ws.Env)*4/3 + 1<<20
	_ = ws.Close()
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	var req sendRequest
	if err = dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, i18n.Tf("Invalid request body: %v", err))
		return
	}
	o, err := req.outgoing()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.submitMail(w, r, "mail.send", func(ctx context.Context, ws *Workspace, _ *mail.Store) (any, error) {
		addr, err := mailAddr(ctx, ws)
		if err != nil {
			return nil, err
		}
		raw, err := mail.Build(o, time.Now())
		if err != nil {
			return nil, err
		}
		if max := mail.MaxBytes(ws.Env); int64(len(raw)) > max {
			return nil, i18n.Errorf("The message is larger than %d MB (MAIL_MAX_SIZE).", mail.MaxSizeMB(ws.Env))
		}
		to := o.Recipients()
		if err := mail.Deliver(ctx, addr, o.From.Address, to, raw); err != nil {
			return nil, err
		}
		ws.Stack.Log.Success(i18n.Tf("Message sent to %s.", strings.Join(to, ", ")))
		return map[string][]string{"recipients": to}, nil
	})
}
