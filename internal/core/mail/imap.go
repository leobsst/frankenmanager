package mail

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	gomessage "github.com/emersion/go-message"
	gomail "github.com/emersion/go-message/mail"
	"github.com/emersion/go-message/textproto"
)

// The IMAP server shows the messages of the store to a mail client
// (Thunderbird, Apple Mail...). A client signs in as a local address or one
// of its aliases, with any password, and finds three folders:
//
//   - INBOX: the messages sent to the address (as the dashboard shows them)
//   - Sent: the messages it sent
//   - Trash: always empty, a message moved there is deleted
//
// The folders follow the addresses: they cannot be created, renamed or
// deleted, and a message cannot be copied into another one. \Seen is the
// read state of the dashboard; the other flags (\Flagged, \Answered,
// \Deleted...) are kept while the server runs. A message expunged or moved
// to the Trash is deleted, for the dashboard too.

const (
	imapInbox = "INBOX"
	imapSent  = "Sent"
	imapTrash = "Trash"
	imapDelim = '/'
)

// imapIdlePoll is how often an IDLE client hears of the changes.
const imapIdlePoll = 2 * time.Second

var imapFolders = []string{imapInbox, imapSent, imapTrash}

var errFolderFixed = &imap.Error{Type: imap.StatusResponseTypeNo, Text: "The folders follow the addresses of FrankenManager: they cannot be changed."}

// imapFolder returns the folder named name (INBOX in any case), "" when
// there is none.
func imapFolder(name string) string {
	if strings.EqualFold(name, imapInbox) {
		return imapInbox
	}
	for _, f := range imapFolders {
		if name == f {
			return f
		}
	}
	return ""
}

func noFolder() error {
	return &imap.Error{Type: imap.StatusResponseTypeNo, Code: imap.ResponseCodeTryCreate, Text: "No such folder"}
}

// imapFlags are the flags other than \Seen, shared by the sessions of a
// server and kept while it runs.
type imapFlags struct {
	mu    sync.Mutex
	flags map[uint32][]imap.Flag
}

func (f *imapFlags) get(uid uint32) []imap.Flag {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.flags[uid])
}

func (f *imapFlags) set(uid uint32, flags []imap.Flag) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(flags) == 0 {
		delete(f.flags, uid)
	} else {
		f.flags[uid] = flags
	}
}

// serveIMAP runs the IMAP server of st on ln until ctx is done, reporting
// its activity to j (may be nil).
func serveIMAP(ctx context.Context, ln net.Listener, st *Store, settings Settings, changed func(), logw io.Writer,
	j *Journal) error {
	flags := &imapFlags{flags: map[uint32][]imap.Flag{}}
	if changed == nil {
		changed = func() {}
	}
	opts := &imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return &imapSession{store: st, flags: flags, changed: changed, journal: j}, &imapserver.GreetingData{}, nil
		},
		Caps: imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapMove: {}, imap.CapSpecialUse: {}, imap.CapNamespace: {}},
		// A local server for tests: any password, in clear text too
		InsecureAuth: true,
		TLSConfig:    settings.tlsConfig(),
		Logger:       imapLogger{logw, j},
	}
	srv := imapserver.New(opts)
	errs := make(chan error, 1)
	go func() { errs <- srv.Serve(ln) }()
	select {
	case <-ctx.Done():
		_ = srv.Close()
		// Closed too when Close came before Serve took it
		_ = ln.Close()
		return <-errs
	case err := <-errs:
		return err
	}
}

// imapLogger writes the errors of the server to the error output and the
// journal, both optional.
type imapLogger struct {
	w io.Writer
	j *Journal
}

func (l imapLogger) Printf(format string, v ...any) {
	if l.w != nil {
		_, _ = fmt.Fprintf(l.w, time.Now().Format("2006-01-02T15:04:05")+" imap: "+format+"\n", v...)
	}
	l.j.Printf("imap: error: "+format, v...)
}

