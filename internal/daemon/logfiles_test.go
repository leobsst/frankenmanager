package daemon

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// drain returns the lines sent so far.
func drain(lines chan LogLine) []LogLine {
	var out []LogLine
	for {
		select {
		case l := <-lines:
			out = append(out, l)
		default:
			return out
		}
	}
}

func TestFileReader(t *testing.T) {
	path := filepath.Join(t.TempDir(), "worker-3_00.log")
	if err := os.WriteFile(path, []byte("one\ntwo\nthree\nfour\nhalf"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	info, _ := f.Stat()
	lines := make(chan LogLine, 16)
	r := &fileReader{ctx: context.Background(), source: "worker-3_00", lines: lines}

	// The last lines, the one not ended yet left for later
	off := r.tail(f, info, 2)
	got := drain(lines)
	if len(got) != 2 || got[0].Line != "three" || got[1].Line != "four" || !got[0].Time.Before(got[1].Time) {
		t.Fatalf("tail: %+v", got)
	}

	// The end of the line, then the next ones, each later than the one before
	w, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.WriteString(" done\nfive\n")
	_ = w.Close()
	r.read(f, off)
	got = drain(lines)
	if len(got) != 2 || got[0].Line != "half done" || got[1].Line != "five" {
		t.Fatalf("read: %+v", got)
	}
	if !got[1].Time.After(got[0].Time) {
		t.Errorf("times not increasing: %v, %v", got[0].Time, got[1].Time)
	}
}

func TestFileReaderTimed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mail.log")
	if err := os.WriteFile(path, []byte("2026-12-10T09:00:00.5+01:00 smtp: connection from 127.0.0.1:5000\nno time\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	info, _ := f.Stat()
	lines := make(chan LogLine, 4)
	(&fileReader{ctx: context.Background(), source: MailLogSource, timed: true, lines: lines}).tail(f, info, 10)
	got := drain(lines)
	want, _ := time.Parse(time.RFC3339Nano, "2026-12-10T09:00:00.5+01:00")
	if len(got) != 2 || got[0].Line != "smtp: connection from 127.0.0.1:5000" || !got[0].Time.Equal(want) {
		t.Fatalf("timed: %+v", got)
	}
	if got[1].Line != "no time" || !got[1].Time.After(got[0].Time) {
		t.Errorf("untimed line: %+v", got[1])
	}
}
