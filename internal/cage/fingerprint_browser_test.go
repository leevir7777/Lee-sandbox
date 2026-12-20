package cage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestBuildFingerprintArgs(t *testing.T) {
	cfg := &FingerprintBrowserConfig{
		FingerprintSeed:          "1875563553",
		FingerprintPlatform:      "windows",
		ProfileDir:               `C:\tmp\profile`,
		ExtensionDir:             `C:\tmp\ext\guard`,
		SessionLoginExtensionDir: `C:\tmp\ext\login`,
	}
	cfg.Profile.Device.HardwareConcurrency = 12

	args := buildFingerprintArgs(cfg, "socks5://127.0.0.1:35235", `C:\tmp\chrome.exe`, 52373)
	joined := strings.Join(args, " ")

	for _, want := range []string{
		"--fingerprint=1875563553",
		"--fingerprint-platform=windows",
		"--fingerprint-brand=Chrome",
		"--fingerprint-brand-version=" + fingerprintBrandVersion(),
		"--fingerprint-hardware-concurrency=12",
		"--proxy-server=socks5://127.0.0.1:35235",
		"--disable-non-proxied-udp",
		"--disable-quic",
		"--fingerprinting-canvas-image-data-noise",
		"--remote-debugging-port=52373",
		runtimeGuardianFlag,
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("args missing %q\nfull: %s", want, joined)
		}
	}
}

func TestFingerprintPlatformMapping(t *testing.T) {
	// The engine only accepts windows/linux/macos; Go reports darwin on macOS,
	// so the mapping must translate darwin -> macos. On this host (windows) the
	// value passes through unchanged, but the mapping function must never return
	// "darwin" for a non-darwin GOOS.
	switch runtime.GOOS {
	case "darwin":
		if got := fingerprintPlatform(); got != "macos" {
			t.Errorf("darwin must map to macos, got %q", got)
		}
		if got := fingerprintEngineBinaryName(); got != "Chromium" {
			t.Errorf("darwin engine binary must be Chromium, got %q", got)
		}
	case "windows":
		if got := fingerprintPlatform(); got != "windows" {
			t.Errorf("windows must map to windows, got %q", got)
		}
		if got := fingerprintEngineBinaryName(); got != "chrome.exe" {
			t.Errorf("windows engine binary must be chrome.exe, got %q", got)
		}
	case "linux":
		if got := fingerprintPlatform(); got != "linux" {
			t.Errorf("linux must map to linux, got %q", got)
		}
		if got := fingerprintEngineBinaryName(); got != "chrome" {
			t.Errorf("linux engine binary must be chrome, got %q", got)
		}
	}
}

func TestVerifyBrowserProcess(t *testing.T) {
	marker := processDirMarker("sbx_test")

	if err := VerifyBrowserProcess("", marker); err == nil {
		t.Error("expected error for empty command line")
	}
	if err := VerifyBrowserProcess(`C:\chrome.exe --new-window`, marker); err == nil {
		t.Error("expected rejection for non-guardian browser")
	}
	ok := `C:\chrome.exe --new-window ` + runtimeGuardianFlag + ` --user-data-dir=C:\p\` + marker
	if err := VerifyBrowserProcess(ok, marker); err != nil {
		t.Errorf("expected acceptance for guardian browser, got %v", err)
	}
	if !IsLeeSandboxBrowser(ok) {
		t.Error("IsLeeSandboxBrowser should be true for guardian flag")
	}
}

func TestSeedDefaultBookmarks(t *testing.T) {
	dir := t.TempDir()
	if err := SeedDefaultBookmarks(dir); err != nil {
		t.Fatalf("seed: %v", err)
	}
	path := filepath.Join(dir, "Default", "Bookmarks")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read bookmarks: %v", err)
	}
	var root bookmarkRoot
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	bar := root.Roots["bookmark_bar"]
	if len(bar.Children) != 5 {
		t.Errorf("expected 5 default bookmarks, got %d", len(bar.Children))
	}
	names := map[string]bool{}
	for _, c := range bar.Children {
		names[c.Name] = true
	}
	for _, want := range []string{"ip.me", "Claude", "ChatGPT", "Google", "Mail.com"} {
		if !names[want] {
			t.Errorf("missing default bookmark %q", want)
		}
	}

	// Second seed must be a no-op (preserve user edits).
	if err := SeedDefaultBookmarks(dir); err != nil {
		t.Fatalf("second seed: %v", err)
	}
}

func TestProcessDirMarkerStable(t *testing.T) {
	if processDirMarker("sbx_a") != processDirMarker("sbx_a") {
		t.Error("marker must be stable for the same sandbox id")
	}
	if processDirMarker("sbx_a") == processDirMarker("sbx_b") {
		t.Error("marker should differ across sandbox ids")
	}
}

func TestMaterializeFingerprintExtensions(t *testing.T) {
	dir := t.TempDir()
	guardDir, loginDir, err := materializeFingerprintExtensions(dir)
	if err != nil {
		t.Fatalf("materialize: %v", err)
	}
	for _, p := range []string{
		filepath.Join(guardDir, "manifest.json"),
		filepath.Join(guardDir, "fingerprint-guard.js"),
		filepath.Join(loginDir, "manifest.json"),
		filepath.Join(loginDir, "background.js"),
	} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("missing materialized file %s: %v", p, err)
		}
	}
	// Branding must be Lee Sandbox, not Code Sandbox.
	data, _ := os.ReadFile(filepath.Join(guardDir, "manifest.json"))
	if strings.Contains(string(data), "Code Sandbox") {
		t.Error("extension still references Code Sandbox branding")
	}
}