// imapSession is the connection of a client.
type imapSession struct {
	store   *Store
	flags   *imapFlags
	changed func() // a message read, unread or deleted
	journal *Journal
	user    *Mailbox
	sel     *imapSelected
}

// imapSelected is the folder a client selected, as it knows it: the
// sequence number of a message is its index + 1.
type imapSelected struct {
	folder string
	msgs   []imapSnapshot
	// searchRes is the result saved by SEARCH RETURN (SAVE)
	searchRes imap.UIDSet
}

type imapSnapshot struct {
	imapMessage
	flags []imap.Flag // \Seen included, sorted
}

var _ imapserver.Session = (*imapSession)(nil)
var _ imapserver.SessionMove = (*imapSession)(nil)
var _ imapserver.SessionNamespace = (*imapSession)(nil)

func (s *imapSession) Close() error { return nil }

// Login accepts a local address or one of its aliases, whatever the
// password.
func (s *imapSession) Login(username, _ string) error {
	m, ok, err := s.store.imapLogin(username)
	if err != nil {
		return err
	}
	if !ok {
		s.journal.Printf("imap: login refused for %s (no such address)", username)
		return imapserver.ErrAuthFailed
	}
	s.journal.Printf("imap: %s logged in", username)
	s.user = &m
	return nil
}

// messages returns the messages of folder, by UID, with their flags.
func (s *imapSession) messages(folder string) ([]imapSnapshot, error) {
	var q Query
	switch folder {
	case imapInbox:
		q = Query{Folder: FolderInbox, Mailbox: s.user.ID}
	case imapSent:
		q = Query{Folder: FolderSent, Mailbox: s.user.ID}
	default:
		return nil, nil
	}
	list, err := s.store.imapMessages(q)
	if err != nil {
		return nil, err
	}
	snaps := make([]imapSnapshot, len(list))
	for i, m := range list {
		snaps[i] = imapSnapshot{imapMessage: m, flags: s.flagsOf(m)}
	}
	return snaps, nil
}

func (s *imapSession) flagsOf(m imapMessage) []imap.Flag {
	flags := s.flags.get(m.UID)
	if m.Seen {
		flags = append(flags, imap.FlagSeen)
	}
	slices.Sort(flags)
	return flags
}

func (s *imapSession) Select(name string, _ *imap.SelectOptions) (*imap.SelectData, error) {
	folder := imapFolder(name)
	if folder == "" {
		return nil, noFolder()
	}
	msgs, err := s.messages(folder)
	if err != nil {
		return nil, err
	}
	s.sel = &imapSelected{folder: folder, msgs: msgs}
	data, err := s.status(&imap.StatusOptions{UIDNext: true, UIDValidity: true}, msgs)
	if err != nil {
		return nil, err
	}
	all := []imap.Flag{imap.FlagAnswered, imap.FlagDeleted, imap.FlagDraft, imap.FlagFlagged, imap.FlagSeen}
	sd := &imap.SelectData{
		Flags: all, PermanentFlags: append(slices.Clone(all), imap.FlagWildcard),
		NumMessages: uint32(len(msgs)), UIDNext: data.UIDNext, UIDValidity: data.UIDValidity,
	}
	for i, m := range msgs {
		if !m.Seen {
			sd.FirstUnseenSeqNum = uint32(i) + 1
			break
		}
	}
	return sd, nil
}

func (s *imapSession) Unselect() error {
	s.sel = nil
	return nil
}

func (s *imapSession) Create(string, *imap.CreateOptions) error         { return errFolderFixed }
func (s *imapSession) Delete(string) error                              { return errFolderFixed }
func (s *imapSession) Rename(string, string, *imap.RenameOptions) error { return errFolderFixed }

// Subscribe and Unsubscribe change nothing: every folder is subscribed.
func (s *imapSession) Subscribe(name string) error {
	if imapFolder(name) == "" {
		return noFolder()
	}
	return nil
}

func (s *imapSession) Unsubscribe(string) error { return nil }

