package cron

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	// LogDir is the directory of the logs, in the data directory: one file
	// per task, whose lines start with their time in RFC 3339. The
	// dashboard shows them with the logs of the containers.
	LogDir = "cron/logs"
	// maxLogBytes is the size past which a log is moved to <name>.1,
	// replacing the previous one.
	maxLogBytes = 5 << 20
	// maxOutput is how much of the end of the output of a run is kept with
	// it.
	maxOutput = 64 << 10
)

// Source returns the source of a task in the logs, also the name of its
// log file without .log.
func Source(id int64) string { return "cron-" + strconv.FormatInt(id, 10) }

// output receives what a run writes: its end is kept for the run, its
// lines go to the log of the task, best effort.
type output struct {
	tail []byte
	line []byte // a line not ended yet
	path string
}

func (o *output) Write(p []byte) (int, error) {
	o.tail = append(o.tail, p...)
	// Cut once it doubles rather than on each write
	if len(o.tail) > 2*maxOutput {
		o.tail = append(o.tail[:0], o.tail[len(o.tail)-maxOutput:]...)
	}
	o.line = append(o.line, p...)
	i := bytes.LastIndexByte(o.line, '\n')
	switch {
	case i >= 0:
		o.log(strings.Split(string(o.line[:i]), "\n")...)
		o.line = append(o.line[:0], o.line[i+1:]...)
	case len(o.line) > maxOutput:
		o.flush()
	}
	return len(p), nil
}

// flush logs the line not ended yet.
func (o *output) flush() {
	if len(o.line) > 0 {
		o.log(string(o.line))
		o.line = o.line[:0]
	}
}

// text is the end of the output, from the start of a line when it is cut.
func (o *output) text() string {
	tail := o.tail
	if len(tail) > maxOutput {
		tail = tail[len(tail)-maxOutput:]
		if i := bytes.IndexByte(tail, '\n'); i >= 0 {
			tail = tail[i+1:]
		}
	}
	return strings.ToValidUTF8(string(tail), "�")
}

// log adds lines to the log of the task.
func (o *output) log(lines ...string) {
	var b strings.Builder
	now := time.Now().Format(time.RFC3339Nano)
	for _, l := range lines {
		b.WriteString(now + " " + strings.TrimRight(l, "\r") + "\n")
	}
	if info, err := os.Stat(o.path); err == nil && info.Size()+int64(b.Len()) > maxLogBytes {
		_ = os.Rename(o.path, o.path+".1")
	}
	// The output may hold anything: the user's only
	if err := os.MkdirAll(filepath.Dir(o.path), 0o700); err != nil {
		return
	}
	f, err := os.OpenFile(o.path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	_, _ = f.WriteString(b.String())
	_ = f.Close()
}
