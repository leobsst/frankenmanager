// Command frankenmanager-agent is the executable of FrankenManager.app, the
// macOS app shipped next to the CLI:
//
//	frankenmanager/
//	    frankenmanager                      <- the real CLI
//	    FrankenManager.app/Contents/MacOS/
//	        frankenmanager-agent            <- this program
//
// The background items started by FrankenManager (the LAN DNS watcher's
// LaunchAgent) run through it so that macOS attributes them to the app and
// shows "FrankenManager" in Login Items, instead of the name on the code
// signing certificate. It only replaces itself with the CLI, with the same
// arguments; opened without any (a double click, `open -a FrankenManager`),
// with `dashboard`: the dashboard opens in the browser, signed in.
package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// cliName is the CLI next to the app.
const cliName = "frankenmanager"

// cliPath returns the CLI of the bundle holding the app whose executable is
// exe: four levels up from its real path (MacOS, Contents, the app, then the
// bundle directory), like the C launcher.
func cliPath(exe string) (string, error) {
	real, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(real) {
		return "", errors.New("executable path is not absolute: " + real)
	}
	dir := real
	for range 4 {
		dir = filepath.Dir(dir)
	}
	return filepath.Join(dir, cliName), nil
}

// cliArgs are the arguments of the CLI for the arguments of the app (args[0]
// its path): the same, or `dashboard` when the app is opened as an app,
// without any (older macOS add a -psn_ process serial number).
func cliArgs(args []string) []string {
	if len(args) < 2 || len(args) == 2 && strings.HasPrefix(args[1], "-psn_") {
		return []string{"dashboard"}
	}
	return args[1:]
}

func main() {
	os.Exit(run(os.Args, os.Stderr))
}
