package wsl2

import (
	"os/exec"
	"strings"
)

// StdioCommand builds a wsl.exe process whose console stays the caller's:
// for an interactive shell, whose input and output are the terminal.
func StdioCommand(args ...string) (*exec.Cmd, error) {
	exe, err := wslExecutable()
	if err != nil {
		return nil, err
	}
	return exec.Command(exe, args...), nil
}

// RunAsRoot runs a shell script as root in a distribution and returns its
// combined output. Provisioning needs root: the distribution's default
// account has no password to sudo with before it is made. The script goes
// in on standard input: a multi-line script on wsl.exe's command line is
// re-parsed twice before bash sees it, and its newlines and quotes need
// no quoting this way.
func RunAsRoot(distro, script string) (string, error) {
	cmd, err := command("-d", distro, "-u", "root", "--", "bash", "-s")
	if err != nil {
		return "", err
	}
	cmd.Stdin = strings.NewReader(script)
	out, err := cmd.CombinedOutput()
	return string(decodeOutput(out)), err
}

// SystemdReadyProbe is the script that reports whether systemd is PID 1's
// service manager in the distribution: its runtime directory exists only
// once it has. A distribution imported from an image without systemd, or
// before wsl.conf's [boot] systemd=true took effect, never has it.
const SystemdReadyProbe = "test -d /run/systemd/system"
