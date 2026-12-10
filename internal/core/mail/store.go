package mail

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/mail"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure Go driver, registered as "sqlite"

	"github.com/leobsst/frankenmanager/internal/i18n"
)

// The errors of the store.
var (
	errMaxSize        = i18n.NewError("expected a number of megabytes, from 1 to 1024")
	ErrNotFound       = i18n.NewError("Message not found.")
	ErrMailboxMissing = i18n.NewError("Address not found.")
)

// IndexFile is the index of the messages, in MAIL_DIR.
const IndexFile = "mail.sqlite"

// messagesDir holds one <id>.eml file per message, in MAIL_DIR.
const messagesDir = "messages"

var schema = []string{
	`CREATE TABLE IF NOT EXISTS mailboxes (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		address TEXT NOT NULL UNIQUE COLLATE NOCASE,
		name TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS aliases (
		address TEXT PRIMARY KEY COLLATE NOCASE,
		mailbox_id INTEGER NOT NULL REFERENCES mailboxes(id) ON DELETE CASCADE
	)`,
	`CREATE TABLE IF NOT EXISTS messages (
		id TEXT PRIMARY KEY,
		received_at INTEGER NOT NULL,
		mail_from TEXT NOT NULL DEFAULT '' COLLATE NOCASE,
		from_addr TEXT NOT NULL DEFAULT '' COLLATE NOCASE,
		from_name TEXT NOT NULL DEFAULT '',
		to_list TEXT NOT NULL DEFAULT '',
		cc_list TEXT NOT NULL DEFAULT '',
		subject TEXT NOT NULL DEFAULT '',
		snippet TEXT NOT NULL DEFAULT '',
		size INTEGER NOT NULL DEFAULT 0,
		attachments INTEGER NOT NULL DEFAULT 0,
		has_html INTEGER NOT NULL DEFAULT 0,
		seen INTEGER NOT NULL DEFAULT 0,
		remote TEXT NOT NULL DEFAULT '',
		helo TEXT NOT NULL DEFAULT '',
		auth_user TEXT NOT NULL DEFAULT '',
		tls INTEGER NOT NULL DEFAULT 0
	)`,
	`CREATE INDEX IF NOT EXISTS messages_received ON messages(received_at)`,
	`CREATE TABLE IF NOT EXISTS recipients (
		message_id TEXT NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
		address TEXT NOT NULL COLLATE NOCASE,
		PRIMARY KEY (message_id, address)
	)`,
	`CREATE INDEX IF NOT EXISTS recipients_address ON recipients(address)`,
	// The UIDs of the IMAP server: in the order messages arrive, never given
	// twice (AUTOINCREMENT), as IMAP clients require
	`CREATE TABLE IF NOT EXISTS imap_uids (
		uid INTEGER PRIMARY KEY AUTOINCREMENT,
		message_id TEXT NOT NULL UNIQUE REFERENCES messages(id) ON DELETE CASCADE
	)`,
	`CREATE TABLE IF NOT EXISTS imap_state (
		key TEXT PRIMARY KEY,
		value INTEGER NOT NULL
	)`,
}

// Store is the index and the files of the messages of a MAIL_DIR.
type Store struct {
	db  *sql.DB
	dir string
}

// Open opens the store of dir, creating it when missing. Readable by the
// user only: the messages may hold anything an application sends.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, messagesDir), 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, IndexFile)
	// busy_timeout: the SMTP server of the daemon and the API write at once
	dsn := "file:" + filepath.ToSlash(path) + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, i18n.Errorf("open %s: %w", path, err)
	}
	db.SetMaxOpenConns(1)
	for _, stmt := range schema {
		if _, err := db.Exec(stmt); err != nil {
			_ = db.Close()
			return nil, i18n.Errorf("open %s: %w", path, err)
		}
	}
	for _, f := range []string{path, path + "-wal", path + "-shm"} {
		_ = os.Chmod(f, 0o600)
	}
	return &Store{db: db, dir: dir}, nil
}

// Close releases the index.
func (s *Store) Close() error { return s.db.Close() }

// Dir is the MAIL_DIR of the store.
func (s *Store) Dir() string { return s.dir }

// --- Mailboxes ---------------------------------------------------------------

