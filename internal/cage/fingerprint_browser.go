// Package cage supplies the fingerprint Chromium browser module for Lee Sandbox.
//
// This module aligns with Code Sandbox's fingerprint-browser implementation:
// an Ungoogled Chromium engine (adryfish/fingerprint-chromium) launched with a
// per-sandbox fingerprint seed, plus two MV3 extensions (fingerprint-guard and
// claude-session-login). The engine path is configurable so the same binary
// works whether the engine is built from source, taken from an official
// release, or reused from an existing installation.
package cage

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// FingerprintBrowserConfig mirrors Code Sandbox's fingerprint.json profile.
// Field names follow Code Sandbox 1:1 so existing fingerprints and tooling
// stay compatible; only the product branding is Lee Sandbox's.
type FingerprintBrowserConfig struct {
	AcceptLanguages string   `json:"accept_languages"`
	Args            []string `json:"args"`
	BrowserPath     string   `json:"browser_path"`
	DownloadsDir    string   `json:"downloads_dir"`
	ExtensionDir    string   `json:"extension_dir"`
	// SessionLoginExtensionDir is the claude-session-login-extension path.
	SessionLoginExtensionDir string `json:"session_login_extension_dir"`
	FingerprintPlatform      string `json:"fingerprint_platform"`
	FingerprintSeed          string `json:"fingerprint_seed"`
	Language                 string `json:"language"`
	Locale                   string `json:"locale"`
	Proxy                    string `json:"proxy"`
	Timezone                 string `json:"timezone"`
	WebRTCPolicy             string `json:"webrtc_policy"`
	Profile                  struct {
		SchemaVersion int    `json:"schema_version"`
		Enabled       bool   `json:"enabled"`
		ProfileID     string `json:"profile_id"`
		Engine        struct {
			Name            string `json:"name"`
			Version         string `json:"version"`
			Brand           string `json:"brand"`
			BrandVersion    string `json:"brand_version"`
			Source          string `json:"source"`
			UserAgentPolicy string `json:"user_agent_policy"`
			TLSPolicy       string `json:"tls_policy"`
		} `json:"engine"`
		Identity struct {
			Platform        string   `json:"platform"`
			Locale          string   `json:"locale"`
			Language        string   `json:"language"`
			Languages       []string `json:"languages"`
			AcceptLanguages string   `json:"accept_languages"`
			Timezone        string   `json:"timezone"`
			FingerprintSeed string   `json:"fingerprint_seed"`
		} `json:"identity"`
		Device struct {
			HardwareConcurrency int     `json:"hardware_concurrency"`
			DeviceMemoryGB      int     `json:"device_memory_gb"`
			ScreenWidth         int     `json:"screen_width"`
			ScreenHeight        int     `json:"screen_height"`
			DeviceScaleFactor   float64 `json:"device_scale_factor"`
			ColorDepth          int     `json:"color_depth"`
			PixelDepth          int     `json:"pixel_depth"`
			TouchSupport        bool    `json:"touch_support"`
		} `json:"device"`
		Network struct {
			ProxyMode             string `json:"proxy_mode"`
			ProxyURL              string `json:"proxy_url"`
			DisableWebRTCNonProxy bool   `json:"disable_webrtc_non_proxy"`
			DisableQUIC           bool   `json:"disable_quic"`
			DisableLocalNetAPI    bool   `json:"disable_local_network_api"`
			DNSPolicy             string `json:"dns_policy"`
			DoHMode               string `json:"doh_mode"`
		} `json:"network"`
		FingerprintSurfaces struct {
			Canvas      string `json:"canvas"`
			Audio       string `json:"audio"`
			WebGL       string `json:"webgl"`
			WebGPU      string `json:"webgpu"`
			Fonts       string `json:"fonts"`
			ClientRects string `json:"client_rects"`
			Plugins     string `json:"plugins"`
		} `json:"fingerprint_surfaces"`
		Storage struct {
			ResetOnEgressChange bool   `json:"reset_on_egress_change"`
			ProfileDirectory    string `json:"profile_directory"`
			PromptForDownload   bool   `json:"prompt_for_download"`
			CookiesPolicy       string `json:"cookies_policy"`
		} `json:"storage"`
	} `json:"profile"`
	ProfileDir string `json:"profile_dir"`
	UpdatedAt  string `json:"updated_at"`
}

