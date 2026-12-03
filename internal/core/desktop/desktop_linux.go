package desktop

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// A dialog of zenity when there is a display, otherwise a notification with
// two actions (notify-send of libnotify 0.7.9 or later, through D-Bus).

func graphical() bool { return os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "" }

func sessionBus() bool {
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") != "" {
		return true
	}
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(dir, "bus"))
	return err == nil
}

func has(tool string) bool {
	_, err := exec.LookPath(tool)
	return err == nil
}

func wait(ctx context.Context) int {
	if dl, ok := ctx.Deadline(); ok {
		return max(int(time.Until(dl).Seconds()), 1)
	}
	return 600
}

func ask(ctx context.Context, q Question) (bool, error) {
	if graphical() && has("zenity") {
		cmd := exec.CommandContext(ctx, "zenity", "--question", "--title="+q.Title, "--text="+q.Message,
			"--ok-label="+q.Allow, "--cancel-label="+q.Deny, "--default-cancel", "--no-markup",
			"--timeout="+strconv.Itoa(wait(ctx)))
		err := cmd.Run()
		var exit *exec.ExitError
		switch {
		case err == nil:
			return true, nil
		case errors.As(err, &exit) && exit.ExitCode() == 1:
			return false, nil
		case errors.As(err, &exit) && exit.ExitCode() == 5:
			return false, ErrNoAnswer
		}
		return false, ErrUnavailable
	}
	if sessionBus() && has("notify-send") {
		cmd := exec.CommandContext(ctx, "notify-send", "--app-name="+q.Title, "--urgency=critical",
			"--expire-time="+strconv.Itoa(wait(ctx)*1000), "--wait",
			"--action=allow="+q.Allow, "--action=deny="+q.Deny, q.Title, q.Message)
		out, err := cmd.Output()
		if err != nil {
			// An older notify-send, without --action
			return false, ErrUnavailable
		}
		switch strings.TrimSpace(string(out)) {
		case "allow":
			return true, nil
		case "deny":
			return false, nil
		}
		return false, ErrNoAnswer
	}
	return false, ErrUnavailable
}

func available() bool {
	return graphical() && has("zenity") || sessionBus() && has("notify-send")
}
