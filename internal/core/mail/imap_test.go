package mail

import (
	"context"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

// imapClient serves the IMAP server of st on the loopback and signs in a
// client; expunged collects the sequence numbers the server expunged.
func imapClient(t *testing.T, st *Store, user string) (c *imapclient.Client, expunged func() []uint32, loginErr error) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = serveIMAP(ctx, ln, st, Settings{}, nil, nil, nil); close(done) }()
	conn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var seqs []uint32
	c = imapclient.New(conn, &imapclient.Options{UnilateralDataHandler: &imapclient.UnilateralDataHandler{
		Expunge: func(n uint32) { mu.Lock(); seqs = append(seqs, n); mu.Unlock() },
	}})
	t.Cleanup(func() { _ = c.Close(); cancel(); <-done })
	expunged = func() []uint32 { mu.Lock(); defer mu.Unlock(); return slices.Clone(seqs) }
	return c, expunged, c.Login(user, "anything").Wait()
}

// saveAt keeps a message received at, so that the order of the UIDs is
// known: messages of the same millisecond get theirs in the random order
// of their IDs.
func saveAt(t *testing.T, st *Store, at time.Time, from string, to ...string) Summary {
	t.Helper()
	raw := "From: " + from + "\r\nTo: " + strings.Join(to, ", ") + "\r\nSubject: hello\r\n\r\nbody\r\n"
	m, err := st.Save([]byte(raw), Envelope{MailFrom: from, Recipients: to, ReceivedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// A mail client signs in as a local address or an alias, any password, and
// finds the inbox and the sent messages of the address, plus the Trash.
func TestIMAPLoginAndFolders(t *testing.T) {
	st := openStore(t)
	if _, err := st.SaveMailbox(0, "alice@app.test", "", []string{"contact@app.test", "*@shop.test"}); err != nil {
		t.Fatal(err)
	}
	save(t, st, "app@app.test", "alice@app.test")
	save(t, st, "app@app.test", "contact@app.test")
	save(t, st, "alice@app.test", "bob@example.test")
	save(t, st, "app@app.test", "nobody@elsewhere.test")

	for _, user := range []string{"bob@example.test", "orders@shop.test"} {
		if _, _, err := imapClient(t, st, user); err == nil {
			t.Errorf("login as %s: accepted", user)
		}
	}

	c, _, err := imapClient(t, st, "Contact@App.test")
	if err != nil {
		t.Fatal(err)
	}
	list, err := c.List("", "*", nil).Collect()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, l := range list {
		names = append(names, l.Mailbox)
	}
	if strings.Join(names, ",") != "INBOX,Sent,Trash" {
		t.Errorf("folders: %v", names)
	}
	for folder, want := range map[string]uint32{"INBOX": 2, "Sent": 1, "Trash": 0} {
		sel, err := c.Select(folder, nil).Wait()
		if err != nil {
			t.Fatal(err)
		}
		if sel.NumMessages != want {
			t.Errorf("%s: %d messages, want %d", folder, sel.NumMessages, want)
		}
	}
}

// Reading a message marks it read for the dashboard, moving it to the
// Trash deletes it, and a client hears of a message received meanwhile.
func TestIMAPReadMoveAndPoll(t *testing.T) {
	st := openStore(t)
	if _, err := st.SaveMailbox(0, "alice@app.test", "", nil); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	first := saveAt(t, st, now.Add(-2*time.Second), "app@app.test", "alice@app.test")
	second := saveAt(t, st, now.Add(-time.Second), "app@app.test", "alice@app.test")

	c, expunged, err := imapClient(t, st, "alice@app.test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Select("INBOX", nil).Wait(); err != nil {
		t.Fatal(err)
	}

	// BODY[] (not PEEK) reads the message: the dashboard shows it read
	msgs, err := c.Fetch(imap.SeqSetNum(1), &imap.FetchOptions{
		UID: true, Envelope: true, BodySection: []*imap.FetchItemBodySection{{}},
	}).Collect()
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 || msgs[0].Envelope == nil || msgs[0].Envelope.Subject != "hello" ||
		!strings.Contains(string(msgs[0].BodySection[0].Bytes), "body") {
		t.Fatalf("fetch: %+v", msgs)
	}
	if d, err := st.Get(first.ID); err != nil || !d.Seen {
		t.Errorf("read through IMAP: seen = %v, %v", d.Seen, err)
	}
	firstUID := msgs[0].UID

	// Moved to the Trash: deleted
	if _, err := c.Move(imap.UIDSetNum(firstUID), "Trash").Wait(); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Get(first.ID); err == nil {
		t.Error("moved to the Trash: still kept")
	}

	// Received meanwhile, and the other one deleted from the dashboard
	third := saveAt(t, st, now, "app@app.test", "alice@app.test")
	if _, err := st.Delete([]string{second.ID}); err != nil {
		t.Fatal(err)
	}
	if err := c.Noop().Wait(); err != nil {
		t.Fatal(err)
	}
	if got := expunged(); !slices.Equal(got, []uint32{1, 1}) {
		t.Errorf("expunged: %v", got)
	}
	msgs, err = c.Fetch(imap.SeqSetNum(1), &imap.FetchOptions{UID: true, Flags: true}).Collect()
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 || msgs[0].UID <= firstUID || slices.Contains(msgs[0].Flags, imap.FlagSeen) {
		t.Fatalf("after NOOP: %+v (third %s)", msgs, third.ID)
	}
}