func (s *imapSession) Namespace() (*imap.NamespaceData, error) {
	return &imap.NamespaceData{Personal: []imap.NamespaceDescriptor{{Delim: imapDelim}}}, nil
}

func (s *imapSession) List(w *imapserver.ListWriter, ref string, patterns []string, options *imap.ListOptions) error {
	if len(patterns) == 0 {
		return w.WriteList(&imap.ListData{Attrs: []imap.MailboxAttr{imap.MailboxAttrNoSelect}, Delim: imapDelim})
	}
	special := map[string]imap.MailboxAttr{imapSent: imap.MailboxAttrSent, imapTrash: imap.MailboxAttrTrash}
	for _, name := range imapFolders {
		if !slices.ContainsFunc(patterns, func(p string) bool { return imapserver.MatchList(name, imapDelim, ref, p) }) {
			continue
		}
		if options.SelectSpecialUse && special[name] == "" {
			continue
		}
		data := imap.ListData{Mailbox: name, Delim: imapDelim, Attrs: []imap.MailboxAttr{imap.MailboxAttrHasNoChildren}}
		if options.SelectSubscribed || options.ReturnSubscribed {
			data.Attrs = append(data.Attrs, imap.MailboxAttrSubscribed)
		}
		if a := special[name]; a != "" {
			data.Attrs = append(data.Attrs, a)
		}
		if options.ReturnStatus != nil {
			status, err := s.Status(name, options.ReturnStatus)
			if err != nil {
				return err
			}
			data.Status = status
		}
		if err := w.WriteList(&data); err != nil {
			return err
		}
	}
	return nil
}

func (s *imapSession) Status(name string, options *imap.StatusOptions) (*imap.StatusData, error) {
	folder := imapFolder(name)
	if folder == "" {
		return nil, noFolder()
	}
	msgs, err := s.messages(folder)
	if err != nil {
		return nil, err
	}
	data, err := s.status(options, msgs)
	if err != nil {
		return nil, err
	}
	data.Mailbox = folder
	return data, nil
}

func (s *imapSession) status(options *imap.StatusOptions, msgs []imapSnapshot) (*imap.StatusData, error) {
	data := &imap.StatusData{}
	if options.NumMessages {
		n := uint32(len(msgs))
		data.NumMessages = &n
	}
	if options.UIDNext {
		next, err := s.store.imapUIDNext()
		if err != nil {
			return nil, err
		}
		data.UIDNext = imap.UID(next)
	}
	if options.UIDValidity {
		v, err := s.store.imapUIDValidity()
		if err != nil {
			return nil, err
		}
		data.UIDValidity = v
	}
	var unseen, deleted uint32
	var size int64
	for _, m := range msgs {
		if !m.Seen {
			unseen++
		}
		if slices.Contains(m.flags, imap.FlagDeleted) {
			deleted++
		}
		size += m.Size
	}
	if options.NumUnseen {
		data.NumUnseen = &unseen
	}
	if options.NumDeleted {
		data.NumDeleted = &deleted
	}
	if options.Size {
		data.Size = &size
	}
	if options.NumRecent {
		var zero uint32
		data.NumRecent = &zero
	}
	return data, nil
}

// Append keeps nothing: a client copies the messages it sends to Sent,
// where the SMTP server already put them.
func (s *imapSession) Append(mailbox string, r imap.LiteralReader, _ *imap.AppendOptions) (*imap.AppendData, error) {
	if _, err := io.Copy(io.Discard, r); err != nil {
		return nil, err
	}
	switch imapFolder(mailbox) {
	case imapSent, imapTrash:
		return &imap.AppendData{}, nil
	case "":
		return nil, noFolder()
	}
	return nil, &imap.Error{Type: imap.StatusResponseTypeNo, Text: "Messages reach the inbox through the SMTP server only."}
}

