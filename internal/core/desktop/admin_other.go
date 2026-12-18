//go:build !darwin && !linux

package desktop

func runAsAdmin(string, string, []string) (string, int, error) { return "", 0, ErrUnavailable }

func canRunAsAdmin() bool { return false }