// Mailbox is a local address and its aliases: the messages sent to any of
// them are its inbox, those sent from any of them its sent messages.
type Mailbox struct {
	ID      int64    `json:"id"`
	Address string   `json:"address"`
	Name    string   `json:"name"`
	Aliases []string `json:"aliases"`
	// Inbox, Unread and Sent count its messages
	Inbox  int `json:"inbox"`
	Unread int `json:"unread"`
	Sent   int `json:"sent"`
}

// patterns are the addresses of the mailbox, aliases included.
func (m Mailbox) patterns() []string { return append([]string{m.Address}, m.Aliases...) }

// NormalizeAddress checks an address of a mailbox or alias and returns it
// in lower case. An alias may be a whole domain: *@example.test.
func NormalizeAddress(addr string, wildcard bool) (string, error) {
	addr = strings.ToLower(strings.TrimSpace(addr))
	local, domain, ok := strings.Cut(addr, "@")
	if wildcard && ok && local == "*" && validDomain(domain) {
		return addr, nil
	}
	if !ok || local == "" || !validDomain(domain) {
		return "", i18n.Errorf("Invalid address '%s'.", addr)
	}
	if a, err := mail.ParseAddress(addr); err != nil || a.Address != addr {
		return "", i18n.Errorf("Invalid address '%s'.", addr)
	}
	return addr, nil
}

func validDomain(d string) bool {
	if d == "" || len(d) > 253 || strings.HasPrefix(d, ".") || strings.HasSuffix(d, ".") || strings.Contains(d, "..") {
		return false
	}
	for _, r := range d {
		if !isLowerAlnum(r) && r != '-' && r != '.' {
			return false
		}
	}
	return true
}

func isLowerAlnum(r rune) bool { return r >= 'a' && r <= 'z' || r >= '0' && r <= '9' }

