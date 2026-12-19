// Package cage: runtime guardian for the fingerprint browser.
//
// The guardian enforces Code Sandbox's "only sandbox-launched browsers work"
// invariant: a packaged fingerprint Chromium that was NOT launched through
// Lee Sandbox must not be usable. A browser process is accepted only when its
// command line carries the runtime-guardian flag AND it belongs to the current
// sandbox's process-directory marker. Anything else is refused.
package cage

import (
	"fmt"
	"strings"
)

// GuardianVerdict is the result of checking a single browser process.
type GuardianVerdict struct {
	// PID is the process id that was checked.
	PID int
	// CommandLine is the process command line (may be empty on non-Windows).
	CommandLine string
	// Accepted is true when the process is a Lee Sandbox-launched browser.
	Accepted bool
	// Reason explains a rejection.
	Reason string
}

// VerifyBrowserProcess checks a browser process command line against the
// guardian markers. It returns an error when the process is a browser that was
// not launched through Lee Sandbox.
//
// commandLine is the full command line of the candidate process. sandboxMarker
// is the per-sandbox process-directory marker (processDirMarker(sandboxID)).
func VerifyBrowserProcess(commandLine, sandboxMarker string) error {
	if commandLine == "" {
		return fmt.Errorf("browser process has no command line")
	}
	if !strings.Contains(commandLine, runtimeGuardianFlag) {
		return fmt.Errorf("browser was not launched through Lee Sandbox (missing %s)", runtimeGuardianFlag)
	}
	if sandboxMarker != "" && !strings.Contains(commandLine, sandboxMarker) {
		return fmt.Errorf("browser belongs to a different sandbox")
	}
	return nil
}

// IsLeeSandboxBrowser reports whether a command line belongs to a
// Lee Sandbox-launched fingerprint browser (as opposed to a stray or
// foreign browser process).
func IsLeeSandboxBrowser(commandLine string) bool {
	return strings.Contains(commandLine, runtimeGuardianFlag)
}