// fingerprintBrandVersion is the fingerprint brand version reported to sites.
// It must match the fingerprint-chromium engine actually shipped so the
// browser's user-agent brand version and the fingerprint brand version agree;
// a mismatch is itself a fingerprintable signal. The engine is pinned to the
// fingerprint-chromium 148.0.7778.215 release (the version Code Sandbox 0.4.14
// ships); override with LEE_SANDBOX_FINGERPRINT_BRAND_VERSION if a different
// engine is supplied.
func fingerprintBrandVersion() string {
	if v := os.Getenv("LEE_SANDBOX_FINGERPRINT_BRAND_VERSION"); v != "" {
		return v
	}
	return "148"
}

// fingerprintPlatform maps Go's runtime.GOOS to the platform token the
// fingerprint-chromium engine expects in --fingerprint-platform. The engine
// only accepts "windows", "linux" or "macos"; notably it wants "macos" rather
// than Go's "darwin", so a direct runtime.GOOS passthrough would pass a value
// the engine does not recognize on macOS (and, being a fingerprint input,
// would also diverge from Code Sandbox's own "macos" value).
func fingerprintPlatform() string {
	switch runtime.GOOS {
	case "darwin":
		return "macos"
	case "windows":
		return "windows"
	case "linux":
		return "linux"
	default:
		return runtime.GOOS
	}
}

// fingerprintEngineBinaryName returns the executable file name the
// fingerprint-chromium engine uses on this platform. Windows ships chrome.exe;
// the macOS release is an app bundle whose main binary is
// Chromium.app/Contents/MacOS/Chromium; the Linux release is a bare "chrome"
// binary. The engine discovery walk matches this name.
func fingerprintEngineBinaryName() string {
	switch runtime.GOOS {
	case "darwin":
		return "Chromium"
	case "windows":
		return "chrome.exe"
	default:
		return "chrome"
	}
}

// defaultFingerprintStartURL is the launch URL Code Sandbox passes to its
// fingerprint browser: both IP-echo services open on launch so the user sees
// the sandbox's egress IP immediately. It mirrors Code Sandbox's fingerprint.json
// launch contract (the positional URLs after the flags).
const defaultFingerprintStartURL = "https://ip.me/ https://ipcheck.ing/"

// fingerprintBrowserDefaults returns the engine path and default arguments
// aligned with Code Sandbox's fingerprint-chromium launch contract.
// Engine resolution order (configurable so a Lee Sandbox install can point at
// a self-built engine, an official release, or a reused installation):
//  1. LEE_SANDBOX_FINGERPRINT_ENGINE env var (absolute path to the engine binary)
//  2. a fingerprint-chromium engine discovered under the Lee Sandbox data dir
//  3. empty (caller must supply one before launching)
func fingerprintEnginePath() string {
	if p := os.Getenv("LEE_SANDBOX_FINGERPRINT_ENGINE"); p != "" {
		return p
	}
	// Search a few conventional locations for an existing fingerprint engine.
	candidates := []string{}
	if appData, err := os.UserConfigDir(); err == nil {
		// A self-built engine would live under the Lee Sandbox root, not the
		// Code Sandbox install; keep a placeholder for future self-build output.
		// os.UserConfigDir resolves to %AppData% on Windows and
		// ~/Library/Application Support on macOS, matching Code Sandbox's
		// per-platform data root.
		candidates = append(candidates, filepath.Join(appData, "LeeSandbox", "browser-engines", "fingerprint-chromium"))
	}
	engineBin := fingerprintEngineBinaryName()
	for _, root := range candidates {
		_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if d.Name() == engineBin {
				candidates = append(candidates, path)
			}
			return nil
		})
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return ""
}

