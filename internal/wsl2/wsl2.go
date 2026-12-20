// Package wsl2 mirrors Code Sandbox's native WSL2 backend (its runutil
// package): managing per-sandbox WSL distributions directly through
// wsl.exe, instead of running Lima's WSL2 driver. This is the Windows half
// of Code Sandbox's dual backend (IsWSLCommand on Windows, IsLimaCommand on
// macOS/Linux). It lives alongside the existing Lima backend rather than
// replacing it, exactly as Code Sandbox keeps both.
package wsl2

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// IsWSLCommand reports whether the current platform uses Code Sandbox's
// native WSL2 backend (wsl.exe). Only Windows does; macOS and Linux keep the
// Lima backend, mirroring Code Sandbox's IsWSLCommand / IsLimaCommand split.
func IsWSLCommand() bool {
	return runtime.GOOS == "windows"
}

// IsLimaCommand is the inverse of IsWSLCommand, matching Code Sandbox's
// IsLimaCommand predicate.
func IsLimaCommand() bool {
	return !IsWSLCommand()
}

// wslExecutable returns the wsl.exe to invoke. Code Sandbox requires the
// trusted System32 wsl.exe and refuses a reparse point standing in for it.
func wslExecutable() (string, error) {
	sysroot := os.Getenv("SystemRoot")
	if sysroot == "" {
		sysroot = `C:\Windows`
	}
	path := sysroot + `\System32\wsl.exe`
	st, err := os.Lstat(path)
	if err != nil {
		return "", errors.New("trusted System32 wsl.exe is unavailable or is a reparse point")
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("trusted System32 wsl.exe is unavailable or is a reparse point")
	}
	return path, nil
}

// command builds an exec.Cmd for wsl.exe with the given arguments. The
// window is hidden, matching the owner-process model used by the rest of the
// host-side launchers.
func command(args ...string) (*exec.Cmd, error) {
	exe, err := wslExecutable()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(exe, args...)
	cmd.SysProcAttr = hiddenSysProcAttr()
	return cmd, nil
}

// RunCommand runs a raw wsl.exe command (for example --status, --terminate,
// --unregister) and returns its combined output. Errors from wsl.exe are
// returned as-is so callers can branch on the exit behaviour.
func RunCommand(args ...string) (string, error) {
	cmd, err := command(args...)
	if err != nil {
		return "", err
	}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// RunCommandOutput runs wsl.exe and returns its stdout. It is the direct
// equivalent of Code Sandbox's runutil.RunCommandOutput.
func RunCommandOutput(args ...string) (string, error) {
	cmd, err := command(args...)
	if err != nil {
		return "", err
	}
	out, err := cmd.Output()
	return string(out), err
}

// DistroCommand runs a command inside a named distribution via
// `wsl.exe -d <distro> -- <cmd...>`, the guest execution path Code Sandbox
// uses instead of Lima's SSH hostagent.
func DistroCommand(distro string, cmdline ...string) (string, error) {
	args := []string{"-d", distro, "--"}
	args = append(args, cmdline...)
	return RunCommandOutput(args...)
}

// ShellQuote quotes a value for a POSIX shell, matching the intent of Code
// Sandbox's runutil.ShellQuote when building guest command lines.
func ShellQuote(s string) string {
	if s == "" {
		return "''"
	}
	if strings.IndexFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' ||
			r == '_' || r == '-' || r == '.' || r == '/' || r == ':' || r == '@' || r == '%' || r == '+' || r == ',')
	}) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