// Poll tells the client what changed in its folder since it last heard:
// the messages received, read or deleted, through the SMTP server, the
// dashboard or another client. A new message whose UID is below the last
// one known (an alias added to the address) shows on the next SELECT.
func (s *imapSession) Poll(w *imapserver.UpdateWriter, allowExpunge bool) error {
	if s.sel == nil {
		return nil
	}
	fresh, err := s.messages(s.sel.folder)
	if err != nil {
		return err
	}
	byUID := make(map[uint32]imapSnapshot, len(fresh))
	for _, m := range fresh {
		byUID[m.UID] = m
	}
	old := s.sel.msgs
	if allowExpunge {
		for i := len(old) - 1; i >= 0; i-- {
			if _, ok := byUID[old[i].UID]; !ok {
				if err := w.WriteExpunge(uint32(i) + 1); err != nil {
					return err
				}
				old = slices.Delete(old, i, i+1)
			}
		}
	}
	for i, m := range old {
		if f, ok := byUID[m.UID]; ok && !slices.Equal(f.flags, m.flags) {
			old[i] = f
			if err := w.WriteMessageFlags(uint32(i)+1, imap.UID(m.UID), f.flags); err != nil {
				return err
			}
		}
	}
	var last uint32
	if len(old) > 0 {
		last = old[len(old)-1].UID
	}
	added := false
	for _, m := range fresh {
		if m.UID > last {
			old = append(old, m)
			added = true
		}
	}
	s.sel.msgs = old
	if added {
		return w.WriteNumMessages(uint32(len(old)))
	}
	return nil
}

func (s *imapSession) Idle(w *imapserver.UpdateWriter, stop <-chan struct{}) error {
	t := time.NewTicker(imapIdlePoll)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return nil
		case <-t.C:
			if err := s.Poll(w, true); err != nil {
				return err
			}
		}
	}
}

// staticNumSet replaces "*" by the last message and "$" by the result
// saved by SEARCH.
func (s *imapSession) staticNumSet(numSet imap.NumSet) imap.NumSet {
	if imap.IsSearchRes(numSet) {
		return s.sel.searchRes
	}
	switch set := numSet.(type) {
	case imap.SeqSet:
		last := uint32(len(s.sel.msgs))
		for i := range set {
			staticRange(&set[i].Start, &set[i].Stop, last)
		}
	case imap.UIDSet:
		var last uint32
		if n := len(s.sel.msgs); n > 0 {
			last = s.sel.msgs[n-1].UID
		}
		for i := range set {
			staticRange((*uint32)(&set[i].Start), (*uint32)(&set[i].Stop), last)
		}
	}
	return numSet
}

func staticRange(start, stop *uint32, last uint32) {
	dyn := *start == 0 || *stop == 0
	if *start == 0 {
		*start = last
	}
	if *stop == 0 {
		*stop = last
	}
	if dyn && *start > *stop {
		*start, *stop = *stop, *start
	}
}

// selected returns the indexes of the messages of numSet.
func (s *imapSession) selected(numSet imap.NumSet) []int {
	numSet = s.staticNumSet(numSet)
	var idx []int
	for i, m := range s.sel.msgs {
		switch set := numSet.(type) {
		case imap.SeqSet:
			if set.Contains(uint32(i) + 1) {
				idx = append(idx, i)
			}
		case imap.UIDSet:
			if set.Contains(imap.UID(m.UID)) {
				idx = append(idx, i)
			}
		}
	}
	return idx
}

func (s *imapSession) Fetch(w *imapserver.FetchWriter, numSet imap.NumSet, options *imap.FetchOptions) error {
	markSeen := slices.ContainsFunc(options.BodySection, func(bs *imap.FetchItemBodySection) bool { return !bs.Peek })
	needRaw := options.Envelope || options.BodyStructure != nil || len(options.BodySection) > 0 ||
		len(options.BinarySection) > 0 || len(options.BinarySectionSize) > 0
	for _, i := range s.selected(numSet) {
		m := &s.sel.msgs[i]
		if markSeen && !m.Seen {
			if _, err := s.store.SetSeen([]string{m.ID}, true); err != nil {
				return err
			}
			m.Seen = true
			m.flags = s.flagsOf(m.imapMessage)
			options.Flags = true
			s.changed()
		}
		var raw []byte
		if needRaw {
			var err error
			// Deleted meanwhile (the client hears it on its next NOOP): left out
			if raw, err = s.store.Raw(m.ID); err != nil {
				continue
			}
		}
		if err := fetchMessage(w.CreateMessage(uint32(i)+1), m, raw, options); err != nil {
			return err
		}
	}
	return nil
}

