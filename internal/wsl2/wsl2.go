package wsl2

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"regexp"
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

// ErrUnavailable is returned where the host has no WSL2 to run a
// distribution on: no wsl.exe, the optional component not enabled, or no
// version 2 kernel. Callers on Windows fall back to the Lima backend.
var ErrUnavailable = errors.New("WSL2 在此系统上不可用：请启用“适用于 Linux 的 Windows 子系统”并安装 WSL2 内核（wsl --install），或改用 Lima 后端")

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

// NewCommand builds an exec.Cmd for wsl.exe with the given arguments. The
// console window is hidden, matching the owner-process model used by the rest
// of the host-side launchers. Shell is the exception: its input and output
// stay with the caller's console.
func NewCommand(args ...string) (*exec.Cmd, error) {
	exe, err := wslExecutable()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(exe, args...)
	cmd.SysProcAttr = hiddenSysProcAttr()
	return cmd, nil
}

// command builds a hidden wsl.exe process.
func command(args ...string) (*exec.Cmd, error) {
	return NewCommand(args...)
}

// RunCommand runs a raw wsl.exe command (for example --import, --terminate,
// --unregister) and returns its combined output as UTF-8. Errors from
// wsl.exe are returned as-is so callers can branch on the exit behaviour.
func RunCommand(args ...string) (string, error) {
	cmd, err := command(args...)
	if err != nil {
		return "", err
	}
	out, err := cmd.CombinedOutput()
	return string(decodeOutput(out)), err
}

// RunCommandOutput runs wsl.exe and returns its stdout as UTF-8. A failed
// command has its stderr appended, so the error is explained where it
// happened. It is the direct equivalent of Code Sandbox's
// runutil.RunCommandOutput.
func RunCommandOutput(args ...string) (string, error) {
	cmd, err := command(args...)
	if err != nil {
		return "", err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil && stderr.Len() > 0 {
		out = append(out, stderr.Bytes()...)
	}
	return string(decodeOutput(out)), err
}

// DistroCommand runs a command inside a named distribution via
// `wsl.exe -d <distro> -- <cmd...>`, the guest execution path Code Sandbox
// uses instead of Lima's SSH hostagent. The command's output is returned as
// it was written.
func DistroCommand(distro string, cmdline ...string) (string, error) {
	return RunCommandOutput(Exec(distro, cmdline...)...)
}

// Available reports whether a distribution can be started on this host:
// wsl.exe answers --status, and the Host Compute Service that runs WSL2
// virtual machines is installed. A machine can have distributions registered
// and no compute service to start them on (wsl.exe then fails with
// HCS_E_SERVICE_NOT_AVAILABLE); Lima stays the backend there.
func Available() bool {
	if !IsWSLCommand() {
		return false
	}
	if _, err := RunCommandOutput("--status"); err != nil {
		return false
	}
	return computeServiceInstalled()
}

var versionRe = regexp.MustCompile(`([0-9]+)\.([0-9]+)\.([0-9]+)`)

// Version returns the WSL version wsl.exe reports, as "major.minor.patch",
// or empty where it does not say.
func Version() string {
	out, err := RunCommandOutput("--version")
	if err != nil {
		return ""
	}
	m := versionRe.FindStringSubmatch(out)
	if m == nil {
		return ""
	}
	return m[0]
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
