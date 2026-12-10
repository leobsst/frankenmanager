package mail

import (
	"database/sql"
	"errors"
	"strings"
	"time"
)

// imapMessage is a message as the IMAP server lists it.
type imapMessage struct {
	UID        uint32
	ID         string
	Seen       bool
	Size       int64
	ReceivedAt time.Time
}

// imapMessages returns the messages q selects (its page and order
// ignored), by UID. The messages without one get theirs first, in the
// order they arrived.
func (s *Store) imapMessages(q Query) ([]imapMessage, error) {
	if _, err := s.db.Exec(`INSERT OR IGNORE INTO imap_uids (message_id)
		SELECT id FROM messages WHERE id NOT IN (SELECT message_id FROM imap_uids) ORDER BY received_at, id`); err != nil {
		return nil, err
	}
	cond, args, err := s.where(q)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT u.uid, m.id, m.seen, m.size, m.received_at
		FROM messages m JOIN imap_uids u ON u.message_id = m.id WHERE `+cond+` ORDER BY u.uid`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var list []imapMessage
	for rows.Next() {
		var m imapMessage
		var at int64
		if err := rows.Scan(&m.UID, &m.ID, &m.Seen, &m.Size, &at); err != nil {
			return nil, err
		}
		m.ReceivedAt = time.UnixMilli(at)
		list = append(list, m)
	}
	return list, rows.Err()
}

// imapUIDValidity is the UIDVALIDITY of every folder: the time the store
// first served IMAP, so a new MAIL_DIR tells the clients to forget theirs.
func (s *Store) imapUIDValidity() (uint32, error) {
	if _, err := s.db.Exec(`INSERT OR IGNORE INTO imap_state (key, value) VALUES ('uidvalidity', ?)`, time.Now().Unix()); err != nil {
		return 0, err
	}
	var v int64
	err := s.db.QueryRow(`SELECT value FROM imap_state WHERE key = 'uidvalidity'`).Scan(&v)
	return uint32(v), err
}

// imapUIDNext is the UID the next message will get.
func (s *Store) imapUIDNext() (uint32, error) {
	var seq int64
	err := s.db.QueryRow(`SELECT seq FROM sqlite_sequence WHERE name = 'imap_uids'`).Scan(&seq)
	if errors.Is(err, sql.ErrNoRows) {
		return 1, nil
	}
	return uint32(seq) + 1, err
}

// imapLogin returns the address signing in to the IMAP server: a local
// address, or one of its aliases (not a domain one, *@domain).
func (s *Store) imapLogin(username string) (Mailbox, bool, error) {
	username = strings.ToLower(strings.TrimSpace(username))
	boxes, err := s.Mailboxes()
	if err != nil {
		return Mailbox{}, false, err
	}
	for _, m := range boxes {
		for _, a := range m.patterns() {
			if !strings.HasPrefix(a, "*") && strings.EqualFold(a, username) {
				return m, true, nil
			}
		}
	}
	return Mailbox{}, false, nil
}
