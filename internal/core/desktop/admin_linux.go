package desktop

import (
	"errors"
	"os"
	"os/exec"

	"github.com/leobsst/frankenmanager/internal/platform"
)

// The exit codes of pkexec itself.
const (
	pkexecDismissed     = 126
	pkexecNotAuthorized = 127
)

// underSystemd reports whether this process is in a systemd unit: the
// processes it starts end with the unit, unless they get a scope of their own.
func underSystemd() bool { return os.Getenv("INVOCATION_ID") != "" }

func runAsAdmin(_, logPath string, command []string) (string, int, error) {
	log, err := os.Create(logPath)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = log.Close() }()
	args := append([]string{"pkexec", "--disable-internal-agent"}, command...)
	if underSystemd() {
		args = append([]string{"systemd-run", "--user", "--scope", "--quiet"}, args...)
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdout, cmd.Stderr = log, log
	platform.Detach(cmd)
	err = cmd.Run()
	data, _ := os.ReadFile(logPath)
	var exit *exec.ExitError
	switch {
	case err == nil:
		return string(data), 0, nil
	case !errors.As(err, &exit):
		return "", 0, ErrUnavailable
	case exit.ExitCode() == pkexecDismissed || exit.ExitCode() == pkexecNotAuthorized:
		return "", 0, ErrDenied
	}
	return string(data), exit.ExitCode(), nil
}

func canRunAsAdmin() bool {
	return graphical() && has("pkexec") && (!underSystemd() || has("systemd-run"))
}
