package desktop

import (
	"bytes"
	"context"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// script shows the dialog of osascript, every text passed as an argument
// (never in the source of the script). Deny is the default and the cancel
// button: Enter and Escape deny.
const script = `on run argv
	activate
	set r to display dialog (item 1 of argv) with title (item 2 of argv) buttons {item 4 of argv, item 3 of argv} default button (item 4 of argv) cancel button (item 4 of argv) with icon caution giving up after ((item 5 of argv) as integer)
	if gave up of r then return "fm:timeout"
	return "fm:" & (button returned of r)
end run`

func ask(ctx context.Context, q Question) (bool, error) {
	wait := 600
	if dl, ok := ctx.Deadline(); ok {
		wait = max(int(time.Until(dl).Seconds()), 1)
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/osascript", "-e", script,
		q.Message, q.Title, q.Allow, q.Deny, strconv.Itoa(wait))
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	out := strings.TrimSpace(stdout.String())
	switch {
	case err == nil && out == "fm:"+q.Allow:
		return true, nil
	case err == nil && out == "fm:timeout":
		return false, ErrNoAnswer
	case err == nil:
		return false, nil
	case strings.Contains(stderr.String(), "(-128)"):
		// The cancel button: Deny, Escape
		return false, nil
	}
	return false, ErrUnavailable
}

func available() bool {
	_, err := exec.LookPath("/usr/bin/osascript")
	return err == nil
}
