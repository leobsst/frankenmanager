package desktop

import (
	"errors"
	"strconv"
	"strings"
)

// ErrDenied is returned when the user closed the password window, or is not
// an administrator.
var ErrDenied = errors.New("administrator rights denied")

// RunAsAdmin runs command as root once the user of this machine gave an
// administrator password in a window of their desktop session, prompt telling
// what for (macOS). It returns the output and the exit code of command.
//
// The command outlives this process: it may replace the daemon that runs it.
// It is run as is, without shell nor environment of its own (see env(1)), and
// its output goes to logPath, a file this user can write.
func RunAsAdmin(prompt, logPath string, command []string) (output string, code int, err error) {
	return runAsAdmin(prompt, logPath, command)
}

// CanRunAsAdmin reports whether RunAsAdmin can ask here, as far as the
// environment tells.
func CanRunAsAdmin() bool { return canRunAsAdmin() }

// exitMarker precedes the exit code, on the last line of a captured output.
const exitMarker = "fm:exit:"

// splitExit separates an output from the exit code after exitMarker.
func splitExit(out string) (output string, code int, ok bool) {
	i := strings.LastIndex(out, exitMarker)
	if i < 0 {
		return out, 0, false
	}
	code, err := strconv.Atoi(strings.TrimSpace(out[i+len(exitMarker):]))
	return out[:i], code, err == nil
}