// buildFingerprintArgs constructs the Chromium command line for a given
// profile, mirroring Code Sandbox's fingerprint.json args 1:1. The engine is
// fingerprint-chromium; the flags below are exactly the fingerprint + isolation
// flags Code Sandbox passes. debugPort, when non-zero, adds the
// --remote-debugging-port flag Code Sandbox uses to drive login handling over
// CDP. startURL, when non-empty, is appended as the positional launch URL(s)
// Code Sandbox passes (its default is "https://ip.me/ https://ipcheck.ing/",
// opening both to show the egress IP on launch).
func buildFingerprintArgs(cfg *FingerprintBrowserConfig, proxyURL, enginePath string, debugPort int, startURL string) []string {
	args := []string{
		"--fingerprint=" + cfg.FingerprintSeed,
		"--fingerprint-platform=" + cfg.FingerprintPlatform,
		"--fingerprint-brand=Chrome",
		"--fingerprint-brand-version=" + fingerprintBrandVersion(),
		"--fingerprint-hardware-concurrency=" + strconv.Itoa(cfg.Profile.Device.HardwareConcurrency),
		"--user-data-dir=" + cfg.ProfileDir,
		"--profile-directory=Default",
		"--new-window",
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-background-mode",
		"--hide-crash-restore-bubble",
		"--disable-background-networking",
		"--disable-sync",
		"--metrics-recording-only",
		"--password-store=basic",
		"--use-mock-keychain",
		"--install-autogenerated-theme=22,163,74",
		"--disable-extensions-except=" + cfg.ExtensionDir + "," + cfg.SessionLoginExtensionDir,
		"--load-extension=" + cfg.ExtensionDir + "," + cfg.SessionLoginExtensionDir,
		"--window-size=1321,880",
		"--proxy-server=" + proxyURL,
	}
	if debugPort > 0 {
		// The CDP port sits between --proxy-server and the network tail, mirroring
		// Code Sandbox's fingerprint.json args.
		args = append(args, "--remote-debugging-port="+strconv.Itoa(debugPort))
	}
	args = append(args,
		"--disable-non-proxied-udp",
		"--force-webrtc-ip-handling-policy=disable_non_proxied_udp",
		"--disable-quic",
		"--disable-features=DirectSockets",
		// Runtime guardian marker: only Lee Sandbox-launched browsers carry
		// this flag. The host side enumerates Win32_Process command lines and
		// rejects any browser process that lacks it (see runtime guardian).
		"--lee-sandbox-runtime-guardian",
	)
	if startURL != "" {
		// The launch URL(s) are positional arguments, exactly as Code Sandbox
		// passes "https://ip.me/ https://ipcheck.ing/" after the flags.
		for _, u := range strings.Fields(startURL) {
			args = append(args, u)
		}
	}
	return args
}

// FingerprintBrowserMarkers are the runtime-guardian process markers. A
// browser process is only accepted when its command line carries
// runtimeGuardianFlag and its environment carries processDirMarker. This is
// the Lee Sandbox equivalent of Code Sandbox's --code-sandbox-runtime-guardian
// + CODE_SANDBOX_PROCESS_DIR_MARKER binding: a packaged browser that was not
// launched through Lee Sandbox cannot pass the check and is refused.
const (
	runtimeGuardianFlag = "--lee-sandbox-runtime-guardian"
	processDirMarkerEnv = "LEE_SANDBOX_PROCESS_DIR_MARKER"
)

// processDirMarker returns the per-sandbox marker value derived from the
// sandbox id, kept stable across launches so the guardian can match running
// processes to their owning sandbox.
func processDirMarker(sandboxID string) string {
	// Stable derivation: a short hex digest of the sandbox id. Not a secret;
	// its purpose is identity binding, not authentication.
	return fingerprintSeedFromID(sandboxID)
}

// fingerprintSeedFromID derives a stable fingerprint seed string from an
// identifier. Kept intentionally simple and deterministic (not cryptographic).
func fingerprintSeedFromID(id string) string {
	h := 0
	for _, c := range []byte(id) {
		h = (h*31 + int(c)) & 0x7fffffff
	}
	return strconv.FormatInt(int64(h), 10)
}

// MarshalFingerprintBrowser writes cfg to path as JSON, matching Code
// Sandbox's fingerprint.json layout.
func MarshalFingerprintBrowser(cfg *FingerprintBrowserConfig, path string) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal fingerprint browser config: %w", err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write fingerprint browser config: %w", err)
	}
	return nil
}