func fetchMessage(w *imapserver.FetchResponseWriter, m *imapSnapshot, raw []byte, options *imap.FetchOptions) error {
	w.WriteUID(imap.UID(m.UID))
	if options.Flags {
		w.WriteFlags(m.flags)
	}
	if options.InternalDate {
		w.WriteInternalDate(m.ReceivedAt)
	}
	if options.RFC822Size {
		w.WriteRFC822Size(m.Size)
	}
	if options.Envelope {
		if h, err := textproto.ReadHeader(bufio.NewReader(bytes.NewReader(raw))); err == nil {
			w.WriteEnvelope(imapserver.ExtractEnvelope(h))
		}
	}
	if options.BodyStructure != nil {
		w.WriteBodyStructure(imapserver.ExtractBodyStructure(bytes.NewReader(raw)))
	}
	for _, bs := range options.BodySection {
		buf := imapserver.ExtractBodySection(bytes.NewReader(raw), bs)
		if err := writeAll(w.WriteBodySection(bs, int64(len(buf))), buf); err != nil {
			return err
		}
	}
	for _, bs := range options.BinarySection {
		buf := imapserver.ExtractBinarySection(bytes.NewReader(raw), bs)
		if err := writeAll(w.WriteBinarySection(bs, int64(len(buf))), buf); err != nil {
			return err
		}
	}
	for _, bss := range options.BinarySectionSize {
		w.WriteBinarySectionSize(bss, imapserver.ExtractBinarySectionSize(bytes.NewReader(raw), bss))
	}
	return w.Close()
}

func writeAll(wc io.WriteCloser, buf []byte) error {
	_, err := wc.Write(buf)
	return errors.Join(err, wc.Close())
}

// Store changes flags: \Seen is the read state of the dashboard, the
// others are kept while the server runs.
func (s *imapSession) Store(w *imapserver.FetchWriter, numSet imap.NumSet, store *imap.StoreFlags, _ *imap.StoreOptions) error {
	idx := s.selected(numSet)
	for _, i := range idx {
		m := &s.sel.msgs[i]
		flags := slices.DeleteFunc(slices.Clone(m.flags), func(f imap.Flag) bool { return f == imap.FlagSeen })
		seen := m.Seen
		switch store.Op {
		case imap.StoreFlagsSet:
			flags, seen = nil, false
			fallthrough
		case imap.StoreFlagsAdd:
			for _, f := range store.Flags {
				if f = canonicalFlag(f); f == imap.FlagSeen {
					seen = true
				} else if !slices.Contains(flags, f) {
					flags = append(flags, f)
				}
			}
		case imap.StoreFlagsDel:
			for _, f := range store.Flags {
				if f = canonicalFlag(f); f == imap.FlagSeen {
					seen = false
				} else {
					flags = slices.DeleteFunc(flags, func(x imap.Flag) bool { return x == f })
				}
			}
		}
		if seen != m.Seen {
			if _, err := s.store.SetSeen([]string{m.ID}, seen); err != nil {
				return err
			}
			m.Seen = seen
			s.changed()
		}
		s.flags.set(m.UID, flags)
		m.flags = s.flagsOf(m.imapMessage)
	}
	if store.Silent {
		return nil
	}
	for _, i := range idx {
		if err := fetchMessage(w.CreateMessage(uint32(i)+1), &s.sel.msgs[i], nil, &imap.FetchOptions{Flags: true}); err != nil {
			return err
		}
	}
	return nil
}

