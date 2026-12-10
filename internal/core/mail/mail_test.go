package mail

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"
)

func openStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func save(t *testing.T, st *Store, from string, to ...string) Summary {
	t.Helper()
	raw := "From: " + from + "\r\nTo: " + strings.Join(to, ", ") + "\r\nSubject: hello\r\n\r\nbody\r\n"
	m, err := st.Save([]byte(raw), Envelope{MailFrom: from, Recipients: to})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func ids(t *testing.T, st *Store, q Query) []string {
	t.Helper()
	page, err := st.List(q)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, m := range page.Messages {
		out = append(out, m.Subject+":"+m.Recipients[0])
	}
	return out
}

// The folders of an address follow its aliases, a whole domain included;
// the messages sent to no address are the unassigned ones.
func TestFolders(t *testing.T) {
	st := openStore(t)
	alice, err := st.SaveMailbox(0, "Alice@App.test", "Alice", []string{"contact@app.test", "*@shop.test"})
	if err != nil {
		t.Fatal(err)
	}
	save(t, st, "app@app.test", "alice@app.test")
	save(t, st, "app@app.test", "contact@app.test")
	save(t, st, "app@app.test", "orders@shop.test")
	save(t, st, "alice@app.test", "bob@example.test")
	save(t, st, "app@app.test", "nobody@elsewhere.test")

	if got := ids(t, st, Query{Folder: FolderInbox, Mailbox: alice.ID}); len(got) != 3 {
		t.Errorf("inbox: %v", got)
	}
	if got := ids(t, st, Query{Folder: FolderSent, Mailbox: alice.ID}); len(got) != 1 || got[0] != "hello:bob@example.test" {
		t.Errorf("sent: %v", got)
	}
	got := ids(t, st, Query{Folder: FolderUnassigned})
	if len(got) != 2 {
		t.Errorf("unassigned: %v", got)
	}
	c, err := st.Counts()
	if err != nil || c.Total != 5 || c.Unassigned != 2 {
		t.Errorf("counts: %+v %v", c, err)
	}

	// An alias taken by another address is refused
	if _, err := st.SaveMailbox(0, "bob@app.test", "", []string{"contact@app.test"}); err == nil {
		t.Error("alias taken twice")
	}
}

// The reader gets the HTML with its images inlined, the files, and the
// recipients of the envelope named by no header as Bcc.
func TestGet(t *testing.T) {
	st := openStore(t)
	o := Outgoing{
		From: Address{Name: "Shop", Address: "shop@app.test"}, To: []Address{{Address: "alice@app.test"}},
		Bcc: []Address{{Address: "audit@app.test"}}, Subject: "Commande n°1", Text: "Bonjour", HTML: `<img src="cid:logo">`,
		Files: []OutFile{{Filename: "facture.pdf", ContentType: "application/pdf", Data: []byte("%PDF-1.4")}},
	}
	raw, err := Build(o, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	// An inline image referenced by the HTML, as mailers write it
	raw = []byte(strings.Replace(string(raw), "Content-Disposition: attachment", "Content-Id: <logo>\r\nContent-Disposition: inline", 1))
	sum, err := st.Save(raw, Envelope{MailFrom: "shop@app.test", Recipients: o.Recipients()})
	if err != nil {
		t.Fatal(err)
	}
	d, err := st.Get(sum.ID)
	if err != nil {
		t.Fatal(err)
	}
	if d.Subject != "Commande n°1" || d.Text != "Bonjour" {
		t.Errorf("subject %q, text %q", d.Subject, d.Text)
	}
	if !strings.Contains(d.HTML, `src="data:application/pdf;base64,`) {
		t.Errorf("cid not inlined: %s", d.HTML)
	}
	if len(d.BccList) != 1 || d.BccList[0].Address != "audit@app.test" {
		t.Errorf("bcc: %+v", d.BccList)
	}
	f, data, err := st.Attachment(sum.ID, 0)
	if err != nil || f.Filename != "facture.pdf" || string(data) != "%PDF-1.4" {
		t.Errorf("attachment: %+v %q %v", f, data, err)
	}
}

// A message sent through the server is kept with its envelope, and sent
// again without the trace fields of its first pass.
func TestServeAndDeliver(t *testing.T) {
	st := openStore(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	saved := make(chan Summary, 2)
	go func() {
		_ = serveListener(ctx, ln, st, Settings{MaxBytes: 1 << 20}, func(s Summary) { saved <- s }, nil, nil)
	}()

	raw, err := Build(Outgoing{From: Address{Address: "app@app.test"}, To: []Address{{Address: "alice@app.test"}}, Subject: "hi", Text: "hello"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := Deliver(ctx, ln.Addr().String(), "app@app.test", []string{"alice@app.test", "hidden@app.test"}, raw); err != nil {
		t.Fatal(err)
	}
	first := <-saved
	if strings.Join(first.Recipients, ",") != "alice@app.test,hidden@app.test" || first.Subject != "hi" {
		t.Errorf("kept: %+v", first)
	}
	kept, err := st.Raw(first.ID)
	if err != nil || !strings.HasPrefix(string(kept), "Return-Path: <app@app.test>\r\nReceived: from ") {
		t.Fatalf("trace: %q %v", kept, err)
	}

	if err := Deliver(ctx, ln.Addr().String(), "app@app.test", []string{"bob@app.test"}, WithoutTrace(kept)); err != nil {
		t.Fatal(err)
	}
	again, err := st.Raw((<-saved).ID)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(again), "Return-Path:"); n != 1 {
		t.Errorf("%d Return-Path fields", n)
	}
}
