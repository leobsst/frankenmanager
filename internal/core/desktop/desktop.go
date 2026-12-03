// Package desktop asks the user of this machine a yes/no question in a
// dialog of their desktop session: the dashboard daemon (a LaunchAgent in
// the GUI session on macOS, a systemd user unit on Linux, a logon task on
// Windows) uses it to let a browser sign in without the password, on a click
// that a process outside that session (another account, a container) cannot
// make.
package desktop

import (
	"context"
	"errors"
)

// Question is a dialog: Message is the text, Allow and Deny the labels of
// its buttons, Deny being the default one (Enter, Escape).
type Question struct {
	Title   string
	Message string
	Allow   string
	Deny    string
}

// ErrNoAnswer is returned when the dialog closed without an answer: timed
// out, or ctx ended.
var ErrNoAnswer = errors.New("no answer")

// ErrUnavailable is returned when no dialog can be shown: no desktop session,
// or none of the tools that show one.
var ErrUnavailable = errors.New("no desktop session to show the question in")

// Ask shows q until the user answers or ctx ends: true when they chose
// Allow, false when they chose Deny, ErrNoAnswer without an answer.
func Ask(ctx context.Context, q Question) (bool, error) {
	allowed, err := ask(ctx, q)
	if ctx.Err() != nil {
		return false, ErrNoAnswer
	}
	return allowed, err
}

// Available reports whether Ask can show a dialog here, as far as the
// environment tells: a later Ask may still fail.
func Available() bool { return available() }