// canonicalFlag writes the system flags (\Seen...) as IMAP does, whatever
// the case the client used.
func canonicalFlag(f imap.Flag) imap.Flag {
	for _, sys := range []imap.Flag{imap.FlagSeen, imap.FlagAnswered, imap.FlagFlagged, imap.FlagDeleted, imap.FlagDraft} {
		if strings.EqualFold(string(f), string(sys)) {
			return sys
		}
	}
	return f
}

// Expunge deletes the messages flagged \Deleted (among uids when given).
func (s *imapSession) Expunge(w *imapserver.ExpungeWriter, uids *imap.UIDSet) error {
	var idx []int
	for i, m := range s.sel.msgs {
		if slices.Contains(m.flags, imap.FlagDeleted) && (uids == nil || uids.Contains(imap.UID(m.UID))) {
			idx = append(idx, i)
		}
	}
	return s.remove(idx, w.WriteExpunge)
}

// remove deletes the messages at idx and tells the client, from the last
// one so the sequence numbers stay right.
func (s *imapSession) remove(idx []int, expunge func(seqNum uint32) error) error {
	for k := len(idx) - 1; k >= 0; k-- {
		i := idx[k]
		m := s.sel.msgs[i]
		if _, err := s.store.Delete([]string{m.ID}); err != nil {
			return err
		}
		s.flags.set(m.UID, nil)
		s.sel.msgs = slices.Delete(s.sel.msgs, i, i+1)
		s.changed()
		if err := expunge(uint32(i) + 1); err != nil {
			return err
		}
	}
	return nil
}

// Copy accepts the Trash and changes nothing (a client then flags the
// messages \Deleted and expunges them); the folders cannot take a copy.
func (s *imapSession) Copy(_ imap.NumSet, dest string) (*imap.CopyData, error) {
	switch imapFolder(dest) {
	case imapTrash:
		return nil, nil
	case "":
		return nil, noFolder()
	}
	return nil, errFolderFixed
}

// Move to the Trash deletes the messages.
func (s *imapSession) Move(w *imapserver.MoveWriter, numSet imap.NumSet, dest string) error {
	switch imapFolder(dest) {
	case imapTrash:
		return s.remove(s.selected(numSet), w.WriteExpunge)
	case "":
		return noFolder()
	}
	return errFolderFixed
}

// Search finds the messages of the selected folder matching criteria.
func (s *imapSession) Search(kind imapserver.NumKind, criteria *imap.SearchCriteria, options *imap.SearchOptions) (*imap.SearchData, error) {
	s.staticCriteria(criteria)
	var (
		data   imap.SearchData
		seqSet imap.SeqSet
		uidSet imap.UIDSet
	)
	for i := range s.sel.msgs {
		m := &s.sel.msgs[i]
		seq := uint32(i) + 1
		if !s.match(seq, m, criteria, &lazyRaw{store: s.store, id: m.ID}) {
			continue
		}
		uidSet.AddNum(imap.UID(m.UID))
		num := seq
		if kind == imapserver.NumKindUID {
			num = m.UID
		} else {
			seqSet.AddNum(seq)
		}
		if data.Min == 0 || num < data.Min {
			data.Min = num
		}
		data.Max = max(data.Max, num)
		data.Count++
	}
	if kind == imapserver.NumKindUID {
		data.All = uidSet
	} else {
		data.All = seqSet
	}
	if options.ReturnSave {
		s.sel.searchRes = uidSet
	}
	return &data, nil
}

func (s *imapSession) staticCriteria(c *imap.SearchCriteria) {
	seqs := make([]imap.SeqSet, 0, len(c.SeqNum))
	for _, set := range c.SeqNum {
		switch set := s.staticNumSet(set).(type) {
		case imap.SeqSet:
			seqs = append(seqs, set)
		case imap.UIDSet:
			c.UID = append(c.UID, set)
		}
	}
	c.SeqNum = seqs
	for i, set := range c.UID {
		c.UID[i] = s.staticNumSet(set).(imap.UIDSet)
	}
	for i := range c.Not {
		s.staticCriteria(&c.Not[i])
	}
	for i := range c.Or {
		s.staticCriteria(&c.Or[i][0])
		s.staticCriteria(&c.Or[i][1])
	}
}

