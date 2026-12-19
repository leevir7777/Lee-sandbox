package claudeinject

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// DesktopInstall describes a located Claude Desktop installation on the host.
type DesktopInstall struct {
	// Exe is the absolute path of the Claude Desktop executable to spawn.
	Exe string
	// ResourcesDir is the directory that contains app.asar (the Electron
	// resources root).
	ResourcesDir string
	// Asar is the resolved ASAR location for this install.
	Asar ASAR
}

// Locate finds the native Claude Desktop install on the current host, matching
// the paths Code Sandbox supports. It returns an error when no install is
// found so the launcher can direct the user to install it.
//
// Windows installs (Squirrel/EXE and MSIX/Store) live in different roots; both
// are probed. Only Windows and darwin are supported by the split SDK, mirroring
// split-sdk.cjs splitDesktopPlatformSupported().
func Locate() (*DesktopInstall, error) {
	switch runtime.GOOS {
	case "windows":
		return locateWindows()
	case "darwin":
		return locateDarwin()
	default:
		return nil, fmt.Errorf("Claude Desktop injection is supported on Windows and macOS only (platform %q)", runtime.GOOS)
	}
}

// locateWindows probes the two Windows install roots: the Squirrel/EXE install
// under %LOCALAPPDATA%\AnthropicClaude\app-*\ and the MSIX/Store install under
// %LOCALAPPDATA%\Microsoft\WindowsApps or Program Files\WindowsApps.
func locateWindows() (*DesktopInstall, error) {
	localAppData := os.Getenv("LOCALAPPDATA")
	if localAppData == "" {
		return nil, fmt.Errorf("LOCALAPPDATA is not set; cannot locate Claude Desktop")
	}

	// Squirrel/EXE install: %LOCALAPPDATA%\AnthropicClaude\app-<version>\claude.exe
	// and resources at app-<version>\resources\app.asar. The packaged executable
	// is lowercase "claude.exe" (the capitalized "Claude.exe" is only the
	// Squirrel execution stub at the install root); Go's filepath.Glob is
	// case-sensitive on Windows, so the pattern must match the real filename.
	squirrelRoot := filepath.Join(localAppData, "AnthropicClaude")
	if exe := firstMatch(filepath.Join(squirrelRoot, "app-*", "claude.exe")); exe != "" {
		resources := filepath.Join(filepath.Dir(exe), "resources")
		return newInstall(exe, resources)
	}

	// MSIX/Store install: %LOCALAPPDATA%\Microsoft\WindowsApps\Claude.exe is an
	// execution alias; the real package is under Program Files\WindowsApps.
	// The alias cannot be patched, so prefer resolving the real package path.
	for _, root := range msixRoots() {
		if resources := firstMatch(filepath.Join(root, "app", "resources")); resources != "" {
			exe := filepath.Join(filepath.Dir(resources), "claude.exe")
			if _, err := os.Stat(exe); err == nil {
				return newInstall(exe, resources)
			}
		}
	}

	return nil, fmt.Errorf("Claude Desktop not found under %s (Squirrel) or WindowsApps (MSIX)", squirrelRoot)
}

func msixRoots() []string {
	var roots []string
	if pf := os.Getenv("ProgramFiles"); pf != "" {
		roots = append(roots, filepath.Join(pf, "WindowsApps", "Claude_*_x64__pzs8sxrjxfjjc"))
	}
	return roots
}

// locateDarwin finds Claude Desktop at /Applications/Claude.app, resources at
// Contents/Resources/app.asar.
func locateDarwin() (*DesktopInstall, error) {
	app := "/Applications/Claude.app"
	exe := filepath.Join(app, "Contents", "MacOS", "Claude")
	if _, err := os.Stat(exe); err != nil {
		return nil, fmt.Errorf("Claude Desktop not found at %s", app)
	}
	resources := filepath.Join(app, "Contents", "Resources")
	return newInstall(exe, resources)
}

func newInstall(exe, resources string) (*DesktopInstall, error) {
	asar := DefaultASAR(resources)
	asar.Exe = exe
	if _, err := os.Stat(asar.Asar); err != nil {
		// The upstream may already be preserved (already patched); accept that.
		if _, upErr := os.Stat(asar.Upstream); upErr != nil {
			return nil, fmt.Errorf("app.asar not found in %s", resources)
		}
	}
	return &DesktopInstall{Exe: exe, ResourcesDir: resources, Asar: asar}, nil
}

// firstMatch returns the first path matching the glob pattern, or "".
func firstMatch(pattern string) string {
	matches, err := filepath.Glob(pattern)
	if err != nil || len(matches) == 0 {
		return ""
	}
	return matches[0]
}

// IsWindows reports whether the host is Windows (the split SDK supports
// win32+x64 and darwin+arm64 only).
func IsWindows() bool {
	return runtime.GOOS == "windows"
}
