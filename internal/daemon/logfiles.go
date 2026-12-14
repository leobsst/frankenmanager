package daemon

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/leobsst/frankenmanager/internal/core/cron"
	"github.com/leobsst/frankenmanager/internal/core/mail"
	"github.com/leobsst/frankenmanager/internal/core/workers"
)

// The logs read from files rather than from Docker: the activity of the
// mail server, which runs in the daemon, the output of the workers and the
// one of the scheduled tasks. Each file is a source of its own: "mail",
// "worker-<id>_<process>", "cron-<id>".
const (
	// MailLogSource is the source of the mail server log.
	MailLogSource = "mail"
	// fileScan is how often the directories are listed for new files.
	fileScan = 3 * time.Second
	// filePoll is how often a file is read for new lines.
	filePoll = time.Second
	// tailBytes is how much of the end of a file its last lines are read from.
	tailBytes = 256 << 10
	// maxLineBytes cuts the longer lines.
	maxLineBytes = 16 << 10
	// goneAfter is how many polls a file may be missing before its
	// follower ends (a rotation leaves it missing for a moment).
	goneAfter = 5
)

// workerLogFile is a log file of a worker process, worker-<id>_<process>.log.
var workerLogFile = regexp.MustCompile(`^(worker-[0-9]+)_[0-9]+\.log$`)

// workerSource is a source of the logs of one worker, all its processes.
var workerSource = regexp.MustCompile(`^worker-[0-9]+$`)

// cronSource is a source of the logs of a scheduled task, also the name of
// its file without .log.
var cronSource = regexp.MustCompile(`^cron-[0-9]+$`)

// fileLog is a directory of log files.
type fileLog struct {
	dir string
	// source returns the source of a file of dir, "" for none
	source func(name string) string
	// timed: the lines start with their RFC 3339 time (else they get the
	// time they are read at)
	timed bool
}

// isFileSource reports whether a source given to the stream is read from
// files.
func isFileSource(name string) bool {
	return name == MailLogSource || workerSource.MatchString(name) || cronSource.MatchString(name)
}

// fileLogs returns the file logs of the sources names (every one when
// empty).
func fileLogs(ws *Workspace, names []string) []fileLog {
	mailLog := fileLog{dir: ws.Env.ResolveDir(mail.DirKey, mail.DefaultDir, ws.Dir), timed: true,
		source: func(name string) string {
			if name == mail.LogFile {
				return MailLogSource
			}
			return ""
		}}
	wanted := map[string]bool{}
	for _, n := range names {
		wanted[n] = true
	}
	workerLog := fileLog{dir: filepath.Join(ws.Env.ResolveDir("CADDY_DIR", "./caddy", ws.Dir), workers.LogDir),
		source: func(name string) string {
			m := workerLogFile.FindStringSubmatch(name)
			if m == nil || (len(wanted) > 0 && !wanted[m[1]]) {
				return ""
			}
			return strings.TrimSuffix(name, ".log")
		}}
	cronLog := fileLog{dir: filepath.Join(ws.Dir, filepath.FromSlash(cron.LogDir)), timed: true,
		source: func(name string) string {
			source, ok := strings.CutSuffix(name, ".log")
			if !ok || !cronSource.MatchString(source) || (len(wanted) > 0 && !wanted[source]) {
				return ""
			}
			return source
		}}
	var out []fileLog
	if len(names) == 0 || wanted[MailLogSource] {
		out = append(out, mailLog)
	}
	if len(names) == 0 || slices.ContainsFunc(names, workerSource.MatchString) {
		out = append(out, workerLog)
	}
	if len(names) == 0 || slices.ContainsFunc(names, cronSource.MatchString) {
		out = append(out, cronLog)
	}
	return out
}

// follow sends the lines of the files of l, the last tail ones of the
// files there at first, every line of those that come later, until ctx is
// done.
func (l fileLog) follow(ctx context.Context, tail int, lines chan<- LogLine) {
	var wg sync.WaitGroup
	defer wg.Wait()
	followed := map[string]bool{}
	gone := make(chan string)
	for first := true; ; first = false {
		entries, _ := os.ReadDir(l.dir)
		for _, e := range entries {
			name := e.Name()
			source := l.source(name)
			if source == "" || followed[name] {
				continue
			}
			followed[name] = true
			n := tail
			if !first {
				n = -1
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				followFile(ctx, l.dir, name, source, l.timed, n, lines)
				select {
				case gone <- name:
				case <-ctx.Done():
				}
			}()
		}
		timer := time.NewTimer(fileScan)
	wait:
		for {
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case name := <-gone:
				delete(followed, name)
			case <-timer.C:
				break wait
			}
		}
	}
}

