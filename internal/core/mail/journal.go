package mail

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// LogFile is the activity log of the servers, in MAIL_DIR: one line per
// event (connection, message kept, login, error), starting with its time
// in RFC 3339. The dashboard shows it with the logs of the containers.
const LogFile = "mail.log"

// maxLogBytes is the size past which the log is moved to mail.log.1,
// replacing the previous one.
const maxLogBytes = 5 << 20

// Journal writes the activity log of a messages directory. A nil Journal
// writes nothing.
type Journal struct {
	path string
	mu   sync.Mutex
}

// NewJournal returns the journal of the messages directory dir.
func NewJournal(dir string) *Journal { return &Journal{path: filepath.Join(dir, LogFile)} }

// Printf adds a line, best effort: the servers run on without their log.
func (j *Journal) Printf(format string, args ...any) {
	if j == nil {
		return
	}
	msg := strings.Join(strings.Fields(strings.ReplaceAll(fmt.Sprintf(format, args...), "\n", " ")), " ")
	line := time.Now().Format(time.RFC3339Nano) + " " + msg + "\n"
	j.mu.Lock()
	defer j.mu.Unlock()
	if info, err := os.Stat(j.path); err == nil && info.Size()+int64(len(line)) > maxLogBytes {
		_ = os.Rename(j.path, j.path+".1")
	}
	// The log names the senders and recipients: the user's only
	f, err := os.OpenFile(j.path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	_, _ = f.WriteString(line)
	_ = f.Close()
}
