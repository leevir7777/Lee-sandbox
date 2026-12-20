package wsl2

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Import creates a distribution from a rootfs image, the way Code Sandbox
// ships its guest: `wsl.exe --import <distro> <dir> <image> --version 2`.
// image is a rootfs tar (plain or gzipped) or, with importInPlace, an ext4
// VHDX that is registered where it lies.
func Import(distroName, installDir, image string) (string, error) {
	if filepath.Ext(strings.ToLower(image)) == ".vhdx" {
		return ImportInPlace(distroName, image)
	}
	if err := os.MkdirAll(installDir, 0o700); err != nil {
		return "", fmt.Errorf("wsl2: create install dir: %w", err)
	}
	return RunCommand("--import", distroName, installDir, image, "--version", "2")
}

// ImportInPlace imports a distribution from an existing ext4 VHDX without
// copying it (`wsl.exe --import-in-place <distro> <vhdx>`). The VHDX must be
// a valid ext4 filesystem image.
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

// Registered lists the names of every registered distribution. Windows
// writes it as UTF-16LE whatever the locale; the names themselves are the
// only thing read.
func Registered() ([]string, error) {
	out, err := RunCommandOutput("--list", "--quiet")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, line := range strings.Split(out, "\n") {
		if name := strings.TrimSpace(line); name != "" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names, nil
}

// Running lists the names of the distributions that are running. wsl.exe
// answers with an error when none is, which is an empty list here. The state
// column of --list --verbose is localized, so it is not read.
func Running() ([]string, error) {
	out, err := RunCommandOutput("--list", "--running", "--quiet")
	if err != nil {
		// No distribution running: wsl.exe exits with its message on stdout.
		return nil, nil
	}
	var names []string
	for _, line := range strings.Split(out, "\n") {
		if name := strings.TrimSpace(line); name != "" {
			names = append(names, name)
		}
	}
	return names, nil
}

// IsRunning reports whether a distribution is currently running. Its name
// is matched the way WSL does: case-insensitively.
func IsRunning(distroName string) (bool, error) {
	running, err := Running()
	if err != nil {
		return false, err
	}
	for _, name := range running {
		if SameWSLDistroName(name, distroName) {
			return true, nil
		}
	}
	return false, nil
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
	return fmt.Sprintf("native wsl2 backend (distro prefix %q)", DistroPrefix)
}