// fileReader reads the lines of a log file as it grows, through a root on
// its directory: the workers write theirs in a directory of the containers,
// where a symbolic link could point anywhere.
type fileReader struct {
	ctx    context.Context
	source string
	timed  bool
	lines  chan<- LogLine
	last   time.Time // of the last line sent
	buf    []byte    // a line not ended yet
}

// followFile sends the lines of a file of dir until ctx is done or the
// file is gone. tail < 0 sends it whole.
func followFile(ctx context.Context, dir, name, source string, timed bool, tail int, lines chan<- LogLine) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return
	}
	defer func() { _ = root.Close() }()
	f, info := openLog(root, name)
	if f == nil {
		return
	}
	defer func() { _ = f.Close() }()
	r := &fileReader{ctx: ctx, source: source, timed: timed, lines: lines}
	var off int64
	if tail >= 0 {
		off = r.tail(f, info, tail)
	}
	missing := 0
	for {
		off = r.read(f, off)
		select {
		case <-ctx.Done():
			return
		case <-time.After(filePoll):
		}
		cur, err := f.Stat()
		if err != nil {
			return
		}
		now, err := root.Lstat(name)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			if missing++; missing > goneAfter {
				return
			}
		case err != nil:
			return
		case !os.SameFile(cur, now):
			// Rotated: the end of the former file, then the new one whole
			r.read(f, off)
			r.flush()
			next, _ := openLog(root, name)
			if next == nil {
				return
			}
			_ = f.Close()
			f, off, missing = next, 0, 0
		case cur.Size() < off:
			// Truncated
			off, missing = 0, 0
		default:
			missing = 0
		}
	}
}

// openLog opens a regular file of root, nil for anything else.
func openLog(root *os.Root, name string) (*os.File, os.FileInfo) {
	if info, err := root.Lstat(name); err != nil || !info.Mode().IsRegular() {
		return nil, nil
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, nil
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		_ = f.Close()
		return nil, nil
	}
	return f, info
}

// tail sends the last n lines of f, and returns where the next ones start.
// Without their own time, they get times just before the file changed.
func (r *fileReader) tail(f *os.File, info os.FileInfo, n int) int64 {
	end := info.Size()
	start := max(0, end-tailBytes)
	data := make([]byte, end-start)
	if _, err := f.ReadAt(data, start); err != nil && !errors.Is(err, io.EOF) {
		return end
	}
	// The line cut by the start, and the one not ended yet
	if start > 0 {
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			data = data[i+1:]
		}
	}
	last := bytes.LastIndexByte(data, '\n')
	if last < 0 {
		return end - int64(len(data))
	}
	lines := strings.Split(string(data[:last]), "\n")
	lines = lines[max(0, len(lines)-n):]
	for i, line := range lines {
		r.send(line, info.ModTime().Add(-time.Duration(len(lines)-1-i)*time.Microsecond))
	}
	return end - int64(len(data)-last-1)
}

// read sends the lines written to f from off, and returns where it stopped.
func (r *fileReader) read(f *os.File, off int64) int64 {
	chunk := make([]byte, 64<<10)
	for r.ctx.Err() == nil {
		n, err := f.ReadAt(chunk, off)
		off += int64(n)
		for data := chunk[:n]; len(data) > 0; {
			i := bytes.IndexByte(data, '\n')
			if i < 0 {
				r.buf = append(r.buf, data...)
				if len(r.buf) > maxLineBytes {
					r.flush()
				}
				break
			}
			r.buf = append(r.buf, data[:i]...)
			r.flush()
			data = data[i+1:]
		}
		if err != nil || n == 0 {
			break
		}
	}
	return off
}

// flush sends the line not ended yet.
func (r *fileReader) flush() {
	if len(r.buf) > 0 {
		r.send(string(r.buf), time.Time{})
		r.buf = r.buf[:0]
	}
}

// send sends a line with its own time when timed, else at (now when zero),
// each later than the one before: the dashboard keeps the lines of a
// source newer than the last it showed.
func (r *fileReader) send(line string, at time.Time) {
	line = strings.TrimRight(line, "\r")
	if len(line) > maxLineBytes {
		line = line[:maxLineBytes]
	}
	l := LogLine{Container: r.source, Line: line}
	if r.timed {
		if ts, rest, ok := strings.Cut(line, " "); ok {
			if t, err := time.Parse(time.RFC3339Nano, ts); err == nil {
				at, l.Line = t, rest
			}
		}
	}
	if at.IsZero() {
		at = time.Now()
	}
	if !at.After(r.last) {
		at = r.last.Add(time.Microsecond)
	}
	r.last, l.Time = at, at
	select {
	case r.lines <- l:
	case <-r.ctx.Done():
	}
}
