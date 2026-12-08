package mail

import (
	"bytes"
	"encoding/base64"
	"html"
	"io"
	"mime"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	gomessage "github.com/emersion/go-message"
	_ "github.com/emersion/go-message/charset" // decodes the text of every charset, not only UTF-8 and ASCII
	gomail "github.com/emersion/go-message/mail"
)

// Header is a header field of a message, its value decoded.
type Header struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// File is an attachment of a message, or an inline part that is not its
// text (an image of the HTML).
type File struct {
	Index       int    `json:"index"`
	Filename    string `json:"filename"`
	ContentType string `json:"content_type"`
	Size        int64  `json:"size"`
	Inline      bool   `json:"inline"`
	ContentID   string `json:"content_id,omitempty"`
}

// EnvelopeInfo is what the SMTP session told of a message.
type EnvelopeInfo struct {
	Remote   string `json:"remote"`
	Helo     string `json:"helo"`
	AuthUser string `json:"auth_user"`
	TLS      bool   `json:"tls"`
}

// Detail is a message as the reader shows it.
type Detail struct {
	Summary
	Envelope  EnvelopeInfo `json:"envelope"`
	Date      *time.Time   `json:"date,omitempty"`
	MessageID string       `json:"message_id"`
	FromList  []Address    `json:"from_list"`
	ToList    []Address    `json:"to_list"`
	CcList    []Address    `json:"cc_list"`
	// BccList are the recipients of the envelope named by no To or Cc
	BccList []Address `json:"bcc_list"`
	ReplyTo []Address `json:"reply_to"`
	Headers []Header  `json:"headers"`
	Text    string    `json:"text"`
	// HTML has its cid: images inlined as data: URIs
	HTML  string `json:"html"`
	Files []File `json:"files"`
}

// maxInlineImage is the largest image of the HTML inlined as a data: URI.
const maxInlineImage = 5 << 20

// part is a leaf of a message.
type part struct {
	header gomessage.Header
	body   []byte
}

// leaves reads the leaves of a message, depth first. A broken part ends
// the walk: what was read is kept.
func leaves(raw []byte) (gomessage.Header, []part) {
	// An unknown charset or encoding still returns the entity
	e, _ := gomessage.Read(bytes.NewReader(raw))
	if e == nil {
		return gomessage.Header{}, nil
	}
	var out []part
	var walk func(e *gomessage.Entity, depth int)
	walk = func(e *gomessage.Entity, depth int) {
		if mr := e.MultipartReader(); mr != nil && depth < 20 {
			for {
				p, err := mr.NextPart()
				if p == nil || err != nil && !gomessage.IsUnknownCharset(err) && !gomessage.IsUnknownEncoding(err) {
					return
				}
				walk(p, depth+1)
			}
		}
		body, _ := io.ReadAll(e.Body)
		out = append(out, part{header: e.Header, body: body})
	}
	walk(e, 0)
	return e.Header, out
}

// kind tells a leaf apart: "text", "html" or "file".
func kind(h gomessage.Header) (string, string) {
	ct, ctParams, _ := h.ContentType()
	disp, dParams, _ := h.ContentDisposition()
	name := dParams["filename"]
	if name == "" {
		name = ctParams["name"]
	}
	if ct == "" {
		ct = "text/plain"
	}
	if disp != "attachment" && name == "" {
		switch ct {
		case "text/plain":
			return "text", ""
		case "text/html":
			return "html", ""
		}
	}
	return "file", name
}

// files returns the files of the leaves, with the index Attachment takes.
func files(parts []part) ([]File, map[int]part) {
	var out []File
	byIndex := map[int]part{}
	for _, p := range parts {
		k, name := kind(p.header)
		if k != "file" {
			continue
		}
		ct, _, _ := p.header.ContentType()
		disp, _, _ := p.header.ContentDisposition()
		cid := strings.Trim(p.header.Get("Content-Id"), "<> ")
		if name == "" {
			name = defaultName(ct, len(out))
		}
		f := File{Index: len(out), Filename: name, ContentType: orDefault(ct, "application/octet-stream"),
			Size: int64(len(p.body)), Inline: disp == "inline" || disp == "" && cid != "", ContentID: cid}
		byIndex[f.Index] = p
		out = append(out, f)
	}
	return out, byIndex
}

