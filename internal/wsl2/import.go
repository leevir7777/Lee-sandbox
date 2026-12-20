package wsl2

import (
	"fmt"
	"strings"
)

// ImportInPlace imports a distribution from an existing ext4 VHDX without
// copying it, the exact mechanism Code Sandbox uses
// (`wsl.exe --import-in-place <distro> <vhdx>`). The VHDX must be a valid
// ext4 filesystem image.
func ImportInPlace(distroName, vhdxPath string) (string, error) {
	return RunCommand("--import-in-place", distroName, vhdxPath)
}

// Terminate shuts down a distribution, releasing its VHDX for mutation
// (--terminate). Matching Code Sandbox's lifecycle handling.
func Terminate(distroName string) (string, error) {
	return RunCommand("--terminate", distroName)
}

// Unregister removes a distribution's registration (--unregister). It does
// not delete the underlying VHDX, which lives in the sandbox storage dir.
func Unregister(distroName string) (string, error) {
	return RunCommand("--unregister", distroName)
}

// Status returns the distribution's status line (--status), or empty when
// the distribution is not running.
func Status(distroName string) (string, error) {
	return RunCommandOutput("--status", distroName)
}

// IsRunning reports whether a distribution is currently running, based on
// --status output (a running distribution prints a status line).
func IsRunning(distroName string) (bool, error) {
	out, err := Status(distroName)
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(out) != "", nil
}

// ListVerbose returns the full `wsl.exe --list --verbose` output, used to
// discover running distributions and their versions.
func ListVerbose() (string, error) {
	return RunCommandOutput("--list", "--verbose")
}

// InstalledDistro returns true when a distribution with the given name is
// registered, matching Code Sandbox's registration lookup.
func InstalledDistro(distroName string) (bool, error) {
	_, ok, err := ReadDistroRegistration(distroName)
	if err != nil {
		return false, err
	}
	return ok, nil
}

// Exec builds the argument vector to run a command inside a distribution
// (`wsl.exe -d <distro> -- <cmdline...>`), returning it for callers that need
// to attach stdin or control the process lifetime themselves.
func Exec(distroName string, cmdline ...string) []string {
	args := []string{"-d", distroName, "--"}
	return append(args, cmdline...)
}

// VersionString is a human-readable description of this backend for
// diagnostics and error messages.
func VersionString() string {
	return fmt.Sprintf("native wsl2 backend (distro prefix %q)", "lee-sandbox-")
}
