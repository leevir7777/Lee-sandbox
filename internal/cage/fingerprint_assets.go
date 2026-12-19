// Package cage supplies the embedded fingerprint-browser extension assets.
//
// The two MV3 extensions (fingerprint-guard and claude-session-login) are
// embedded into the Lee Sandbox binary so a packaged build can materialize
// them at runtime without a separate asset bundle. This mirrors how Code
// Sandbox ships its browser extensions inside its own distribution.
package cage

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// fingerprintBrowserAssets holds the two fingerprint-browser extensions,
// ported from Code Sandbox's fingerprint-guard-extension and
// claude-session-login-extension. Only the branding text was changed to Lee
// Sandbox; the functional JavaScript, DOM ids, and manifest structure are
// preserved 1:1 so the extensions keep working identically.
//
//go:embed fingerprint-browser
var fingerprintBrowserAssets embed.FS

// fingerprintGuardExtensionDir is the extension id directory name under
// fingerprint-browser/. It corresponds to Code Sandbox's
// fingerprint-guard-extension (extension id mgljgjplkaidglcelainldaepbbmobmh).
const fingerprintGuardExtensionDir = "fingerprint-guard-extension"

// sessionLoginExtensionDir is the claude-session-login extension directory
// name under fingerprint-browser/. It corresponds to Code Sandbox's
// claude-session-login-extension (extension id mlenoeehhldbiokfeagnpblmapgojlfk).
const sessionLoginExtensionDir = "claude-session-login-extension"

// materializeFingerprintExtensions writes the two embedded extensions into
// dstDir, returning the resolved on-disk paths for fingerprint-guard and
// claude-session-login respectively. The caller passes these paths to
// Chromium's --load-extension and --disable-extensions-except flags.
//
// dstDir is a per-sandbox directory so multiple sandboxes can run their own
// copies concurrently without stepping on each other's files.
func materializeFingerprintExtensions(dstDir string) (guardDir, loginDir string, err error) {
	if err := os.MkdirAll(dstDir, 0o700); err != nil {
		return "", "", fmt.Errorf("create extension dir: %w", err)
	}
	guardDir = filepath.Join(dstDir, fingerprintGuardExtensionDir)
	loginDir = filepath.Join(dstDir, sessionLoginExtensionDir)

	for _, name := range []string{fingerprintGuardExtensionDir, sessionLoginExtensionDir} {
		src := "fingerprint-browser/" + name
		if err := copyEmbedDir(fingerprintBrowserAssets, src, filepath.Join(dstDir, name)); err != nil {
			return "", "", fmt.Errorf("materialize %s: %w", name, err)
		}
	}
	return guardDir, loginDir, nil
}

// copyEmbedDir recursively copies an embedded directory into a target path.
func copyEmbedDir(fsys fs.FS, src, dst string) error {
	return fs.WalkDir(fsys, src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		data, err := fs.ReadFile(fsys, path)
		if err != nil {
			return err
		}
		// Extension assets are not secrets; keep them readable by the browser.
		return os.WriteFile(target, data, 0o644)
	})
}
