package desktop

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
)

// script shows a message box with Yes and No (the labels of Windows: the
// message ends with the question), No by default, in front of the other
// windows. The texts come in the environment, never in the script.
const script = `Add-Type -AssemblyName System.Windows.Forms
$r = [System.Windows.Forms.MessageBox]::Show($env:FM_ASK_TEXT, $env:FM_ASK_TITLE, 'YesNo', 'Warning', 'Button2', 'DefaultDesktopOnly')
if ($r -eq 'Yes') { 'fm:yes' } else { 'fm:no' }`

func ask(ctx context.Context, q Question) (bool, error) {
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Env = append(os.Environ(), "FM_ASK_TEXT="+q.Message, "FM_ASK_TITLE="+q.Title)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		return false, ErrUnavailable
	}
	switch strings.TrimSpace(stdout.String()) {
	case "fm:yes":
		return true, nil
	case "fm:no":
		return false, nil
	}
	return false, ErrUnavailable
}

func available() bool {
	_, err := exec.LookPath("powershell.exe")
	return err == nil
}