// Mailboxes returns the mailboxes with their aliases and counts, by
// address.
func (s *Store) Mailboxes() ([]Mailbox, error) {
	rows, err := s.db.Query("SELECT id, address, name FROM mailboxes ORDER BY address")
	if err != nil {
		return nil, err
	}
	var out []Mailbox
	for rows.Next() {
		var m Mailbox
		if err := rows.Scan(&m.ID, &m.Address, &m.Name); err != nil {
			_ = rows.Close()
			return nil, err
		}
		m.Aliases = []string{}
		out = append(out, m)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	aliases, err := s.db.Query("SELECT address, mailbox_id FROM aliases ORDER BY address")
	if err != nil {
		return nil, err
	}
	for aliases.Next() {
		var addr string
		var id int64
		if err := aliases.Scan(&addr, &id); err != nil {
			_ = aliases.Close()
			return nil, err
		}
		if i := slices.IndexFunc(out, func(m Mailbox) bool { return m.ID == id }); i >= 0 {
			out[i].Aliases = append(out[i].Aliases, addr)
		}
	}
	_ = aliases.Close()
	if err := aliases.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		p := out[i].patterns()
		inbox, args := matchRecipients(p)
		if err := s.db.QueryRow("SELECT COUNT(*), COALESCE(SUM(1 - seen), 0) FROM messages m WHERE "+inbox, args...).
			Scan(&out[i].Inbox, &out[i].Unread); err != nil {
			return nil, err
		}
		sent, args := matchSender(p)
		if err := s.db.QueryRow("SELECT COUNT(*) FROM messages m WHERE "+sent, args...).Scan(&out[i].Sent); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// mailbox returns one mailbox, ErrMailboxMissing when unknown.
func (s *Store) mailbox(id int64) (Mailbox, error) {
	all, err := s.Mailboxes()
	if err != nil {
		return Mailbox{}, err
	}
	for _, m := range all {
		if m.ID == id {
			return m, nil
		}
	}
	return Mailbox{}, ErrMailboxMissing
}

// SaveMailbox creates (id 0) or replaces a mailbox. Its address and
// aliases must be taken by no other mailbox.
func (s *Store) SaveMailbox(id int64, address, name string, aliases []string) (Mailbox, error) {
	addr, err := NormalizeAddress(address, false)
	if err != nil {
		return Mailbox{}, err
	}
	var list []string
	for _, a := range aliases {
		if strings.TrimSpace(a) == "" {
			continue
		}
		n, err := NormalizeAddress(a, true)
		if err != nil {
			return Mailbox{}, err
		}
		if n != addr && !slices.Contains(list, n) {
			list = append(list, n)
		}
	}
	all, err := s.Mailboxes()
	if err != nil {
		return Mailbox{}, err
	}
	for _, m := range all {
		if m.ID == id {
			continue
		}
		for _, taken := range m.patterns() {
			if taken == addr || slices.Contains(list, taken) {
				return Mailbox{}, i18n.Errorf("The address '%s' is already used by %s.", taken, m.Address)
			}
		}
	}

	tx, err := s.db.Begin()
	if err != nil {
		return Mailbox{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if id == 0 {
		res, err := tx.Exec("INSERT INTO mailboxes (address, name, created_at) VALUES (?, ?, ?)",
			addr, strings.TrimSpace(name), time.Now().Unix())
		if err != nil {
			return Mailbox{}, err
		}
		if id, err = res.LastInsertId(); err != nil {
			return Mailbox{}, err
		}
	} else {
		res, err := tx.Exec("UPDATE mailboxes SET address = ?, name = ? WHERE id = ?", addr, strings.TrimSpace(name), id)
		if err != nil {
			return Mailbox{}, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return Mailbox{}, ErrMailboxMissing
		}
		if _, err := tx.Exec("DELETE FROM aliases WHERE mailbox_id = ?", id); err != nil {
			return Mailbox{}, err
		}
	}
	for _, a := range list {
		if _, err := tx.Exec("INSERT INTO aliases (address, mailbox_id) VALUES (?, ?)", a, id); err != nil {
			return Mailbox{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Mailbox{}, err
	}
	return s.mailbox(id)
}

// DeleteMailboxes deletes mailboxes and their aliases; their messages
// stay, unassigned when no other address receives them.
func (s *Store) DeleteMailboxes(ids []int64) (int, error) {
	n := 0
	for _, id := range ids {
		if _, err := s.db.Exec("DELETE FROM aliases WHERE mailbox_id = ?", id); err != nil {
			return n, err
		}
		res, err := s.db.Exec("DELETE FROM mailboxes WHERE id = ?", id)
		if err != nil {
			return n, err
		}
		c, _ := res.RowsAffected()
		n += int(c)
	}
	return n, nil
}

// allPatterns are the addresses of every mailbox.
func (s *Store) allPatterns() ([]string, error) {
	all, err := s.Mailboxes()
	if err != nil {
		return nil, err
	}
	var p []string
	for _, m := range all {
		p = append(p, m.patterns()...)
	}
	return p, nil
}

// match returns the SQL condition of column matching one of patterns (an
// address, or *@domain), and its arguments. No pattern matches nothing.
func match(column string, patterns []string) (string, []any) {
	if len(patterns) == 0 {
		return "0", nil
	}
	var conds []string
	var args []any
	for _, p := range patterns {
		if domain, ok := strings.CutPrefix(p, "*@"); ok {
			conds = append(conds, column+` LIKE ? ESCAPE '\'`)
			args = append(args, "%@"+escapeLike(domain))
			continue
		}
		conds = append(conds, column+" = ?")
		args = append(args, p)
	}
	return "(" + strings.Join(conds, " OR ") + ")", args
}

// matchRecipients is the condition of the messages of table alias m sent
// to one of patterns.
func matchRecipients(patterns []string) (string, []any) {
	cond, args := match("r.address", patterns)
	return "EXISTS (SELECT 1 FROM recipients r WHERE r.message_id = m.id AND " + cond + ")", args
}

// matchSender is the condition of the messages sent from one of patterns
// (the envelope sender or the From header).
func matchSender(patterns []string) (string, []any) {
	a, argsA := match("m.mail_from", patterns)
	b, argsB := match("m.from_addr", patterns)
	return "(" + a + " OR " + b + ")", append(argsA, argsB...)
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(s)
}

// --- Messages ----------------------------------------------------------------

// Address is a parsed address of a header.
type Address struct {
	Name    string `json:"name"`
	Address string `json:"address"`
}

// Summary is a message as the lists show it.
type Summary struct {
	ID          string    `json:"id"`
	ReceivedAt  time.Time `json:"received_at"`
	MailFrom    string    `json:"mail_from"`
	From        Address   `json:"from"`
	To          string    `json:"to"`
	Cc          string    `json:"cc"`
	Recipients  []string  `json:"recipients"`
	Subject     string    `json:"subject"`
	Snippet     string    `json:"snippet"`
	Size        int64     `json:"size"`
	Attachments int       `json:"attachments"`
	HasHTML     bool      `json:"has_html"`
	Seen        bool      `json:"seen"`
}

// Envelope is what the SMTP session told of a message.
type Envelope struct {
	MailFrom   string
	Recipients []string
	Remote     string // the client address
	Helo       string
	AuthUser   string
	TLS        bool
	ReceivedAt time.Time
}

// newID returns a message ID sorting by time.
func newID(t time.Time) string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return strconv.FormatInt(t.UnixMilli(), 36) + hex.EncodeToString(b)
}

func (s *Store) emlPath(id string) string { return filepath.Join(s.dir, messagesDir, id+".eml") }

// validID refuses an ID that is not one of newID, before it names a file.
func validID(id string) bool {
	if id == "" || len(id) > 40 {
		return false
	}
	for _, r := range id {
		if !isLowerAlnum(r) {
			return false
		}
	}
	return true
}

// Save keeps a message received with env: its file, then its index.
func (s *Store) Save(raw []byte, env Envelope) (Summary, error) {
	if env.ReceivedAt.IsZero() {
		env.ReceivedAt = time.Now()
	}
	id := newID(env.ReceivedAt)
	p := parseSummary(raw)
	sum := Summary{
		ID: id, ReceivedAt: env.ReceivedAt, MailFrom: strings.ToLower(env.MailFrom), From: p.from,
		To: p.to, Cc: p.cc, Subject: p.subject, Snippet: p.snippet, Size: int64(len(raw)),
		Attachments: p.attachments, HasHTML: p.hasHTML, Recipients: []string{},
	}
	for _, r := range env.Recipients {
		r = strings.ToLower(strings.TrimSpace(r))
		if r != "" && !slices.Contains(sum.Recipients, r) {
			sum.Recipients = append(sum.Recipients, r)
		}
	}
	if err := os.WriteFile(s.emlPath(id), raw, 0o600); err != nil {
		return Summary{}, err
	}
	err := s.insert(sum, env)
	if err != nil {
		_ = os.Remove(s.emlPath(id))
	}
	return sum, err
}

func (s *Store) insert(m Summary, env Envelope) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`INSERT INTO messages (id, received_at, mail_from, from_addr, from_name, to_list, cc_list,
		subject, snippet, size, attachments, has_html, remote, helo, auth_user, tls)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ID, m.ReceivedAt.UnixMilli(), m.MailFrom, strings.ToLower(m.From.Address), m.From.Name, m.To, m.Cc,
		m.Subject, m.Snippet, m.Size, m.Attachments, m.HasHTML, env.Remote, env.Helo, env.AuthUser, env.TLS); err != nil {
		return err
	}
	for _, r := range m.Recipients {
		if _, err := tx.Exec("INSERT INTO recipients (message_id, address) VALUES (?, ?)", m.ID, r); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Folders of Query.
const (
	FolderAll        = "all"
	FolderInbox      = "inbox"
	FolderSent       = "sent"
	FolderUnassigned = "unassigned"
)

// Sorts of Query.
var Sorts = map[string]string{
	"date": "m.received_at", "from": "LOWER(COALESCE(NULLIF(m.from_name, ''), m.from_addr))", "to": "LOWER(m.to_list)",
	"subject": "LOWER(m.subject)", "size": "m.size",
}

// Query selects messages: a folder (of a mailbox for inbox and sent),
// filters, an order and a page.
type Query struct {
	Folder  string
	Mailbox int64
	// Search looks in the subject, the addresses and the start of the text
	Search      string
	From, To    string
	Attachments *bool
	Unread      *bool
	Since       time.Time
	Until       time.Time
	Sort        string // a key of Sorts, date by default
	Asc         bool
	Limit       int
	Offset      int
}

// Page is a page of messages and the count of all those Query selects.
type Page struct {
	Messages []Summary `json:"messages"`
	Total    int       `json:"total"`
}

// where returns the condition of q and its arguments.
func (s *Store) where(q Query) (string, []any, error) {
	conds := []string{"1"}
	var args []any
	add := func(cond string, a ...any) {
		conds = append(conds, cond)
		args = append(args, a...)
	}
	switch q.Folder {
	case "", FolderAll:
	case FolderInbox, FolderSent:
		m, err := s.mailbox(q.Mailbox)
		if err != nil {
			return "", nil, err
		}
		if q.Folder == FolderInbox {
			c, a := matchRecipients(m.patterns())
			add(c, a...)
		} else {
			c, a := matchSender(m.patterns())
			add(c, a...)
		}
	case FolderUnassigned:
		p, err := s.allPatterns()
		if err != nil {
			return "", nil, err
		}
		c, a := matchRecipients(p)
		add("NOT "+c, a...)
	default:
		return "", nil, i18n.Errorf("Unknown folder '%s'.", q.Folder)
	}
	like := func(v string) string { return "%" + escapeLike(strings.TrimSpace(v)) + "%" }
	if v := strings.TrimSpace(q.Search); v != "" {
		l := like(v)
		add(`(m.subject LIKE ? ESCAPE '\' OR m.from_addr LIKE ? ESCAPE '\' OR m.from_name LIKE ? ESCAPE '\'
			OR m.mail_from LIKE ? ESCAPE '\' OR m.to_list LIKE ? ESCAPE '\' OR m.cc_list LIKE ? ESCAPE '\'
			OR m.snippet LIKE ? ESCAPE '\'
			OR EXISTS (SELECT 1 FROM recipients r WHERE r.message_id = m.id AND r.address LIKE ? ESCAPE '\'))`,
			l, l, l, l, l, l, l, l)
	}
	if v := strings.TrimSpace(q.From); v != "" {
		l := like(v)
		add(`(m.from_addr LIKE ? ESCAPE '\' OR m.from_name LIKE ? ESCAPE '\' OR m.mail_from LIKE ? ESCAPE '\')`, l, l, l)
	}
	if v := strings.TrimSpace(q.To); v != "" {
		l := like(v)
		add(`(m.to_list LIKE ? ESCAPE '\' OR m.cc_list LIKE ? ESCAPE '\'
			OR EXISTS (SELECT 1 FROM recipients r WHERE r.message_id = m.id AND r.address LIKE ? ESCAPE '\'))`, l, l, l)
	}
	if q.Attachments != nil {
		if *q.Attachments {
			add("m.attachments > 0")
		} else {
			add("m.attachments = 0")
		}
	}
	if q.Unread != nil {
		if *q.Unread {
			add("m.seen = 0")
		} else {
			add("m.seen = 1")
		}
	}
	if !q.Since.IsZero() {
		add("m.received_at >= ?", q.Since.UnixMilli())
	}
	if !q.Until.IsZero() {
		add("m.received_at < ?", q.Until.UnixMilli())
	}
	return strings.Join(conds, " AND "), args, nil
}

// List returns the page of messages q selects.
func (s *Store) List(q Query) (Page, error) {
	cond, args, err := s.where(q)
	if err != nil {
		return Page{}, err
	}
	page := Page{Messages: []Summary{}}
	if err := s.db.QueryRow("SELECT COUNT(*) FROM messages m WHERE "+cond, args...).Scan(&page.Total); err != nil {
		return Page{}, err
	}
	order, ok := Sorts[q.Sort]
	if !ok {
		order = Sorts["date"]
	}
	dir := "DESC"
	if q.Asc {
		dir = "ASC"
	}
	limit := q.Limit
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	rows, err := s.db.Query(`SELECT m.id, m.received_at, m.mail_from, m.from_addr, m.from_name, m.to_list, m.cc_list,
		m.subject, m.snippet, m.size, m.attachments, m.has_html, m.seen,
		COALESCE((SELECT GROUP_CONCAT(r.address, ',') FROM recipients r WHERE r.message_id = m.id), '')
		FROM messages m WHERE `+cond+` ORDER BY `+order+` `+dir+`, m.id `+dir+` LIMIT ? OFFSET ?`,
		append(args, limit, max(q.Offset, 0))...)
	if err != nil {
		return Page{}, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		m, err := scanSummary(rows)
		if err != nil {
			return Page{}, err
		}
		page.Messages = append(page.Messages, m)
	}
	return page, rows.Err()
}

// IDs returns the IDs of every message q selects (its page ignored).
func (s *Store) IDs(q Query) ([]string, error) {
	cond, args, err := s.where(q)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query("SELECT m.id FROM messages m WHERE "+cond, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

type scanner interface{ Scan(dest ...any) error }

func scanSummary(row scanner) (Summary, error) {
	var m Summary
	var at int64
	var recipients string
	if err := row.Scan(&m.ID, &at, &m.MailFrom, &m.From.Address, &m.From.Name, &m.To, &m.Cc,
		&m.Subject, &m.Snippet, &m.Size, &m.Attachments, &m.HasHTML, &m.Seen, &recipients); err != nil {
		return Summary{}, err
	}
	m.ReceivedAt = time.UnixMilli(at)
	m.Recipients = []string{}
	if recipients != "" {
		m.Recipients = strings.Split(recipients, ",")
	}
	return m, nil
}

// Counts are the totals of the server.
type Counts struct {
	Total      int   `json:"total"`
	Unread     int   `json:"unread"`
	Unassigned int   `json:"unassigned"`
	Bytes      int64 `json:"bytes"`
}

// Counts returns the totals of the messages.
func (s *Store) Counts() (Counts, error) {
	var c Counts
	if err := s.db.QueryRow("SELECT COUNT(*), COALESCE(SUM(1 - seen), 0), COALESCE(SUM(size), 0) FROM messages").
		Scan(&c.Total, &c.Unread, &c.Bytes); err != nil {
		return Counts{}, err
	}
	p, err := s.allPatterns()
	if err != nil {
		return Counts{}, err
	}
	cond, args := matchRecipients(p)
	err = s.db.QueryRow("SELECT COUNT(*) FROM messages m WHERE NOT "+cond, args...).Scan(&c.Unassigned)
	return c, err
}

// meta is what the index holds of a message beyond its summary.
type meta struct {
	Summary
	Envelope
}

func (s *Store) meta(id string) (meta, error) {
	if !validID(id) {
		return meta{}, ErrNotFound
	}
	row := s.db.QueryRow(`SELECT m.id, m.received_at, m.mail_from, m.from_addr, m.from_name, m.to_list, m.cc_list,
		m.subject, m.snippet, m.size, m.attachments, m.has_html, m.seen,
		COALESCE((SELECT GROUP_CONCAT(r.address, ',') FROM recipients r WHERE r.message_id = m.id), ''),
		m.remote, m.helo, m.auth_user, m.tls FROM messages m WHERE m.id = ?`, id)
	var x meta
	var at int64
	var recipients string
	err := row.Scan(&x.ID, &at, &x.Summary.MailFrom, &x.From.Address, &x.From.Name, &x.To, &x.Cc,
		&x.Subject, &x.Snippet, &x.Size, &x.Attachments, &x.HasHTML, &x.Seen, &recipients,
		&x.Remote, &x.Helo, &x.AuthUser, &x.TLS)
	if errors.Is(err, sql.ErrNoRows) {
		return meta{}, ErrNotFound
	}
	if err != nil {
		return meta{}, err
	}
	x.Summary.ReceivedAt = time.UnixMilli(at)
	x.Envelope.MailFrom, x.Envelope.ReceivedAt = x.Summary.MailFrom, x.Summary.ReceivedAt
	x.Summary.Recipients = []string{}
	if recipients != "" {
		x.Summary.Recipients = strings.Split(recipients, ",")
	}
	x.Envelope.Recipients = x.Summary.Recipients
	return x, nil
}

// Raw returns the source of a message, ErrNotFound when unknown.
func (s *Store) Raw(id string) ([]byte, error) {
	if _, err := s.meta(id); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(s.emlPath(id))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	return data, err
}

// SetSeen marks messages read or unread, and returns how many changed.
func (s *Store) SetSeen(ids []string, seen bool) (int, error) {
	n := 0
	for _, id := range ids {
		res, err := s.db.Exec("UPDATE messages SET seen = ? WHERE id = ? AND seen != ?", seen, id, seen)
		if err != nil {
			return n, err
		}
		c, _ := res.RowsAffected()
		n += int(c)
	}
	return n, nil
}

// Delete deletes messages, their files included, and returns how many.
func (s *Store) Delete(ids []string) (int, error) {
	n := 0
	for _, id := range ids {
		if !validID(id) {
			continue
		}
		if _, err := s.db.Exec("DELETE FROM recipients WHERE message_id = ?", id); err != nil {
			return n, err
		}
		res, err := s.db.Exec("DELETE FROM messages WHERE id = ?", id)
		if err != nil {
			return n, err
		}
		if c, _ := res.RowsAffected(); c > 0 {
			n++
		}
		if err := os.Remove(s.emlPath(id)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return n, fmt.Errorf("%s: %w", id, err)
		}
	}
	return n, nil
}
