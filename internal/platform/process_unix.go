//go:build !windows

package platform

import (
	"context"
	"errors"
	"os/exec"
	"syscall"
)

// ProcessAlive reports whether pid runs. A process of another user
// (EPERM) is alive too.
func ProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// Terminate sends SIGTERM to pid.
func Terminate(pid int) error { return syscall.Kill(pid, syscall.SIGTERM) }

// Detach makes cmd outlive this process, in its own session (setsid).
func Detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

// Shell returns the command running line in the shell of the system, in a
// process group of its own (see TerminateTree).
func Shell(ctx context.Context, line string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", line)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd
}

// TerminateTree asks a process of Shell and the ones it started to stop.
func TerminateTree(pid int) error { return syscall.Kill(-pid, syscall.SIGTERM) }

// KillTree kills what remains of a process of Shell and of the ones it
// started.
func KillTree(pid int) { _ = syscall.Kill(-pid, syscall.SIGKILL) }
