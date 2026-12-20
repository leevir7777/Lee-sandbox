//go:build windows

package wsl2

import (
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// hiddenSysProcAttr hides the console window for wsl.exe child processes,
// mirroring host.HideCommandWindow used by the rest of the host side.
func hiddenSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
}

// Distro is a registered WSL distribution, as read from the Lxss registry.
type Distro struct {
	Name       string
	BasePath   string
	Version    uint32
	DefaultUID uint32
	Flags      uint32
	DefaultEnv []string
}

// DistroRegistrations enumerates every registered WSL distribution from the
// Lxss registry key, matching Code Sandbox's wslDistroRegistrations. The
// key path is the stable location wsl.exe itself reads.
func DistroRegistrations() ([]Distro, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Lxss`, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE)
	if err != nil {
		return nil, err
	}
	defer key.Close()

	names, err := key.ReadSubKeyNames(0)
	if err != nil {
		return nil, err
	}
	var distros []Distro
	for _, name := range names {
		sub, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Lxss\`+name, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		d := Distro{Name: name}
		// The subkey is a GUID; the distribution's name is its value.
		if v, _, err := sub.GetStringValue("DistributionName"); err == nil {
			d.Name = v
		}
		if v, _, err := sub.GetStringValue("BasePath"); err == nil {
			d.BasePath = strings.TrimSuffix(strings.TrimPrefix(v, `\\?\`), `\`)
		}
		if v, _, err := sub.GetIntegerValue("Version"); err == nil {
			d.Version = uint32(v)
		}
		if v, _, err := sub.GetIntegerValue("DefaultUid"); err == nil {
			d.DefaultUID = uint32(v)
		}
		if v, _, err := sub.GetIntegerValue("Flags"); err == nil {
			d.Flags = uint32(v)
		}
		if v, _, err := sub.GetStringsValue("DefaultEnvironment"); err == nil {
			d.DefaultEnv = v
		}
		sub.Close()
		distros = append(distros, d)
	}
	return distros, nil
}

// ReadDistroRegistration returns the registration for a named distribution,
// or ok=false when it is not registered. Matching Code Sandbox's
// readWSLDistroRegistration.
func ReadDistroRegistration(distroName string) (Distro, bool, error) {
	distros, err := DistroRegistrations()
	if err != nil {
		return Distro{}, false, err
	}
	for _, d := range distros {
		if SameWSLDistroName(d.Name, distroName) {
			return d, true, nil
		}
	}
	return Distro{}, false, nil
}

// computeServiceInstalled reports whether the Host Compute Service (vmcompute)
// is installed: WSL2's virtual machines run on it, and wsl.exe fails every
// start with HCS_E_SERVICE_NOT_AVAILABLE where it is not.
func computeServiceInstalled() bool {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\vmcompute`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	key.Close()
	return true
}
