//go:build !windows

package wsl2

import "syscall"

// hiddenSysProcAttr is a no-op on non-Windows platforms, where the native
// WSL2 backend is never used (Code Sandbox keeps Lima there).
func hiddenSysProcAttr() *syscall.SysProcAttr { return nil }

// Distro mirrors the Windows registration type for cross-platform callers.
type Distro struct {
	Name       string
	BasePath   string
	Version    uint32
	DefaultUID uint32
	Flags      uint32
	DefaultEnv []string
}

// DistroRegistrations has nothing to enumerate outside Windows.
func DistroRegistrations() ([]Distro, error) { return nil, nil }

// ReadDistroRegistration never finds a distribution outside Windows.
func ReadDistroRegistration(distroName string) (Distro, bool, error) {
	return Distro{}, false, nil
}

// computeServiceInstalled is false outside Windows: there is no Host
// Compute Service there.
func computeServiceInstalled() bool { return false }