// lazyRaw reads the source of a message once, when a criterion needs it.
type lazyRaw struct {
	store *Store
	id    string
	raw   []byte
	read  bool
}

func (l *lazyRaw) entity() *gomessage.Entity {
	if !l.read {
		l.raw, _ = l.store.Raw(l.id)
		l.read = true
	}
	e, _ := gomessage.Read(bytes.NewReader(l.raw))
	if e == nil {
		e, _ = gomessage.New(gomessage.Header{}, bytes.NewReader(nil))
	}
	return e
}

func (s *imapSession) match(seq uint32, m *imapSnapshot, c *imap.SearchCriteria, raw *lazyRaw) bool {
	for _, set := range c.SeqNum {
		if !set.Contains(seq) {
			return false
		}
	}
	for _, set := range c.UID {
		if !set.Contains(imap.UID(m.UID)) {
			return false
		}
	}
	if !matchDate(m.ReceivedAt, c.Since, c.Before) {
		return false
	}
	for _, f := range c.Flag {
		if !slices.Contains(m.flags, canonicalFlag(f)) {
			return false
		}
	}
	for _, f := range c.NotFlag {
		if slices.Contains(m.flags, canonicalFlag(f)) {
			return false
		}
	}
	if c.Larger != 0 && m.Size <= c.Larger || c.Smaller != 0 && m.Size >= c.Smaller {
		return false
	}
	if len(c.Header) > 0 || !c.SentSince.IsZero() || !c.SentBefore.IsZero() {
		h := gomail.Header{Header: raw.entity().Header}
		for _, hc := range c.Header {
			if !matchFields(h.FieldsByKey(hc.Key), hc.Value) {
				return false
			}
		}
		if !c.SentSince.IsZero() || !c.SentBefore.IsZero() {
			t, err := h.Date()
			if err != nil || !matchDate(t, c.SentSince, c.SentBefore) {
				return false
			}
		}
	}
	for _, text := range c.Text {
		if !matchEntity(raw.entity(), text, true) {
			return false
		}
	}
	for _, body := range c.Body {
		if !matchEntity(raw.entity(), body, false) {
			return false
		}
	}
	for i := range c.Not {
		if s.match(seq, m, &c.Not[i], raw) {
			return false
		}
	}
	for i := range c.Or {
		if !s.match(seq, m, &c.Or[i][0], raw) && !s.match(seq, m, &c.Or[i][1], raw) {
			return false
		}
	}
	return true
}

// matchDate compares the days only, as IMAP does.
func matchDate(t, since, before time.Time) bool {
	t = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	return (since.IsZero() || !t.Before(since)) && (before.IsZero() || t.Before(before))
}

func matchFields(fields gomessage.HeaderFields, pattern string) bool {
	if pattern == "" {
		return fields.Len() > 0
	}
	pattern = strings.ToLower(pattern)
	for fields.Next() {
		if v, _ := fields.Text(); strings.Contains(strings.ToLower(v), pattern) {
			return true
		}
	}
	return false
}

// matchEntity looks for pattern in the text parts of e (and its headers
// with includeHeader).
func matchEntity(e *gomessage.Entity, pattern string, includeHeader bool) bool {
	if pattern == "" {
		return true
	}
	if includeHeader && matchFields(e.Header.Fields(), pattern) {
		return true
	}
	if mr := e.MultipartReader(); mr != nil {
		for {
			part, err := mr.NextPart()
			if err != nil {
				return false
			}
			if matchEntity(part, pattern, includeHeader) {
				return true
			}
		}
	}
	t, _, err := e.Header.ContentType()
	if err != nil || !strings.HasPrefix(t, "text/") && !strings.HasPrefix(t, "message/") {
		return false
	}
	buf, err := io.ReadAll(e.Body)
	return err == nil && bytes.Contains(bytes.ToLower(buf), bytes.ToLower([]byte(pattern)))
}