func defaultName(ct string, i int) string {
	ext := ""
	if exts, _ := mime.ExtensionsByType(ct); len(exts) > 0 {
		ext = exts[0]
	}
	if ct == "message/rfc822" {
		ext = ".eml"
	}
	return "part-" + strconv.Itoa(i+1) + ext
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// texts returns the first text and HTML bodies of the leaves.
func texts(parts []part) (text, htmlBody string) {
	for _, p := range parts {
		switch k, _ := kind(p.header); {
		case k == "text" && text == "":
			text = toUTF8(p.body)
		case k == "html" && htmlBody == "":
			htmlBody = toUTF8(p.body)
		}
	}
	return text, htmlBody
}

// toUTF8 keeps valid UTF-8 (go-message decoded the charset), replacing
// what is not.
func toUTF8(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	return strings.ToValidUTF8(string(b), "�")
}

// summaryParts is what the index keeps of a message.
type summaryParts struct {
	from        Address
	to, cc      string
	subject     string
	snippet     string
	attachments int
	hasHTML     bool
}

// parseSummary reads what the index keeps of raw.
func parseSummary(raw []byte) summaryParts {
	h, parts := leaves(raw)
	mh := gomail.Header{Header: h}
	var p summaryParts
	if from, _ := mh.AddressList("From"); len(from) > 0 {
		p.from = Address{Name: from[0].Name, Address: from[0].Address}
	}
	p.to = addressText(mh, "To")
	p.cc = addressText(mh, "Cc")
	p.subject, _ = mh.Subject()
	text, htmlBody := texts(parts)
	p.hasHTML = htmlBody != ""
	if text == "" {
		text = stripHTML(htmlBody)
	}
	p.snippet = snippet(text, 200)
	f, _ := files(parts)
	for _, x := range f {
		// The images of the HTML are not attachments to the reader
		if !x.Inline || !strings.HasPrefix(x.ContentType, "image/") {
			p.attachments++
		}
	}
	return p
}

// addressText is an address header as a line of "Name <address>", the
// raw value when it does not parse.
func addressText(h gomail.Header, key string) string {
	list, err := h.AddressList(key)
	if err != nil {
		v, _ := h.Text(key)
		return v
	}
	out := make([]string, len(list))
	for i, a := range list {
		if a.Name != "" {
			out[i] = a.Name + " <" + a.Address + ">"
		} else {
			out[i] = a.Address
		}
	}
	return strings.Join(out, ", ")
}

func addresses(h gomail.Header, key string) []Address {
	list, _ := h.AddressList(key)
	out := make([]Address, 0, len(list))
	for _, a := range list {
		out = append(out, Address{Name: a.Name, Address: a.Address})
	}
	return out
}

var (
	reDropBlocks = regexp.MustCompile(`(?is)<(style|script|head|title)\b.*?</(style|script|head|title)\s*>`)
	reBreaks     = regexp.MustCompile(`(?i)<(br|/p|/div|/tr|/h[1-6]|/li)\b[^>]*>`)
	reTags       = regexp.MustCompile(`(?s)<[^>]*>`)
	reSpaces     = regexp.MustCompile(`[ \t\r\f\v]+`)
	reLines      = regexp.MustCompile(`\n\s*\n\s*\n+`)
)

// stripHTML is the text of an HTML body, for the snippets.
func stripHTML(s string) string {
	s = reDropBlocks.ReplaceAllString(s, "")
	s = reBreaks.ReplaceAllString(s, "\n")
	s = reTags.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = reSpaces.ReplaceAllString(s, " ")
	return strings.TrimSpace(reLines.ReplaceAllString(s, "\n\n"))
}

// snippet is the start of text on one line, n runes at most.
func snippet(text string, n int) string {
	text = strings.Join(strings.Fields(text), " ")
	if utf8.RuneCountInString(text) <= n {
		return text
	}
	r := []rune(text)
	return strings.TrimSpace(string(r[:n])) + "…"
}

// Get returns a message as the reader shows it.
func (s *Store) Get(id string) (Detail, error) {
	m, err := s.meta(id)
	if err != nil {
		return Detail{}, err
	}
	raw, err := s.Raw(id)
	if err != nil {
		return Detail{}, err
	}
	h, parts := leaves(raw)
	mh := gomail.Header{Header: h}
	d := Detail{
		Summary:  m.Summary,
		Envelope: EnvelopeInfo{Remote: m.Remote, Helo: m.Helo, AuthUser: m.AuthUser, TLS: m.TLS},
		FromList: addresses(mh, "From"), ToList: addresses(mh, "To"), CcList: addresses(mh, "Cc"),
		ReplyTo: addresses(mh, "Reply-To"), BccList: []Address{}, Headers: []Header{},
	}
	if t, err := mh.Date(); err == nil && !t.IsZero() {
		d.Date = &t
	}
	d.MessageID, _ = mh.MessageID()
	fields := h.Fields()
	for fields.Next() {
		v, err := fields.Text()
		if err != nil {
			v = fields.Value()
		}
		d.Headers = append(d.Headers, Header{Name: fields.Key(), Value: v})
	}
	named := map[string]bool{}
	for _, a := range slices.Concat(d.ToList, d.CcList) {
		named[strings.ToLower(a.Address)] = true
	}
	for _, r := range m.Summary.Recipients {
		if !named[r] {
			d.BccList = append(d.BccList, Address{Address: r})
		}
	}
	d.Text, d.HTML = texts(parts)
	var byIndex map[int]part
	d.Files, byIndex = files(parts)
	if d.Files == nil {
		d.Files = []File{}
	}
	if d.HTML != "" {
		d.HTML = inlineImages(d.HTML, d.Files, byIndex)
	}
	return d, nil
}

// inlineImages replaces the cid: references of the HTML by data: URIs:
// the reader shows the HTML in a frame that loads nothing from the API.
func inlineImages(body string, list []File, byIndex map[int]part) string {
	for _, f := range list {
		if f.ContentID == "" || f.Size > maxInlineImage {
			continue
		}
		uri := "data:" + f.ContentType + ";base64," + base64.StdEncoding.EncodeToString(byIndex[f.Index].body)
		body = replaceFold(body, "cid:"+f.ContentID, uri)
	}
	return body
}

// replaceFold replaces old in s regardless of case.
func replaceFold(s, old, repl string) string {
	lower, target := strings.ToLower(s), strings.ToLower(old)
	if target == "" || !strings.Contains(lower, target) {
		return s
	}
	var b strings.Builder
	for {
		i := strings.Index(lower, target)
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:i])
		b.WriteString(repl)
		s, lower = s[i+len(old):], lower[i+len(old):]
	}
}

// Attachment returns a file of a message, by its index in Detail.Files.
func (s *Store) Attachment(id string, index int) (File, []byte, error) {
	raw, err := s.Raw(id)
	if err != nil {
		return File{}, nil, err
	}
	_, parts := leaves(raw)
	list, byIndex := files(parts)
	if index < 0 || index >= len(list) {
		return File{}, nil, ErrNotFound
	}
	return list[index], byIndex[index].body, nil
}
