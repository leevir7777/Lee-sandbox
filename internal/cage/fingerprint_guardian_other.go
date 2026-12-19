//go:build !windows

package cage

// EnumerateFingerprintBrowserProcesses is a no-op on non-Windows platforms:
// the fingerprint Chromium guardian is a Windows-host feature. On Linux and
// macOS the browser runs inside the guest VM under a different mechanism.
func EnumerateFingerprintBrowserProcesses() (map[int]string, error) {
	return map[int]string{}, nil
}
