package cli

import (
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/leobsst/frankenmanager/internal/core/desktop"
	"github.com/leobsst/frankenmanager/internal/i18n"
	"github.com/leobsst/frankenmanager/internal/platform"
)

// updateLog is the output of the last update installed from the dashboard,
// in the data directory.
const updateLog = "update.log"

// rootPath is the PATH of the update on Linux, the usual one of sudo: pkexec
// gives no better.
const rootPath = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

// installUpdate runs `frankenmanager update` as root, once the user of this
// machine gave an administrator password in a window of their session: what
// the dashboard installs an update with. version is the one announced.
//
// The update stops and starts the server and this daemon again: it goes on
// without it, and returns here only when the daemon was not replaced.
func installUpdate(dir, version string) error {
	exe, err := platform.Executable()
	if err != nil {
		return err
	}
	command, err := updateAsRoot(exe, dir)
	if err != nil {
		return err
	}
	out, code, err := desktop.RunAsAdmin(i18n.Tf("FrankenManager wants to install version %s.", version),
		filepath.Join(dir, updateLog), command)
	switch {
	case errors.Is(err, desktop.ErrDenied):
		return i18n.NewError("Update cancelled: the administrator password was not given.")
	case errors.Is(err, desktop.ErrUnavailable):
		return i18n.NewError("The administrator password cannot be asked on this machine.")
	case err != nil:
		return err
	case code != 0:
		return errors.New(updateFailure(out))
	}
	return nil
}

// updateAsRoot is the command of the update, with the variables sudo would
// set: what it does as the user (the server, the daemon, the files of the data
// directory) needs to know who they are.
func updateAsRoot(exe, dir string) ([]string, error) {
	u, err := user.Current()
	if err != nil {
		return nil, err
	}
	path := rootPath
	if runtime.GOOS == "darwin" {
		// Like sudo on macOS. The daemon started by the update gets it back.
		path = os.Getenv("PATH")
	}
	// The messages in the language of this user, root having its own. Not
	// FRANKENMANAGER_LANG: the next daemon may inherit it, and would not
	// follow CLI_LANGUAGE any more.
	lang, _, _ := strings.Cut(i18n.System(), "@")
	if lang != "" && !strings.Contains(lang, ".") {
		lang += ".UTF-8"
	}
	return []string{"/usr/bin/env",
		"SUDO_UID=" + u.Uid, "SUDO_GID=" + u.Gid, "SUDO_USER=" + u.Username,
		"HOME=" + u.HomeDir, "PATH=" + path,
		platform.DataDirEnv + "=" + dir, "LANG=" + lang,
		exe, "--no-update-check", "update"}, nil
}

// updateFailure is what went wrong in the output of a failed update: its
// first error line, otherwise its last line.
func updateFailure(out string) string {
	prefixes := []string{"ERROR:", strings.TrimSpace(i18n.Tf("ERROR: %s", ""))}
	last := ""
	for line := range strings.Lines(out) {
		line = strings.TrimSpace(line)
		for _, prefix := range prefixes {
			if msg, ok := strings.CutPrefix(line, prefix); ok {
				return strings.TrimSpace(msg)
			}
		}
		if line != "" {
			last = line
		}
	}
	if last == "" {
		return i18n.T("The update failed.")
	}
	return last
}
