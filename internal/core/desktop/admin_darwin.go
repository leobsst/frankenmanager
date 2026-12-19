package desktop

import (
	"bytes"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/leobsst/frankenmanager/internal/platform"
)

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

// adminScript runs a command as root after the password window of macOS. Its
// arguments come quoted one by one, never in the source of the script.
const adminScript = `on run argv
	set c to ""
	repeat with i from 2 to count of argv
		set c to c & quoted form of (item i of argv) & " "
	end repeat
	return do shell script c & "2>&1; echo ` + exitMarker + `$?" with prompt (item 1 of argv) with administrator privileges without altering line endings
end run`

func runAsAdmin(prompt, logPath string, command []string) (string, int, error) {
	log, err := os.Create(logPath)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = log.Close() }()
	cmd := exec.Command("/usr/bin/osascript", append([]string{"-e", adminScript, prompt}, command...)...)
	// Files rather than pipes, and a session of its own: the command goes on
	// when this process ends
	errLog, err := os.CreateTemp("", "frankenmanager-admin-*")
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = errLog.Close(); _ = os.Remove(errLog.Name()) }()
	cmd.Stdout, cmd.Stderr = log, errLog
	platform.Detach(cmd)
	if err := cmd.Run(); err != nil {
		msg, _ := os.ReadFile(errLog.Name())
		if bytes.Contains(msg, []byte("(-128)")) {
			return "", 0, ErrDenied
		}
		if text := strings.TrimSpace(string(msg)); text != "" {
			return "", 0, &adminError{text}
		}
		return "", 0, err
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		return "", 0, err
	}
	output, code, ok := splitExit(string(data))
	if !ok {
		return output, 0, ErrUnavailable
	}
	return output, code, nil
}

// adminError is what osascript answers when it fails.
type adminError struct{ msg string }

func (e *adminError) Error() string { return e.msg }

func canRunAsAdmin() bool { return available() }
